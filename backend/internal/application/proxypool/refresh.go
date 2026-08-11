package proxypool

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/chenyme/grok2api/backend/internal/application/proxypool/sbox"
	domain "github.com/chenyme/grok2api/backend/internal/domain/proxypool"
)

func (s *Service) RefreshAll(ctx context.Context) (domain.RefreshResult, error) {
	return s.refreshAll(ctx, "")
}

func (s *Service) refreshAll(ctx context.Context, jobID string) (domain.RefreshResult, error) {
	sources, err := s.ListSources(ctx)
	if err != nil {
		return domain.RefreshResult{}, err
	}
	enabled := make([]domain.PoolSource, 0, len(sources))
	for _, source := range sources {
		if source.Enabled {
			enabled = append(enabled, source)
		}
	}
	if jobID != "" {
		s.updateJobProgress(jobID, 0, 0, 0)
		// total = number of sources for coarse progress
		s.mu.Lock()
		if j, ok := s.jobs[jobID]; ok {
			j.Total = len(enabled)
			s.jobs[jobID] = j
		}
		s.mu.Unlock()
	}
	var total domain.RefreshResult
	done := 0
	for _, source := range enabled {
		result, err := s.RefreshSource(ctx, source.ID)
		if err != nil {
			_ = s.db.WithContext(ctx).Model(&relationalProxyPoolSource{}).Where("id = ?", source.ID).Updates(map[string]any{
				"last_sync_error": err.Error(),
				"updated_at":      nowUTC(),
			}).Error
			done++
			if jobID != "" {
				s.updateJobProgress(jobID, done, total.Healthy, total.Blacklisted)
			}
			continue
		}
		total.Parsed += result.Parsed
		total.Tested += result.Tested
		total.Healthy += result.Healthy
		total.Promoted += result.Promoted
		total.Skipped += result.Skipped
		total.Blacklisted += result.Blacklisted
		done++
		if jobID != "" {
			s.updateJobProgress(jobID, done, total.Healthy, total.Blacklisted)
		}
	}
	if err := s.RestartListeners(ctx); err != nil {
		log.Printf("proxy_pool: RestartListeners failed after refresh: %v", err)
	}
	return total, nil
}

// StartRefreshAll starts an async refresh job. Returns job id or error if busy.
func (s *Service) StartRefreshAll(ctx context.Context) (string, error) {
	sources, err := s.ListSources(ctx)
	if err != nil {
		return "", err
	}
	enabled := 0
	for _, source := range sources {
		if source.Enabled {
			enabled++
		}
	}
	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	id, err := s.startJob(domain.JobRefresh, enabled, concurrency)
	if err != nil {
		return "", err
	}
	go func() {
		bg := context.Background()
		_, runErr := s.refreshAll(bg, id)
		s.finishJob(id, runErr)
	}()
	return id, nil
}

