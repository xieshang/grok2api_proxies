package proxypool

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/chenyme/grok2api/backend/internal/application/proxypool/sbox"
	domain "github.com/chenyme/grok2api/backend/internal/domain/proxypool"
	"gorm.io/gorm"
)

const (
	// DefaultProbeTimeout mirrors egress 测试代理.
	DefaultProbeTimeout = sbox.DefaultProbeTimeout
	maxFailStreak       = 4
	maxHistoryLen       = 4
	// preferredPoolSlots is the front window kept for the most stable nodes.
	// When the pool is larger, post-test rebalance moves unstable front nodes back
	// and promotes stable rear nodes forward (by rewriting dedicated local ports).
	preferredPoolSlots = 200
	// temporaryPortBase frees the unique port index during two-phase reassignment.
	temporaryPortBase = 1_000_000
)

func appendTestHistory(raw string, value int) string {
	items := parseHistoryJSON(raw)
	items = append(items, value)
	if len(items) > maxHistoryLen {
		items = items[len(items)-maxHistoryLen:]
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func parseHistoryJSON(raw string) []int {
	var items []int
	if strings.TrimSpace(raw) == "" {
		return []int{}
	}
	_ = json.Unmarshal([]byte(raw), &items)
	return items
}

// applyProbeResult updates a node row after one probe. On 4 consecutive failures
// the node is blacklisted and deleted from the pool (subscription export).
func (s *Service) applyProbeResult(ctx context.Context, row *relationalProxyPoolNode, pr sbox.ProbeResult) (history []int, removed bool, err error) {
	now := time.Now().UTC()
	errMsg := ""
	histVal := -1
	if pr.Healthy {
		histVal = pr.LatencyMS
	} else {
		errMsg = strings.TrimSpace(pr.Error)
		if errMsg == "" {
			errMsg = "probe failed"
		}
	}
	newHistory := appendTestHistory(row.TestHistoryJSON, histVal)
	updates := map[string]any{
		"test_latency_ms":   pr.LatencyMS,
		"last_error":        errMsg,
		"last_test_at":      &now,
		"updated_at":        now,
		"test_history_json": newHistory,
	}
	failStreak := row.ConsecutiveFailures
	if pr.Healthy {
		failStreak = 0
		updates["consecutive_failures"] = 0
		updates["healthy"] = true
		if strings.TrimSpace(pr.ExitIP) != "" {
			updates["exit_ip"] = strings.TrimSpace(pr.ExitIP)
			row.ExitIP = strings.TrimSpace(pr.ExitIP)
		}
	} else {
		failStreak = row.ConsecutiveFailures + 1
		updates["consecutive_failures"] = failStreak
		updates["healthy"] = false
	}

	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		return nil, false, err
	}
	row.TestHistoryJSON = newHistory
	row.ConsecutiveFailures = failStreak
	row.TestLatencyMS = pr.LatencyMS
	row.LastError = errMsg
	row.LastTestAt = &now
	row.Healthy = pr.Healthy

		if !pr.Healthy && failStreak >= maxFailStreak {
			reason := "auto: consecutive test failures x4"
			_ = s.AddBlacklist(ctx, row.NodeKey, reason, s.Config().BlacklistTTL)
			// Remove from pool so it no longer appears in subscription export.
			if delErr := s.db.WithContext(ctx).Where("id = ?", row.ID).Delete(&relationalProxyPoolNode{}).Error; delErr != nil {
				return parseHistoryJSON(newHistory), false, delErr
			}
			// After removal, ensure ports remain continuous starting from BasePort.
			_, rebalanceErr := s.rebalancePreferredPorts(ctx)
			if rebalanceErr != nil {
				slog.Warn("proxy_pool_rebalance_after_blacklist_failed", "error", rebalanceErr)
			}
			_ = s.RestartListeners(ctx)
			return parseHistoryJSON(newHistory), true, nil
		}
	return parseHistoryJSON(newHistory), false, nil
}

func (s *Service) probeNode(ctx context.Context, row *relationalProxyPoolNode, uri string) sbox.ProbeResult {
	provider := s.currentProbeProvider(ctx)
	timeout := DefaultProbeTimeout

	// Prefer the live local mixed port — identical path to egress 测试代理 for 内置 nodes.
	if row.Port > 0 && s.isListening(uint16(row.Port)) {
		localProxy := fmt.Sprintf("http://127.0.0.1:%d", row.Port)
		pr := sbox.ProbeHTTPProxy(ctx, localProxy, provider, timeout)
		pr.URI = uri
		return pr
	}
	return sbox.ProbeURI(ctx, uri, provider, timeout, true)
}

func (s *Service) isListening(port uint16) bool {
	s.mu.RLock()
	rt := s.runtime
	s.mu.RUnlock()
	if rt == nil {
		return false
	}
	return rt.Listening(port)
}

func (s *Service) TestNode(ctx context.Context, id uint64) (domain.NodeTestResult, error) {
	var row relationalProxyPoolNode
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		return domain.NodeTestResult{}, err
	}
	uri, err := s.cipher.Decrypt(row.EncryptedProxyURL)
	if err != nil || strings.TrimSpace(uri) == "" {
		return domain.NodeTestResult{}, fmt.Errorf("节点代理地址解密失败")
	}

	pr := s.probeNode(ctx, &row, uri)
	history, removed, err := s.applyProbeResult(ctx, &row, pr)
	if err != nil {
		return domain.NodeTestResult{}, err
	}
	now := time.Now().UTC()
	if row.LastTestAt != nil {
		now = *row.LastTestAt
	}
	errMsg := row.LastError
	return domain.NodeTestResult{
		ID:            id,
		TestLatencyMS: pr.LatencyMS,
		TestHistory:   history,
		ExitIP:        row.ExitIP,
		Healthy:       pr.Healthy && !removed,
		Error:         errMsg,
		LastTestAt:    &now,
		Removed:       removed,
	}, nil
}

