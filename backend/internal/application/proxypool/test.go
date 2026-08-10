package proxypool

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chenyme/grok2api/backend/internal/application/proxypool/sbox"
	domain "github.com/chenyme/grok2api/backend/internal/domain/proxypool"
)

const (
	// DefaultProbeTimeout mirrors egress 测试代理.
	DefaultProbeTimeout = sbox.DefaultProbeTimeout
	maxFailStreak       = 4
	maxHistoryLen       = 4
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

func (s *Service) TestAllNodes(ctx context.Context) (domain.TestResult, error) {
	return s.testAllNodes(ctx, "")
}

func (s *Service) testAllNodes(ctx context.Context, jobID string) (domain.TestResult, error) {
	var res domain.TestResult
	var rows []relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Where("blacklisted = ?", false).Order("port ASC, id ASC").Find(&rows).Error; err != nil {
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
	results := make([]sbox.ProbeResult, len(rows))
	sem := make(chan struct{}, concurrency)
	outCh := make(chan indexed, len(rows))
	for i := range rows {
		row := rows[i]
		sem <- struct{}{}
		go func(index int, r relationalProxyPoolNode) {
			defer func() { <-sem }()
			uri, err := s.cipher.Decrypt(r.EncryptedProxyURL)
			if err != nil || strings.TrimSpace(uri) == "" {
				outCh <- indexed{idx: index, pr: sbox.ProbeResult{Healthy: false, Error: "decrypt failed", Provider: provider}}
				return
			}
			outCh <- indexed{idx: index, pr: s.probeNode(ctx, &r, uri)}
		}(i, row)
	}
	done := 0
	healthy := 0
	failed := 0
	for range rows {
		item := <-outCh
		results[item.idx] = item.pr
		done++
		if item.pr.Healthy {
			healthy++
		} else {
			failed++
		}
		if jobID != "" {
			s.updateJobProgress(jobID, done, healthy, failed)
		}
	}
	res.Tested = len(results)
	res.Healthy = healthy
	res.Failed = failed

	needRestart := false
	for i, pr := range results {
		row := &rows[i]
		_, removed, err := s.applyProbeResult(ctx, row, pr)
		if err != nil {
			continue
		}
		if removed {
			needRestart = true
		}
	}
	if needRestart {
		_ = s.RestartListeners(ctx)
	}
	return res, nil
}

// StartTestAllNodes starts an async test-all job. Returns job id or error if busy.
func (s *Service) StartTestAllNodes(ctx context.Context) (string, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("blacklisted = ?", false).Count(&count).Error; err != nil {
		return "", err
	}
	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	id, err := s.startJob(domain.JobTestAll, int(count), concurrency)
	if err != nil {
		return "", err
	}
	go func() {
		bg := context.Background()
		_, runErr := s.testAllNodes(bg, id)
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
	var count int64
	_ = s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("blacklisted = ?", false).Count(&count).Error
	id, err := s.startJob(domain.JobTestAll, int(count), concurrency)
	if err != nil {
		slog.Info("proxy_pool_scheduled_test_skipped", "reason", err.Error())
		return nil
	}
	result, runErr := s.testAllNodes(ctx, id)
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
