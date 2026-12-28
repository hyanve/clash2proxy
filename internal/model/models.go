package model

import "time"

type AdminUser struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Subscription struct {
	ID                int64      `json:"id"`
	Name              string     `json:"name"`
	SourceType        string     `json:"source_type"` // "url", "file", "manual"
	URL               string     `json:"url"`         // encrypted at rest
	ProxyMode         string     `json:"proxy_mode"`  // "direct", "pool", "custom"
	ProxyURL          string     `json:"proxy_url"`   // encrypted at rest (for custom mode)
	AutoUpdateMinutes int        `json:"auto_update_minutes"`
	IncludeRegex      string     `json:"include_regex"`
	ExcludeRegex      string     `json:"exclude_regex"`
	Enabled           bool       `json:"enabled"`
	UploadBytes       int64      `json:"upload_bytes"`
	DownloadBytes     int64      `json:"download_bytes"`
	TotalBytes        int64      `json:"total_bytes"`
	ExpireAt          *time.Time `json:"expire_at,omitempty"`
	NodeCount         int        `json:"node_count"`
	LastError         string     `json:"last_error"`
	LastSyncAt        *time.Time `json:"last_sync_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type Node struct {
	ID             int64      `json:"id"`
	SubscriptionID int64      `json:"subscription_id"`
	Fingerprint    string     `json:"fingerprint"`
	Name           string     `json:"name"`
	Protocol       string     `json:"protocol"`
	RawConfig      string     `json:"-"` // encrypted at rest
	Enabled        bool       `json:"enabled"`
	ParsedRegion   string     `json:"parsed_region"`
	ProbedRegion   string     `json:"probed_region"`
	ManualRegion   string     `json:"manual_region"`
	ExitIP         string     `json:"exit_ip"`
	LatencyMs      int        `json:"latency_ms"`
	Alive          bool       `json:"alive"`
	FailCount      int        `json:"fail_count"`
	CooldownUntil  *time.Time `json:"cooldown_until,omitempty"`
	LastProbeAt    *time.Time `json:"last_probe_at,omitempty"`
	TotalTxBytes   int64      `json:"total_tx_bytes"`
	TotalRxBytes   int64      `json:"total_rx_bytes"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// EffectiveRegion returns the highest-priority region code: Manual > Probed > Parsed > "OTHER".
func (n *Node) EffectiveRegion() string {
	if n.ManualRegion != "" {
		return n.ManualRegion
	}
	if n.ProbedRegion != "" {
		return n.ProbedRegion
	}
	if n.ParsedRegion != "" {
		return n.ParsedRegion
	}
	return "OTHER"
}

type NodePool struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	SubscriptionIDs  []int64   `json:"subscription_ids"`
	Regions          []string  `json:"regions"`
	NodeIDs          []int64   `json:"node_ids"`
	TargetProbeURL   string    `json:"target_probe_url"`
	TargetProbeUA    string    `json:"target_probe_ua"`
	ExcludeCFBlocked bool      `json:"exclude_cf_blocked"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type ProxyAccount struct {
	ID                int64      `json:"id"`
	Username          string     `json:"username"`
	Password          string     `json:"password"` // encrypted at rest
	Enabled           bool       `json:"enabled"`
	ExpireAt          *time.Time `json:"expire_at,omitempty"`
	TrafficLimitBytes int64      `json:"traffic_limit_bytes"` // 0 = unlimited
	TrafficUsedBytes  int64      `json:"traffic_used_bytes"`
	MaxConcurrency    int        `json:"max_concurrency"` // 0 = unlimited
	DefaultPoolID     int64      `json:"default_pool_id"` // 0 = global all enabled nodes
	IPWhitelist       []string   `json:"ip_whitelist"`
	Remark            string     `json:"remark"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type ProxyListener struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	ListenAddr    string    `json:"listen_addr"` // e.g. ":10800"
	TLSEnabled    bool      `json:"tls_enabled"`
	TLSCertPEM    string    `json:"tls_cert_pem,omitempty"` // encrypted at rest
	TLSKeyPEM     string    `json:"tls_key_pem,omitempty"`  // encrypted at rest
	DefaultPoolID int64     `json:"default_pool_id"`
	DefaultRegion string    `json:"default_region"`
	Enabled       bool      `json:"enabled"`
	IsPrimary     bool      `json:"is_primary"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type BlacklistRule struct {
	ID        int64     `json:"id"`
	RuleType  string    `json:"rule_type"` // "domain_suffix", "domain_wildcard", "ip_cidr"
	Pattern   string    `json:"pattern"`
	Remark    string    `json:"remark"`
	Enabled   bool      `json:"enabled"`
	BuiltIn   bool      `json:"built_in"`
	CreatedAt time.Time `json:"created_at"`
}

type SystemSettings struct {
	ProbeURL               string `json:"probe_url"`
	ProbeFallbackURL       string `json:"probe_fallback_url"`
	ProbeIntervalSec       int    `json:"probe_interval_sec"`
	ProbeTimeoutSec        int    `json:"probe_timeout_sec"`
	ProbeConcurrency       int    `json:"probe_concurrency"`
	DialTimeoutSec         int    `json:"dial_timeout_sec"`
	MaxRetryCount          int    `json:"max_retry_count"`
	CircuitBreakThreshold  int    `json:"circuit_break_threshold"`
	CircuitBreakCooldownSec int   `json:"circuit_break_cooldown_sec"`
	DefaultStickyTTLMin     int    `json:"default_sticky_ttl_min"`
	BlockPrivateIPs         bool   `json:"block_private_ips"`
	DefaultExcludeRegex     string `json:"default_exclude_regex"`
	ProxyHost               string `json:"proxy_host"`
	ProxyPort               string `json:"proxy_port"`
	OriginRegion            string `json:"origin_region"`
}

func DefaultSystemSettings() SystemSettings {
	return SystemSettings{
		ProbeURL:                "http://cp.cloudflare.com/cdn-cgi/trace",
		ProbeFallbackURL:        "http://www.gstatic.com/generate_204",
		ProbeIntervalSec:        300,
		ProbeTimeoutSec:         8,
		ProbeConcurrency:        16,
		DialTimeoutSec:          6,
		MaxRetryCount:           3,
		CircuitBreakThreshold:   3,
		CircuitBreakCooldownSec: 120,
		DefaultStickyTTLMin:     10,
		BlockPrivateIPs:         true,
		DefaultExcludeRegex:     `(?i)(剩余流量|套餐到期|距离下次重置|到期时间|官网|群组|频道|流量重置|建议|expire|traffic|reset|notice)`,
	}
}

type AccessLog struct {
	ID          int64     `json:"id"`
	Timestamp   time.Time `json:"timestamp"`
	ClientIP    string    `json:"client_ip"`
	AccountName string    `json:"account_name"`
	Protocol     string    `json:"protocol"` // "http", "https", "socks5"
	Target       string    `json:"target"`
	TargetRegion string    `json:"target_region,omitempty"`
	ReqRegion    string    `json:"req_region"`
	SessionID   string    `json:"session_id"`
	NodeID      int64     `json:"node_id"`
	NodeName    string    `json:"node_name"`
	NodeRegion  string    `json:"node_region"`
	ExitIP      string    `json:"exit_ip"`
	Retries     int       `json:"retries"`
	DurationMs  int64     `json:"duration_ms"`
	TxBytes     int64     `json:"tx_bytes"`
	RxBytes     int64     `json:"rx_bytes"`
	Status      string    `json:"status"` // "ok", "rejected", "auth_failed", "dial_failed", "no_node"
	Error       string    `json:"error,omitempty"`
}
