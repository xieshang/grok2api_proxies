package proxypool

import "time"

type relationalProxyPoolSource struct {
	ID              uint64 `gorm:"primaryKey;autoIncrement"`
	Name            string `gorm:"size:160;not null;uniqueIndex"`
	EncryptedURL    string `gorm:"type:text;not null"`
	Enabled         bool   `gorm:"not null;default:true"`
	RefreshInterval int    `gorm:"not null;default:3600"`
	LastSyncError   string `gorm:"size:512;not null;default:''"`
	LastSyncedAt    *time.Time
	CreatedAt       time.Time `gorm:"not null"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (relationalProxyPoolSource) TableName() string { return "proxy_pool_sources" }

type relationalProxyPoolNode struct {
	ID                  uint64 `gorm:"primaryKey;autoIncrement"`
	SourceID            uint64 `gorm:"not null;index"`
	Name                string `gorm:"size:160;not null;default:''"`
	EncryptedProxyURL   string `gorm:"type:text;not null"`
	Port                int    `gorm:"not null;uniqueIndex;default:0"`
	LatencyMS           int    `gorm:"not null;default:0"`
	TestLatencyMS       int    `gorm:"not null;default:0"`
	TestHistoryJSON     string `gorm:"size:128;not null;default:'[]'"`
	ConsecutiveFailures int    `gorm:"not null;default:0"`
	Healthy             bool   `gorm:"not null;default:false"`
	Blacklisted         bool   `gorm:"not null;default:false;index"`
	NodeKey             string `gorm:"size:64;not null;uniqueIndex"`
	ExitIP              string `gorm:"size:64;not null;default:''"`
	LastError           string `gorm:"size:512;not null;default:''"`
	LastTestAt          *time.Time
	CreatedAt           time.Time `gorm:"not null"`
	UpdatedAt           time.Time `gorm:"not null"`
}

func (relationalProxyPoolNode) TableName() string { return "proxy_pool_nodes" }

type relationalProxyPoolBlacklist struct {
	ID        uint64 `gorm:"primaryKey;autoIncrement"`
	NodeKey   string `gorm:"size:64;not null;uniqueIndex"`
	Reason    string `gorm:"size:512;not null;default:''"`
	Until     *time.Time
	CreatedAt time.Time `gorm:"not null"`
}

func (relationalProxyPoolBlacklist) TableName() string { return "proxy_pool_blacklist" }

type relationalProxyPoolConfig struct {
	ID                         uint64 `gorm:"primaryKey;check:chk_proxy_pool_config_id,id = 1"`
	BasePort                   int    `gorm:"not null;default:24000"`
	MaxLatencyMS               int    `gorm:"not null;default:3000"`
	Concurrency                int    `gorm:"not null;default:16"`
	ExportHost                 string `gorm:"size:255;not null;default:'127.0.0.1'"`
	ExportScheme               string `gorm:"size:16;not null;default:'http'"`
	BlacklistTTLSeconds        int    `gorm:"not null;default:86400"`
	TestIntervalSeconds        int    `gorm:"not null;default:300"`
	RefreshIntervalSeconds     int    `gorm:"not null;default:3600"`
	MaxSubscriptionExportNodes int    `gorm:"not null;default:0"` // 0 = auto (all healthy)
	UpdatedAt                  time.Time `gorm:"not null"`
}

func (relationalProxyPoolConfig) TableName() string { return "proxy_pool_config" }
