package proxypool

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/chenyme/grok2api/backend/internal/application/proxypool/sbox"
	domain "github.com/chenyme/grok2api/backend/internal/domain/proxypool"
	"github.com/chenyme/grok2api/backend/internal/repository"
	"gorm.io/gorm"
)

type SecretStore interface {
	Encrypt(string) (string, error)
	Decrypt(string) (string, error)
}

// ProbeProviderResolver returns the egress operations probe provider
// ("ipinfo" or "cloudflare") so pool tests match 测试代理.
type ProbeProviderResolver func(ctx context.Context) string

type Service struct {
	db     *gorm.DB
	cipher SecretStore

	mu                   sync.RWMutex
	config               domain.PoolConfig
	runtime              *sbox.Runtime
	jobs      map[string]domain.JobStatus
	probeProviderResolve ProbeProviderResolver
}

func NewService(db *gorm.DB, cipher SecretStore) *Service {
	return &Service{
		db:      db,
		cipher:  cipher,
		runtime: sbox.NewRuntime(false),
		jobs:    make(map[string]domain.JobStatus),
		config: domain.PoolConfig{
			BasePort:        24000,
			MaxLatencyMS:    3000,
			Concurrency:     16,
			ExportHost:      "127.0.0.1",
			ExportScheme:    "http",
			BlacklistTTL:    24 * time.Hour,
			TestInterval:    5 * time.Minute,
			RefreshInterval: time.Hour,
		},
	}
}

// SetProbeProviderResolver injects the egress operations ProbeProvider so pool
// speed tests use the same endpoint family as 出口代理「测试代理」.
func (s *Service) SetProbeProviderResolver(fn ProbeProviderResolver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.probeProviderResolve = fn
}

func (s *Service) currentProbeProvider(ctx context.Context) string {
	s.mu.RLock()
	fn := s.probeProviderResolve
	s.mu.RUnlock()
	if fn != nil {
		if p := strings.TrimSpace(fn(ctx)); p != "" {
			return sbox.NormalizeProbeProvider(p)
		}
	}
	return sbox.DefaultProbeProvider
}

func (s *Service) Config() domain.PoolConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *Service) LoadConfig(ctx context.Context) error {
	var row relationalProxyPoolConfig
	err := s.db.WithContext(ctx).First(&row, 1).Error
	if err == gorm.ErrRecordNotFound {
		return s.UpdatePoolConfig(ctx, s.Config())
	}
	if err != nil {
		return err
	}
	cfg := domain.PoolConfig{
		BasePort:                   uint16(row.BasePort),
		MaxLatencyMS:               row.MaxLatencyMS,
		Concurrency:                row.Concurrency,
		ExportHost:                 row.ExportHost,
		ExportScheme:               row.ExportScheme,
		BlacklistTTL:               time.Duration(row.BlacklistTTLSeconds) * time.Second,
		TestInterval:               time.Duration(row.TestIntervalSeconds) * time.Second,
		RefreshInterval:            time.Duration(row.RefreshIntervalSeconds) * time.Second,
		MaxSubscriptionExportNodes: row.MaxSubscriptionExportNodes,
	}
	s.mu.Lock()
	s.config = normalizePoolConfig(cfg)
	s.mu.Unlock()
	return nil
}

func (s *Service) UpdatePoolConfig(ctx context.Context, cfg domain.PoolConfig) error {
	cfg = normalizePoolConfig(cfg)
	row := relationalProxyPoolConfig{
		ID:                         1,
		BasePort:                   int(cfg.BasePort),
		MaxLatencyMS:               cfg.MaxLatencyMS,
		Concurrency:                cfg.Concurrency,
		ExportHost:                 cfg.ExportHost,
		ExportScheme:               cfg.ExportScheme,
		BlacklistTTLSeconds:        int(cfg.BlacklistTTL.Seconds()),
		TestIntervalSeconds:        int(cfg.TestInterval.Seconds()),
		RefreshIntervalSeconds:     int(cfg.RefreshInterval.Seconds()),
		MaxSubscriptionExportNodes: cfg.MaxSubscriptionExportNodes,
		UpdatedAt:                  time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		return err
	}
	s.mu.Lock()
	s.config = cfg
	s.mu.Unlock()
	return nil
}