// RefreshSource pulls one subscription, parses every node, probes them through
// temporary sing-box instances in parallel, promotes the healthy subset into
// the pool (dedicated local ports on 127.0.0.1) and upserts the rows.
// The multi-port listener is rebuilt afterwards by RefreshAll.
func (s *Service) RefreshSource(ctx context.Context, sourceID uint64) (domain.RefreshResult, error) {
	var res domain.RefreshResult

	var srcRow relationalProxyPoolSource
	if err := s.db.WithContext(ctx).First(&srcRow, sourceID).Error; err != nil {
		return res, err
	}
	rawURL, err := s.cipher.Decrypt(srcRow.EncryptedURL)
	if err != nil || strings.TrimSpace(rawURL) == "" {
		return res, fmt.Errorf("订阅地址解密失败")
	}

	body, err := fetchPoolSubscription(ctx, rawURL)
	if err != nil {
		return res, err
	}
	parsedNodes, skipped, err := parseSubscriptionContent(body)
	if err != nil {
		return res, err
	}
	res.Parsed = len(parsedNodes)
	res.Skipped = skipped

	blackKeys := make(map[string]struct{})
	if entries, err := s.ListBlacklist(ctx); err == nil {
		for _, entry := range entries {
			blackKeys[entry.Key] = struct{}{}
		}
	}

	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	uris := make([]string, 0, len(parsedNodes))
	for _, n := range parsedNodes {
		uris = append(uris, n.URL)
	}
	probes := sbox.ProbeBatch(ctx, uris, s.currentProbeProvider(ctx), probeTimeout, concurrency, true)
	res.Tested = len(probes)

	now := nowUTC()
	type candidate struct {
		key     string
		name    string
		uri     string
		latency int
	}
	healthy := make([]candidate, 0, len(probes))
	for i, pr := range probes {
		key := nodeKey(uris[i])
		if !pr.Healthy {
			continue
		}
		if _, blocked := blackKeys[key]; blocked {
			res.Blacklisted++
			continue
		}
		name := parsedNodes[i].Name
		if name == "" {
			name = uris[i]
		}
		healthy = append(healthy, candidate{key: key, name: name, uri: uris[i], latency: pr.LatencyMS})
	}
	// Prefer lower admission latency, then name for stable ordering.
	sort.SliceStable(healthy, func(i, j int) bool {
		if healthy[i].latency != healthy[j].latency {
			return healthy[i].latency < healthy[j].latency
		}
		return healthy[i].name < healthy[j].name
	})
	res.Healthy = len(healthy)
	// No hard cap on promoted nodes; keep full healthy set.
	res.Promoted = len(healthy)

	var existing []relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Where("source_id = ?", sourceID).Find(&existing).Error; err != nil {
		return res, err
	}
	oldPortByKey := make(map[string]int, len(existing))
	oldTestLatency := make(map[string]int, len(existing))
	oldExitIP := make(map[string]string, len(existing))
	oldHistory := make(map[string]string, len(existing))
	oldFailStreak := make(map[string]int, len(existing))
	oldKeys := make(map[string]struct{}, len(existing))
	for _, row := range existing {
		oldKeys[row.NodeKey] = struct{}{}
		if row.Port > 0 {
			oldPortByKey[row.NodeKey] = row.Port
		}
		if row.TestLatencyMS > 0 {
			oldTestLatency[row.NodeKey] = row.TestLatencyMS
		}
		if row.ExitIP != "" {
			oldExitIP[row.NodeKey] = row.ExitIP
		}
		if row.TestHistoryJSON != "" {
			oldHistory[row.NodeKey] = row.TestHistoryJSON
		}
		oldFailStreak[row.NodeKey] = row.ConsecutiveFailures
	}

	kept := make(map[string]struct{}, len(healthy))
	for _, c := range healthy {
		kept[c.key] = struct{}{}
	}
	// Remove stale rows BEFORE upserting so their ports are released and the
	// unique port index can never collide with freshly assigned ports.
	var delKeys []string
	for key := range oldKeys {
		if _, keep := kept[key]; !keep {
			delKeys = append(delKeys, key)
		}
	}
	if len(delKeys) > 0 {
		if err := s.db.WithContext(ctx).
			Where("source_id = ? AND node_key IN ?", sourceID, delKeys).
			Delete(&relationalProxyPoolNode{}).Error; err != nil {
			log.Printf("proxy_pool: delete stale nodes failed: %v", err)
		}
	}

	var all []relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Find(&all).Error; err != nil {
		return res, err
	}
	used := make(map[int]struct{})
	for _, row := range all {
		if row.Port > 0 {
			used[row.Port] = struct{}{}
		}
	}
	basePort := int(cfg.BasePort)
	if basePort <= 0 {
		basePort = 24000
	}
	assignPort := func(key string) int {
		// Keep a node's existing port stable across refreshes; the unique
		// port index guarantees no other row can hold the same port.
		if p := oldPortByKey[key]; p > 0 {
			used[p] = struct{}{}
			return p
		}
		for p := basePort; ; p++ {
			if _, busy := used[p]; !busy {
				used[p] = struct{}{}
				return p
			}
		}
	}

	for _, c := range healthy {
		enc, err := s.cipher.Encrypt(c.uri)
		if err != nil {
			continue
		}
		hist := oldHistory[c.key]
		if hist == "" {
			hist = "[]"
		}
		row := relationalProxyPoolNode{
			SourceID:            sourceID,
			Name:                c.name,
			EncryptedProxyURL:   enc,
			Port:                assignPort(c.key),
			LatencyMS:           c.latency,
			TestLatencyMS:       oldTestLatency[c.key], // preserve manual retest latency across refresh
			TestHistoryJSON:     hist,
			ConsecutiveFailures: oldFailStreak[c.key],
			Healthy:             true,
			Blacklisted:         false,
			NodeKey:             c.key,
			ExitIP:              oldExitIP[c.key],
			LastError:           "",
			LastTestAt:          &now,
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		if err := s.db.WithContext(ctx).Where("node_key = ?", c.key).Assign(row).FirstOrCreate(&row).Error; err != nil {
			log.Printf("proxy_pool: upsert node %s failed: %v", c.key, err)
		}
	}

	_ = s.db.WithContext(ctx).Model(&relationalProxyPoolSource{}).Where("id = ?", sourceID).Updates(map[string]any{
		"last_sync_error": "",
		"last_synced_at":  now,
		"updated_at":      now,
	}).Error
	return res, nil
}

func fetchPoolSubscription(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "grok2api-proxy-pool/1.0")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("订阅请求失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// RunScheduledRefresh pulls enabled subscriptions on a 1-hour cadence (or the
// per-source RefreshInterval). Skips when another pool job is already running.
func (s *Service) RunScheduledRefresh(ctx context.Context) error {
	if current, ok := s.GetCurrentJob(); ok && current.Running {
		slog.Info("proxy_pool_scheduled_refresh_skipped", "reason", "job_running", "job_type", current.Type, "job_id", current.ID)
		return nil
	}
	sources, err := s.ListSources(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	due := make([]domain.PoolSource, 0, len(sources))
	for _, source := range sources {
		if !source.Enabled {
			continue
		}
		intervalSec := source.RefreshInterval
		if intervalSec < 60 {
			intervalSec = 3600 // default 1 hour
		}
		if source.LastSyncedAt != nil {
			elapsed := now.Sub(source.LastSyncedAt.UTC())
			if elapsed < time.Duration(intervalSec)*time.Second {
				continue
			}
		}
		due = append(due, source)
	}
	if len(due) == 0 {
		slog.Info("proxy_pool_scheduled_refresh_skipped", "reason", "no_due_sources")
		return nil
	}

	cfg := s.Config()
	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	id, err := s.startJob(domain.JobRefresh, len(due), concurrency)
	if err != nil {
		slog.Info("proxy_pool_scheduled_refresh_skipped", "reason", err.Error())
		return nil
	}

	var total domain.RefreshResult
	done := 0
	for _, source := range due {
		result, refreshErr := s.RefreshSource(ctx, source.ID)
		if refreshErr != nil {
			_ = s.db.WithContext(ctx).Model(&relationalProxyPoolSource{}).Where("id = ?", source.ID).Updates(map[string]any{
				"last_sync_error": refreshErr.Error(),
				"updated_at":      nowUTC(),
			}).Error
			slog.Warn("proxy_pool_scheduled_refresh_source_failed", "source_id", source.ID, "error", refreshErr)
		} else {
			total.Parsed += result.Parsed
			total.Tested += result.Tested
			total.Healthy += result.Healthy
			total.Promoted += result.Promoted
			total.Skipped += result.Skipped
			total.Blacklisted += result.Blacklisted
		}
		done++
		s.updateJobProgress(id, done, total.Healthy, total.Blacklisted)
	}
	if err := s.RestartListeners(ctx); err != nil {
		slog.Warn("proxy_pool_scheduled_refresh_restart_failed", "error", err)
	}
	s.finishJob(id, nil)
	slog.Info("proxy_pool_scheduled_refresh",
		"sources", len(due),
		"parsed", total.Parsed,
		"tested", total.Tested,
		"healthy", total.Healthy,
		"promoted", total.Promoted,
		"job_id", id,
	)
	return nil
}