// testNodeFilter selects which pool nodes a batch speed-test covers.
type testNodeFilter int

const (
	testFilterAll testNodeFilter = iota
	testFilterHealthy
	testFilterUnhealthy
)

func (s *Service) TestAllNodes(ctx context.Context) (domain.TestResult, error) {
	return s.testNodes(ctx, "", testFilterHealthy)
}

func (s *Service) testNodes(ctx context.Context, jobID string, filter testNodeFilter) (domain.TestResult, error) {
	var res domain.TestResult
	var rows []relationalProxyPoolNode
	q := s.db.WithContext(ctx).Where("blacklisted = ?", false)
	switch filter {
	case testFilterHealthy:
		q = q.Where("healthy = ?", true)
	case testFilterUnhealthy:
		q = q.Where("healthy = ?", false)
	}
	if err := q.Order("port ASC, id ASC").Find(&rows).Error; err != nil {
		return res, err
	}
	if len(rows) == 0 {
		return res, nil
	}

	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	provider := s.currentProbeProvider(ctx)

	type indexed struct {
		idx int
		pr  sbox.ProbeResult
	}
	sem := make(chan struct{}, concurrency)
	outCh := make(chan indexed, concurrency)
	var launchWG sync.WaitGroup
	go func() {
		for i := range rows {
			row := rows[i]
			launchWG.Add(1)
			sem <- struct{}{}
			go func(index int, r relationalProxyPoolNode) {
				defer launchWG.Done()
				uri, err := s.cipher.Decrypt(r.EncryptedProxyURL)
				var pr sbox.ProbeResult
				if err != nil || strings.TrimSpace(uri) == "" {
					pr = sbox.ProbeResult{Healthy: false, Error: "decrypt failed", Provider: provider}
				} else {
					pr = s.probeNode(ctx, &r, uri)
				}
				<-sem
				outCh <- indexed{idx: index, pr: pr}
			}(i, row)
		}
		launchWG.Wait()
		close(outCh)
	}()

	done := 0
	healthy := 0
	failed := 0
	needRestart := false
	for item := range outCh {
		done++
		if item.pr.Healthy {
			healthy++
		} else {
			failed++
		}
		if jobID != "" {
			s.updateJobProgress(jobID, done, healthy, failed)
		}
		_, removed, err := s.applyProbeResult(ctx, &rows[item.idx], item.pr)
		if err != nil {
			continue
		}
		if removed {
			needRestart = true
		}
	}
	res.Tested = done
	res.Healthy = healthy
	res.Failed = failed
	rebalanced, rebalanceErr := s.rebalancePreferredPorts(ctx)
	if rebalanceErr != nil {
		slog.Warn("proxy_pool_rebalance_failed", "error", rebalanceErr)
	}
	if rebalanced {
		needRestart = true
		slog.Info("proxy_pool_rebalance", "preferred_slots", preferredPoolSlots, "changed", true)
	}
	if needRestart {
		_ = s.RestartListeners(ctx)
	}
	return res, nil
}