func normalizePoolConfig(cfg domain.PoolConfig) domain.PoolConfig {
	if cfg.BasePort <= 0 {
		cfg.BasePort = 24000
	}
	if cfg.MaxLatencyMS <= 0 {
		cfg.MaxLatencyMS = 3000
	}
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 16
	}
	if cfg.ExportHost == "" {
		cfg.ExportHost = "127.0.0.1"
	}
	if cfg.ExportScheme == "" {
		cfg.ExportScheme = "http"
	}
	if cfg.BlacklistTTL <= 0 {
		cfg.BlacklistTTL = 24 * time.Hour
	}
	if cfg.TestInterval < time.Minute {
		cfg.TestInterval = 5 * time.Minute
	}
	if cfg.RefreshInterval < time.Minute {
		cfg.RefreshInterval = time.Hour
	}
	if cfg.MaxSubscriptionExportNodes < 0 {
		cfg.MaxSubscriptionExportNodes = 0
	}
	return cfg
}

// maxSubscriptionExportNodes is kept as a soft default for older configs that
// still lack MaxSubscriptionExportNodes. 0 means auto (all healthy nodes).
const defaultMaxSubscriptionExportNodes = 0

func (s *Service) GenerateSubscription(ctx context.Context) (string, error) {
	nodes, err := s.ListValidNodes(ctx)
	if err != nil {
		return "", err
	}
	cfg := s.Config()
	maxExport := cfg.MaxSubscriptionExportNodes
	if maxExport < 0 {
		maxExport = defaultMaxSubscriptionExportNodes
	}
	var b strings.Builder
	b.WriteString("# grok2api built-in proxy pool\n")
	// ListValidNodes is ordered by port ASC; rebalance keeps the most stable
	// nodes on the lowest ports. Export min(configured, actual); 0 = all.
	exported := 0
	for _, node := range nodes {
		if node.Blacklisted || !node.Healthy || node.Port == 0 {
			continue
		}
		if maxExport > 0 && exported >= maxExport {
			break
		}
		line := fmt.Sprintf("%s://%s:%d", cfg.ExportScheme, cfg.ExportHost, node.Port)
		s.mu.RLock()
		rt := s.runtime
		s.mu.RUnlock()
		listening := rt != nil && rt.Listening(node.Port)
		if !listening {
			if proxy, decErr := s.cipher.Decrypt(node.ProxyURL); decErr == nil && strings.TrimSpace(proxy) != "" {
				line = strings.TrimSpace(proxy)
			}
		}
		b.WriteString(line)
		b.WriteByte('\n')
		exported++
	}
	return b.String(), nil
}

func (s *Service) ListValidNodes(ctx context.Context) ([]domain.PoolNode, error) {
	var rows []relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Where("healthy = ? AND blacklisted = ?", true, false).Order("port ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.PoolNode, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPoolNode(row))
	}
	return out, nil
}

func (s *Service) ListSources(ctx context.Context) ([]domain.PoolSource, error) {
	var rows []relationalProxyPoolSource
	if err := s.db.WithContext(ctx).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.PoolSource, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPoolSource(row, s.cipher))
	}
	return out, nil
}

func (s *Service) ListBlacklist(ctx context.Context) ([]domain.BlacklistEntry, error) {
	var rows []relationalProxyPoolBlacklist
	if err := s.db.WithContext(ctx).Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]domain.BlacklistEntry, 0, len(rows))
	for _, row := range rows {
		if row.Until != nil && row.Until.Before(now) {
			continue
		}
		out = append(out, domain.BlacklistEntry{
			Key:     row.NodeKey,
			Reason:  row.Reason,
			Until:   row.Until,
			Created: row.CreatedAt,
		})
	}
	return out, nil
}

// ListBlacklistPage returns a page of active blacklist entries with total count.
func (s *Service) ListBlacklistPage(ctx context.Context, page, pageSize int) ([]domain.BlacklistEntry, int64, error) {
	page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
	now := time.Now().UTC()
	base := s.db.WithContext(ctx).Model(&relationalProxyPoolBlacklist{}).
		Where("until IS NULL OR until > ?", now)

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []relationalProxyPoolBlacklist
	if err := s.db.WithContext(ctx).
		Where("until IS NULL OR until > ?", now).
		Order("created_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]domain.BlacklistEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.BlacklistEntry{
			Key:     row.NodeKey,
			Reason:  row.Reason,
			Until:   row.Until,
			Created: row.CreatedAt,
		})
	}
	return out, total, nil
}

