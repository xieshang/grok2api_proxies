package proxypool

import "time"

// PoolSource is an upstream Clash/URI subscription feeding the built-in pool.
type PoolSource struct {
	ID              uint64
	Name            string
	URLConfigured   bool
	Enabled         bool
	RefreshInterval int
	LastSyncError   string
	LastSyncedAt    *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// PoolNode is one latency-validated proxy endpoint with a dedicated local port.
type PoolNode struct {
	ID                  uint64
	SourceID            uint64
	Name                string
	// ProxyURL is encrypted at rest; public APIs never return the raw secret.
	ProxyURL            string
	Port                uint16
	LatencyMS           int // admission latency from refresh
	TestLatencyMS       int // latest retest latency
	TestHistory         []int // last up to 4 results; success=ms, failure=-1
	ConsecutiveFailures int
	Healthy             bool
	Blacklisted         bool
	NodeKey             string
	ExitIP              string
	LastError           string
	LastTestAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// PublicPoolNode is the management DTO without secrets.
type PublicPoolNode struct {
	ID                  uint64
	SourceID            uint64
	Name                string
	Port                uint16
	LatencyMS           int
	TestLatencyMS       int
	TestHistory         []int
	ConsecutiveFailures int
	Healthy             bool
	Blacklisted         bool
	NodeKey             string
	ExitIP              string
	LastError           string
	LastTestAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type PoolConfig struct {
	BasePort               uint16        `json:"basePort"`
	MaxLatencyMS           int           `json:"maxLatencyMs"`
	Concurrency            int           `json:"concurrency"`
	ExportHost             string        `json:"exportHost"`
	ExportScheme           string        `json:"exportScheme"`
	BlacklistTTL           time.Duration `json:"blacklistTtl"`
	TestInterval           time.Duration `json:"testInterval"` // 5m default
	RefreshInterval        time.Duration `json:"refreshInterval"` // 1h default
	// MaxSubscriptionExportNodes controls built-in proxy pool subscription size.
	// 0 = auto (all healthy non-blacklisted nodes).
	MaxSubscriptionExportNodes int `json:"maxSubscriptionExportNodes"`
}

type BlacklistEntry struct {
	Key     string
	Reason  string
	Until   *time.Time
	Created time.Time
}

type RefreshResult struct {
	Parsed      int
	Tested      int
	Healthy     int
	Promoted    int
	Skipped     int
	Blacklisted int
}

// TestResult summarizes a manual speed-test run over pool nodes.
type TestResult struct {
	Tested  int
	Healthy int
	Failed  int
}

// NodeTestResult is the outcome of testing a single pool node.
type NodeTestResult struct {
	ID            uint64
	TestLatencyMS int
	TestHistory   []int
	ExitIP        string
	Healthy       bool
	Error         string
	LastTestAt    *time.Time
	Removed       bool
}

// JobType identifies a long-running proxy-pool background job.
type JobType string

const (
	JobTestAll    JobType = "test_all"
	JobTestFailed JobType = "test_failed"
	JobRefresh    JobType = "refresh"
)

// JobStatus is the in-memory snapshot of a background job (test-all / refresh).
type JobStatus struct {
	ID          string
	Type        JobType
	Running     bool
	StartedAt   time.Time
	FinishedAt  *time.Time
	Total       int
	Done        int
	Healthy     int
	Failed      int
	Error       string
	Concurrency int
}