// nodePreferenceScore ranks nodes for the front preferredPoolSlots window.
// Higher is better (more stable / lower latency). Unhealthy and flaky nodes score lowest.
func nodePreferenceScore(row relationalProxyPoolNode, maxLatencyMS int) int {
	if maxLatencyMS <= 0 {
		maxLatencyMS = 3000
	}
	history := parseHistoryJSON(row.TestHistoryJSON)
	historyFails := 0
	for _, v := range history {
		if v < 0 {
			historyFails++
		}
	}
	latency := row.TestLatencyMS
	if latency <= 0 {
		latency = row.LatencyMS
	}
	if latency <= 0 {
		latency = maxLatencyMS * 10
	}

	score := 0
	if row.Healthy {
		score += 10_000_000
	}
	score -= row.ConsecutiveFailures * 200_000
	score -= historyFails * 100_000
	if latency > maxLatencyMS {
		score -= (latency - maxLatencyMS) * 10
	}
	score -= latency
	return score
}

func preferredFrontNeedsRebalance(rows []relationalProxyPoolNode, slots, maxLatencyMS int) bool {
	if slots <= 0 || len(rows) <= slots {
		return false
	}
	type ranked struct {
		id    uint64
		score int
		port  int
	}
	all := make([]ranked, len(rows))
	for i, row := range rows {
		all[i] = ranked{id: row.ID, score: nodePreferenceScore(row, maxLatencyMS), port: row.Port}
	}
	byScore := append([]ranked(nil), all...)
	sort.SliceStable(byScore, func(i, j int) bool {
		if byScore[i].score != byScore[j].score {
			return byScore[i].score > byScore[j].score
		}
		if byScore[i].port != byScore[j].port {
			return byScore[i].port < byScore[j].port
		}
		return byScore[i].id < byScore[j].id
	})
	idealFront := make(map[uint64]struct{}, slots)
	for i := 0; i < slots && i < len(byScore); i++ {
		idealFront[byScore[i].id] = struct{}{}
	}
	for i := 0; i < slots && i < len(rows); i++ {
		if _, ok := idealFront[rows[i].ID]; !ok {
			return true
		}
	}
	return false
}