func (s *Service) CreateSource(ctx context.Context, name, rawURL string, enabled bool, refreshInterval int) (domain.PoolSource, error) {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if name == "" || rawURL == "" {
		return domain.PoolSource{}, fmt.Errorf("名称和订阅地址不能为空")
	}
	if refreshInterval < 60 {
		refreshInterval = 3600
	}
	enc, err := s.cipher.Encrypt(rawURL)
	if err != nil {
		return domain.PoolSource{}, err
	}
	now := time.Now().UTC()
	row := relationalProxyPoolSource{
		Name:             name,
		EncryptedURL:     enc,
		Enabled:          enabled,
		RefreshInterval:  refreshInterval,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return domain.PoolSource{}, err
	}
	return toPoolSource(row, s.cipher), nil
}

// UpdateSource updates name/enabled/interval. Empty rawURL keeps the existing subscription URL.
func (s *Service) UpdateSource(ctx context.Context, id uint64, name, rawURL string, enabled bool, refreshInterval int) (domain.PoolSource, error) {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if id == 0 {
		return domain.PoolSource{}, fmt.Errorf("订阅源 ID 无效")
	}
	if name == "" {
		return domain.PoolSource{}, fmt.Errorf("名称不能为空")
	}
	if refreshInterval < 60 {
		refreshInterval = 3600
	}
	var row relationalProxyPoolSource
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		return domain.PoolSource{}, err
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"name":             name,
		"enabled":          enabled,
		"refresh_interval": refreshInterval,
		"updated_at":       now,
	}
	if rawURL != "" {
		enc, err := s.cipher.Encrypt(rawURL)
		if err != nil {
			return domain.PoolSource{}, err
		}
		updates["encrypted_url"] = enc
		row.EncryptedURL = enc
	}
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolSource{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return domain.PoolSource{}, err
	}
	row.Name = name
	row.Enabled = enabled
	row.RefreshInterval = refreshInterval
	row.UpdatedAt = now
	return toPoolSource(row, s.cipher), nil
}

func (s *Service) DeleteSource(ctx context.Context, id uint64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("source_id = ?", id).Delete(&relationalProxyPoolNode{}).Error; err != nil {
			return err
		}
		return tx.Delete(&relationalProxyPoolSource{}, id).Error
	})
}

func (s *Service) AddBlacklist(ctx context.Context, key, reason string, duration time.Duration) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("黑名单键不能为空")
	}
	now := time.Now().UTC()
	var until *time.Time
	if duration > 0 {
		t := now.Add(duration)
		until = &t
	}
	row := relationalProxyPoolBlacklist{
		NodeKey:   key,
		Reason:    reason,
		Until:     until,
		CreatedAt: now,
	}
	if err := s.db.WithContext(ctx).Where("node_key = ?", key).Assign(row).FirstOrCreate(&row).Error; err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("node_key = ?", key).Updates(map[string]any{
		"blacklisted": true,
		"updated_at":  now,
	}).Error; err != nil {
		return err
	}
	// Rebuild multi-port sing-box without the blacklisted node.
	_ = s.RestartListeners(ctx)
	return nil
}

func (s *Service) RemoveBlacklist(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("node_key = ?", key).Delete(&relationalProxyPoolBlacklist{}).Error; err != nil {
			return err
		}
		return tx.Model(&relationalProxyPoolNode{}).Where("node_key = ?", key).Updates(map[string]any{
			"blacklisted": false,
			"updated_at":  time.Now().UTC(),
		}).Error
	})
}

func (s *Service) BlacklistByNodeKey(ctx context.Context, key, reason string) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	cfg := s.Config()
	return s.AddBlacklist(ctx, key, reason, cfg.BlacklistTTL)
}

func (s *Service) BlacklistByPort(ctx context.Context, port uint16, reason string) error {
	var row relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Where("port = ?", port).First(&row).Error; err != nil {
		return err
	}
	return s.BlacklistByNodeKey(ctx, row.NodeKey, reason)
}

// ClearBlacklist removes every blacklist entry and clears node blacklisted flags.
func (s *Service) ClearBlacklist(ctx context.Context) (int64, error) {
	var deleted int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Where("1 = 1").Delete(&relationalProxyPoolBlacklist{})
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected
		return tx.Model(&relationalProxyPoolNode{}).Where("blacklisted = ?", true).Updates(map[string]any{
			"blacklisted": false,
			"updated_at":  time.Now().UTC(),
		}).Error
	})
	if err != nil {
		return 0, err
	}
	_ = s.RestartListeners(ctx)
	return deleted, nil
}

