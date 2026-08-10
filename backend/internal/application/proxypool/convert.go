package proxypool

import (
	"encoding/json"
	"strings"
	"time"

	domain "github.com/chenyme/grok2api/backend/internal/domain/proxypool"
)

func parseTestHistory(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []int{}
	}
	var items []int
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return []int{}
	}
	if len(items) > 4 {
		items = items[len(items)-4:]
	}
	return items
}

func toPoolSource(row relationalProxyPoolSource, cipher SecretStore) domain.PoolSource {
	_ = cipher
	return domain.PoolSource{
		ID:              row.ID,
		Name:            row.Name,
		URLConfigured:   strings.TrimSpace(row.EncryptedURL) != "",
		Enabled:         row.Enabled,
		RefreshInterval: row.RefreshInterval,
		LastSyncError:   row.LastSyncError,
		LastSyncedAt:    row.LastSyncedAt,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func toPoolNode(row relationalProxyPoolNode) domain.PoolNode {
	return domain.PoolNode{
		ID:                  row.ID,
		SourceID:            row.SourceID,
		Name:                row.Name,
		ProxyURL:            row.EncryptedProxyURL,
		Port:                uint16(row.Port),
		LatencyMS:           row.LatencyMS,
		TestLatencyMS:       row.TestLatencyMS,
		TestHistory:         parseTestHistory(row.TestHistoryJSON),
		ConsecutiveFailures: row.ConsecutiveFailures,
		Healthy:             row.Healthy,
		Blacklisted:         row.Blacklisted,
		NodeKey:             row.NodeKey,
		ExitIP:              row.ExitIP,
		LastError:           row.LastError,
		LastTestAt:          row.LastTestAt,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}
}

func toPublicNode(row relationalProxyPoolNode) domain.PublicPoolNode {
	return domain.PublicPoolNode{
		ID:                  row.ID,
		SourceID:            row.SourceID,
		Name:                row.Name,
		Port:                uint16(row.Port),
		LatencyMS:           row.LatencyMS,
		TestLatencyMS:       row.TestLatencyMS,
		TestHistory:         parseTestHistory(row.TestHistoryJSON),
		ConsecutiveFailures: row.ConsecutiveFailures,
		Healthy:             row.Healthy,
		Blacklisted:         row.Blacklisted,
		NodeKey:             row.NodeKey,
		ExitIP:              row.ExitIP,
		LastError:           row.LastError,
		LastTestAt:          row.LastTestAt,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}
}

func publicNodes(rows []relationalProxyPoolNode) []domain.PublicPoolNode {
	out := make([]domain.PublicPoolNode, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPublicNode(row))
	}
	return out
}

func nowUTC() time.Time { return time.Now().UTC() }
