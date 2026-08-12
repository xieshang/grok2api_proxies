package proxypool

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	domain "github.com/chenyme/grok2api/backend/internal/domain/proxypool"
	"github.com/chenyme/grok2api/backend/internal/repository"
	"github.com/chenyme/grok2api/backend/internal/shared/response"
	"github.com/gin-gonic/gin"
)

// RegisterHTTP mounts proxy-pool management endpoints under the given group.
func RegisterHTTP(router *gin.RouterGroup, service *Service) {
	if service == nil {
		return
	}

	router.GET("/proxy-pool/sources", func(c *gin.Context) {
		values, err := service.ListSources(c.Request.Context())
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_list_failed", "list sources failed")
			return
		}
		items := make([]gin.H, 0, len(values))
		for _, value := range values {
			items = append(items, gin.H{
				"id":              strconv.FormatUint(value.ID, 10),
				"name":            value.Name,
				"urlConfigured":   value.URLConfigured,
				"enabled":         value.Enabled,
				"refreshInterval": value.RefreshInterval,
				"lastSyncError":   value.LastSyncError,
				"lastSyncedAt":    value.LastSyncedAt,
				"createdAt":       value.CreatedAt,
				"updatedAt":       value.UpdatedAt,
			})
		}
		response.Success(c, http.StatusOK, gin.H{"items": items})
	})

	router.POST("/proxy-pool/sources", func(c *gin.Context) {
		var req struct {
			Name            string `json:"name"`
			URL             string `json:"url"`
			Enabled         bool   `json:"enabled"`
			RefreshInterval int    `json:"refreshInterval"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "invalid_body", "invalid body")
			return
		}
		value, err := service.CreateSource(c.Request.Context(), req.Name, req.URL, req.Enabled, req.RefreshInterval)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "proxy_pool_create_failed", err.Error())
			return
		}
		response.Success(c, http.StatusCreated, gin.H{
			"id":              strconv.FormatUint(value.ID, 10),
			"name":            value.Name,
			"urlConfigured":   value.URLConfigured,
			"enabled":         value.Enabled,
			"refreshInterval": value.RefreshInterval,
			"lastSyncError":   value.LastSyncError,
			"lastSyncedAt":    value.LastSyncedAt,
			"createdAt":       value.CreatedAt,
			"updatedAt":       value.UpdatedAt,
		})
	})

	router.PUT("/proxy-pool/sources/:id", func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil || id == 0 {
			response.Error(c, http.StatusBadRequest, "invalid_id", "invalid id")
			return
		}
		var req struct {
			Name            string `json:"name"`
			URL             string `json:"url"`
			Enabled         bool   `json:"enabled"`
			RefreshInterval int    `json:"refreshInterval"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "invalid_body", "invalid body")
			return
		}
		value, err := service.UpdateSource(c.Request.Context(), id, req.Name, req.URL, req.Enabled, req.RefreshInterval)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "proxy_pool_update_failed", err.Error())
			return
		}
		response.Success(c, http.StatusOK, gin.H{
			"id":              strconv.FormatUint(value.ID, 10),
			"name":            value.Name,
			"urlConfigured":   value.URLConfigured,
			"enabled":         value.Enabled,
			"refreshInterval": value.RefreshInterval,
			"lastSyncError":   value.LastSyncError,
			"lastSyncedAt":    value.LastSyncedAt,
			"createdAt":       value.CreatedAt,
			"updatedAt":       value.UpdatedAt,
		})
	})

	router.DELETE("/proxy-pool/sources/:id", func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil || id == 0 {
			response.Error(c, http.StatusBadRequest, "invalid_id", "invalid id")
			return
		}
		if err := service.DeleteSource(c.Request.Context(), id); err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_delete_failed", "delete failed")
			return
		}
		response.Success(c, http.StatusOK, gin.H{"deleted": true})
	})

	router.GET("/proxy-pool/nodes", func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
		page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
		values, stats, err := service.ListNodesPage(c.Request.Context(), page, pageSize)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_list_failed", "list nodes failed")
			return
		}
		items := make([]gin.H, 0, len(values))
		for _, node := range values {
			items = append(items, gin.H{
				"id":                  strconv.FormatUint(node.ID, 10),
				"sourceId":            strconv.FormatUint(node.SourceID, 10),
				"name":                node.Name,
				"port":                node.Port,
				"latencyMs":           node.LatencyMS,
				"testLatencyMs":       node.TestLatencyMS,
				"testHistory":         node.TestHistory,
				"consecutiveFailures": node.ConsecutiveFailures,
				"healthy":             node.Healthy,
				"blacklisted":         node.Blacklisted,
				"nodeKey":             node.NodeKey,
				"exitIp":              node.ExitIP,
				"lastError":           node.LastError,
				"lastTestAt":          node.LastTestAt,
				"createdAt":           node.CreatedAt,
				"updatedAt":           node.UpdatedAt,
			})
		}
		response.Success(c, http.StatusOK, gin.H{
			"items":         items,
			"page":          page,
			"pageSize":      pageSize,
			"total":         stats.Total,
			"healthyTotal":  stats.Healthy,
			"unhealthyTotal": stats.Unhealthy,
			"blacklistedTotal": stats.Blacklisted,
		})
	})

	router.POST("/proxy-pool/refresh", func(c *gin.Context) {
		id, err := service.StartRefreshAll(c.Request.Context())
		if err != nil {
			if strings.Contains(err.Error(), "already running") {
				response.Error(c, http.StatusConflict, "proxy_pool_job_busy", err.Error())
				return
			}
			response.Error(c, http.StatusInternalServerError, "proxy_pool_refresh_failed", err.Error())
			return
		}
		response.Success(c, http.StatusAccepted, gin.H{
			"jobId":   id,
			"started": true,
		})
	})

	router.POST("/proxy-pool/nodes/test-all", func(c *gin.Context) {
		id, err := service.StartTestAllNodes(c.Request.Context())
		if err != nil {
			if strings.Contains(err.Error(), "already running") {
				response.Error(c, http.StatusConflict, "proxy_pool_job_busy", err.Error())
				return
			}
			response.Error(c, http.StatusInternalServerError, "proxy_pool_test_failed", err.Error())
			return
		}
		response.Success(c, http.StatusAccepted, gin.H{
			"jobId":   id,
			"started": true,
		})
	})

	router.POST("/proxy-pool/nodes/test-failed", func(c *gin.Context) {
		id, err := service.StartTestFailedNodes(c.Request.Context())
		if err != nil {
			if strings.Contains(err.Error(), "already running") {
				response.Error(c, http.StatusConflict, "proxy_pool_job_busy", err.Error())
				return
			}
			response.Error(c, http.StatusInternalServerError, "proxy_pool_test_failed", err.Error())
			return
		}
		response.Success(c, http.StatusAccepted, gin.H{
			"jobId":   id,
			"started": true,
		})
	})

	router.GET("/proxy-pool/jobs", func(c *gin.Context) {
		current, ok := service.GetCurrentJob()
		items := service.ListJobs()
		payload := gin.H{
			"items": jobListToGin(items),
		}
		if ok {
			payload["current"] = jobToGin(current)
		} else {
			payload["current"] = nil
		}
		response.Success(c, http.StatusOK, payload)
	})

	router.GET("/proxy-pool/jobs/:id", func(c *gin.Context) {
		id := c.Param("id")
		job, ok := service.GetJobStatus(id)
		if !ok {
			response.Error(c, http.StatusNotFound, "proxy_pool_job_not_found", "job not found")
			return
		}
		response.Success(c, http.StatusOK, jobToGin(job))
	})

	router.POST("/proxy-pool/nodes/:id/test", func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil || id == 0 {
			response.Error(c, http.StatusBadRequest, "invalid_id", "invalid id")
			return
		}
		result, err := service.TestNode(c.Request.Context(), id)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_test_failed", err.Error())
			return
		}
		response.Success(c, http.StatusOK, gin.H{
			"id":            strconv.FormatUint(result.ID, 10),
			"testLatencyMs": result.TestLatencyMS,
			"testHistory":   result.TestHistory,
			"exitIp":        result.ExitIP,
			"healthy":       result.Healthy,
			"error":         result.Error,
			"lastTestAt":    result.LastTestAt,
			"removed":       result.Removed,
		})
	})

	router.GET("/proxy-pool/blacklist", func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
		page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
		values, total, err := service.ListBlacklistPage(c.Request.Context(), page, pageSize)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_list_failed", "list blacklist failed")
			return
		}
		items := make([]gin.H, 0, len(values))
		for _, value := range values {
			items = append(items, gin.H{
				"key":     value.Key,
				"reason":  value.Reason,
				"until":   value.Until,
				"created": value.Created,
			})
		}
		response.Success(c, http.StatusOK, gin.H{
			"items":    items,
			"page":     page,
			"pageSize": pageSize,
			"total":    total,
		})
	})

	router.POST("/proxy-pool/blacklist", func(c *gin.Context) {
		var req struct {
			Key      string `json:"key"`
			Reason   string `json:"reason"`
			Duration int    `json:"durationSeconds"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "invalid_body", "invalid body")
			return
		}
		dur := time.Duration(req.Duration) * time.Second
		if dur <= 0 {
			dur = service.Config().BlacklistTTL
		}
		if err := service.AddBlacklist(c.Request.Context(), req.Key, req.Reason, dur); err != nil {
			response.Error(c, http.StatusBadRequest, "proxy_pool_blacklist_failed", err.Error())
			return
		}
		response.Success(c, http.StatusOK, gin.H{"ok": true})
	})

	router.DELETE("/proxy-pool/blacklist", func(c *gin.Context) {
		deleted, err := service.ClearBlacklist(c.Request.Context())
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_blacklist_failed", "clear failed")
			return
		}
		response.Success(c, http.StatusOK, gin.H{"deleted": deleted})
	})

	router.DELETE("/proxy-pool/blacklist/:key", func(c *gin.Context) {
		key := c.Param("key")
		if err := service.RemoveBlacklist(c.Request.Context(), key); err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_blacklist_failed", "remove failed")
			return
		}
		response.Success(c, http.StatusOK, gin.H{"deleted": true})
	})

	router.GET("/proxy-pool/subscription", func(c *gin.Context) {
		content, err := service.GenerateSubscription(c.Request.Context())
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "proxy_pool_subscription_failed", "generate failed")
			return
		}
		// plain text intentionally outside admin JSON envelope for subscription clients
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(content))
	})

	router.GET("/proxy-pool/config", func(c *gin.Context) {
		cfg := service.Config()
		response.Success(c, http.StatusOK, gin.H{
			"basePort":                     cfg.BasePort,
			"maxLatencyMs":                 cfg.MaxLatencyMS,
			"concurrency":                  cfg.Concurrency,
			"exportHost":                   cfg.ExportHost,
			"exportScheme":                 cfg.ExportScheme,
			"blacklistTtlSeconds":          int(cfg.BlacklistTTL.Seconds()),
			"testIntervalSeconds":          int(cfg.TestInterval.Seconds()),
			"refreshIntervalSeconds":       int(cfg.RefreshInterval.Seconds()),
			"maxSubscriptionExportNodes":   cfg.MaxSubscriptionExportNodes,
		})
	})

	router.PUT("/proxy-pool/config", func(c *gin.Context) {
		var req struct {
			BasePort                   uint16 `json:"basePort"`
			MaxLatencyMS               int    `json:"maxLatencyMs"`
			Concurrency                int    `json:"concurrency"`
			ExportHost                 string `json:"exportHost"`
			ExportScheme               string `json:"exportScheme"`
			BlacklistTTLSeconds        int    `json:"blacklistTtlSeconds"`
			TestIntervalSeconds        int    `json:"testIntervalSeconds"`
			RefreshIntervalSeconds     int    `json:"refreshIntervalSeconds"`
			MaxSubscriptionExportNodes int    `json:"maxSubscriptionExportNodes"`
			// legacy alias
			BlacklistTTL int `json:"blacklistTtl"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "invalid_body", "invalid body")
			return
		}
		ttlSec := req.BlacklistTTLSeconds
		if ttlSec <= 0 {
			ttlSec = req.BlacklistTTL
		}
		cfg := domain.PoolConfig{
			BasePort:                   req.BasePort,
			MaxLatencyMS:               req.MaxLatencyMS,
			Concurrency:                req.Concurrency,
			ExportHost:                 req.ExportHost,
			ExportScheme:               req.ExportScheme,
			BlacklistTTL:               time.Duration(ttlSec) * time.Second,
			TestInterval:               time.Duration(req.TestIntervalSeconds) * time.Second,
			RefreshInterval:            time.Duration(req.RefreshIntervalSeconds) * time.Second,
			MaxSubscriptionExportNodes: req.MaxSubscriptionExportNodes,
		}
		if err := service.UpdatePoolConfig(c.Request.Context(), cfg); err != nil {
			response.Error(c, http.StatusBadRequest, "proxy_pool_config_failed", err.Error())
			return
		}
		response.Success(c, http.StatusOK, gin.H{
			"basePort":                     cfg.BasePort,
			"maxLatencyMs":                 cfg.MaxLatencyMS,
			"concurrency":                  cfg.Concurrency,
			"exportHost":                   cfg.ExportHost,
			"exportScheme":                 cfg.ExportScheme,
			"blacklistTtlSeconds":          int(cfg.BlacklistTTL.Seconds()),
			"testIntervalSeconds":          int(cfg.TestInterval.Seconds()),
			"refreshIntervalSeconds":       int(cfg.RefreshInterval.Seconds()),
			"maxSubscriptionExportNodes":   cfg.MaxSubscriptionExportNodes,
		})
	})

}


func jobToGin(job domain.JobStatus) gin.H {
	var finished any
	if job.FinishedAt != nil {
		finished = job.FinishedAt
	}
	return gin.H{
		"id":          job.ID,
		"type":        string(job.Type),
		"running":     job.Running,
		"startedAt":   job.StartedAt,
		"finishedAt":  finished,
		"total":       job.Total,
		"done":        job.Done,
		"healthy":     job.Healthy,
		"failed":      job.Failed,
		"error":       job.Error,
		"concurrency": job.Concurrency,
	}
}

func jobListToGin(items []domain.JobStatus) []gin.H {
	out := make([]gin.H, 0, len(items))
	for _, item := range items {
		out = append(out, jobToGin(item))
	}
	return out
}