func (s *Service) ListNodes(ctx context.Context) ([]domain.PoolNode, error) {
	nodes, _, err := s.ListNodesPage(ctx, 1, repository.MaxPageSize)
	return nodes, err
}

func (s *Service) CountValidNodes(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("healthy = ? AND blacklisted = ?", true, false).Count(&count).Error
	return count, err
}

// NodeListStats summarizes pool node counts for management UI actions.
type NodeListStats struct {
	Total      int64
	Healthy    int64 // healthy && !blacklisted — 有效节点
	Unhealthy  int64 // !healthy && !blacklisted — 不可用节点
	Blacklisted int64
}

// ListNodesPage returns a page of pool nodes ordered by port.
func (s *Service) ListNodesPage(ctx context.Context, page, pageSize int) ([]domain.PoolNode, NodeListStats, error) {
	page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
	var stats NodeListStats
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Count(&stats.Total).Error; err != nil {
		return nil, stats, err
	}
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("healthy = ? AND blacklisted = ?", true, false).Count(&stats.Healthy).Error; err != nil {
		return nil, stats, err
	}
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("healthy = ? AND blacklisted = ?", false, false).Count(&stats.Unhealthy).Error; err != nil {
		return nil, stats, err
	}
	if err := s.db.WithContext(ctx).Model(&relationalProxyPoolNode{}).Where("blacklisted = ?", true).Count(&stats.Blacklisted).Error; err != nil {
		return nil, stats, err
	}
	var rows []relationalProxyPoolNode
	if err := s.db.WithContext(ctx).Order("port ASC, id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, stats, err
	}
	out := make([]domain.PoolNode, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPoolNode(row))
	}
	return out, stats, nil
}



func (s *Service) startJob(jobType domain.JobType, total, concurrency int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.Running {
			return "", fmt.Errorf("another job is already running: %s", j.Type)
		}
	}
	id := fmt.Sprintf("%s-%d", jobType, time.Now().UnixNano())
	s.jobs[id] = domain.JobStatus{
		ID:          id,
		Type:        jobType,
		Running:     true,
		StartedAt:   time.Now().UTC(),
		Total:       total,
		Done:        0,
		Healthy:     0,
		Failed:      0,
		Concurrency: concurrency,
	}
	return id, nil
}

func (s *Service) updateJobProgress(id string, done, healthy, failed int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.jobs[id]; ok {
		j.Done = done
		j.Healthy = healthy
		j.Failed = failed
		s.jobs[id] = j
	}
}

func (s *Service) finishJob(id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.jobs[id]; ok {
		now := time.Now().UTC()
		j.Running = false
		j.FinishedAt = &now
		if err != nil {
			j.Error = err.Error()
		}
		s.jobs[id] = j
	}
	// Keep only the latest few finished jobs to bound memory.
	const keep = 5
	type ranked struct {
		id string
		at time.Time
	}
	finished := make([]ranked, 0, len(s.jobs))
	for jid, j := range s.jobs {
		if j.Running {
			continue
		}
		at := j.StartedAt
		if j.FinishedAt != nil {
			at = *j.FinishedAt
		}
		finished = append(finished, ranked{id: jid, at: at})
	}
	if len(finished) <= keep {
		return
	}
	// Sort oldest first and drop extras.
	for i := 0; i < len(finished); i++ {
		for k := i + 1; k < len(finished); k++ {
			if finished[k].at.Before(finished[i].at) {
				finished[i], finished[k] = finished[k], finished[i]
			}
		}
	}
	drop := len(finished) - keep
	for i := 0; i < drop; i++ {
		delete(s.jobs, finished[i].id)
	}
}

func (s *Service) GetJobStatus(id string) (domain.JobStatus, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[id]
	return j, ok
}

func (s *Service) GetCurrentJob() (domain.JobStatus, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var latest domain.JobStatus
	found := false
	for _, j := range s.jobs {
		if j.Running {
			return j, true
		}
		if !found || j.StartedAt.After(latest.StartedAt) {
			latest = j
			found = true
		}
	}
	return latest, found
}

func (s *Service) ListJobs() []domain.JobStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.JobStatus, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j)
	}
	return out
}