// rebalancePreferredPorts rewrites dedicated local ports so the most stable nodes
// occupy the lowest ports (front window) when the pool exceeds preferredPoolSlots,
// and always compacts any port gaps after removals.
func (s *Service) rebalancePreferredPorts(ctx context.Context) (bool, error) {
	var rows []relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Where("blacklisted = ?", false).Order("port ASC, id ASC").Find(&rows).Error; err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	maxLatencyMS := s.Config().MaxLatencyMS
	if maxLatencyMS <= 0 {
		maxLatencyMS = 3000
	}

	// Prefer stability ranking only when the pool is large enough for a front window;
	// otherwise just keep current relative order while compacting gaps.
	type ranked struct {
		row   relationalProxyPoolNode
		score int
	}
	ordered := make([]ranked, len(rows))
	for i, row := range rows {
		ordered[i] = ranked{row: row, score: nodePreferenceScore(row, maxLatencyMS)}
	}
	if len(rows) > preferredPoolSlots && preferredFrontNeedsRebalance(rows, preferredPoolSlots, maxLatencyMS) {
		sort.SliceStable(ordered, func(i, j int) bool {
			if ordered[i].score != ordered[j].score {
				return ordered[i].score > ordered[j].score
			}
			if ordered[i].row.Port != ordered[j].row.Port {
				return ordered[i].row.Port < ordered[j].row.Port
			}
			return ordered[i].row.ID < ordered[j].row.ID
		})
	} else {
		// Keep relative port order; only compact gaps after deletions.
		sort.SliceStable(ordered, func(i, j int) bool {
			if ordered[i].row.Port != ordered[j].row.Port {
				return ordered[i].row.Port < ordered[j].row.Port
			}
			return ordered[i].row.ID < ordered[j].row.ID
		})
	}

	basePort := int(s.Config().BasePort)
	if basePort <= 0 {
		basePort = 24000
	}
	// Skip rewrite when ports are already continuous from BasePort in the same order.
	needsRewrite := false
	for i, item := range ordered {
		if item.row.Port != basePort+i {
			needsRewrite = true
			break
		}
	}
	if !needsRewrite {
		return false, nil
	}

	now := nowUTC()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Phase 1: move every row onto a unique temporary port so the unique index
		// never collides while we rewrite the preferred front window.
		for _, item := range ordered {
			tempPort := temporaryPortBase + int(item.row.ID)
			if err := tx.Model(&relationalProxyPoolNode{}).Where("id = ?", item.row.ID).Update("port", tempPort).Error; err != nil {
				return err
			}
		}
		// Phase 2: continuous ports from BasePort (no gaps after blacklist/delete).
		for i, item := range ordered {
			port := basePort + i
			if err := tx.Model(&relationalProxyPoolNode{}).Where("id = ?", item.row.ID).Updates(map[string]any{
				"port":       port,
				"updated_at": now,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) countTestableNodes(ctx context.Context, filter testNodeFilter) (int64, error) {
	q := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("blacklisted = ?", false)
	switch filter {
	case testFilterHealthy:
		q = q.Where("healthy = ?", true)
	case testFilterUnhealthy:
		q = q.Where("healthy = ?", false)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// StartTestAllNodes starts an async job that retests every healthy (valid) pool node.
func (s *Service) StartTestAllNodes(ctx context.Context) (string, error) {
	return s.startTestJob(ctx, domain.JobTestAll, testFilterHealthy)
}

// StartTestFailedNodes starts an async job that retests every unhealthy pool node.
func (s *Service) StartTestFailedNodes(ctx context.Context) (string, error) {
	return s.startTestJob(ctx, domain.JobTestFailed, testFilterUnhealthy)
}

func (s *Service) startTestJob(ctx context.Context, jobType domain.JobType, filter testNodeFilter) (string, error) {
	count, err := s.countTestableNodes(ctx, filter)
	if err != nil {
		return "", err
	}
	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	id, err := s.startJob(jobType, int(count), concurrency)
	if err != nil {
		return "", err
	}
	go func() {
		bg := context.Background()
		_, runErr := s.testNodes(bg, id, filter)
		s.finishJob(id, runErr)
	}()
	return id, nil
}

// RunScheduledTests is invoked by the application background loop every 5 minutes.
// It skips when a manual test-all/refresh job is already running.
func (s *Service) RunScheduledTests(ctx context.Context) error {
	if current, ok := s.GetCurrentJob(); ok && current.Running {
		slog.Info("proxy_pool_scheduled_test_skipped", "reason", "job_running", "job_type", current.Type, "job_id", current.ID)
		return nil
	}
	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	count, _ := s.countTestableNodes(ctx, testFilterAll)
	id, err := s.startJob(domain.JobTestAll, int(count), concurrency)
	if err != nil {
		slog.Info("proxy_pool_scheduled_test_skipped", "reason", err.Error())
		return nil
	}
	result, runErr := s.testNodes(ctx, id, testFilterAll)
	s.finishJob(id, runErr)
	if runErr != nil {
		return runErr
	}
	slog.Info("proxy_pool_scheduled_test",
		"tested", result.Tested,
		"healthy", result.Healthy,
		"failed", result.Failed,
		"probe_provider", s.currentProbeProvider(ctx),
		"job_id", id,
	)
	return nil
}
