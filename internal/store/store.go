package store

import (
	"time"

	"clash2proxy/internal/model"
)

type TrafficDelta struct {
	TxBytes int64
	RxBytes int64
}

type HourlyTrafficPoint struct {
	Hour       string `json:"hour"`
	TxBytes    int64  `json:"tx_bytes"`
	RxBytes    int64  `json:"rx_bytes"`
	TotalBytes int64  `json:"total_bytes"`
	Requests   int64  `json:"requests"`
}

type SpeedPoint struct {
	Timestamp   int64  `json:"ts"`
	Time        string `json:"time"`
	TxBps       int64  `json:"tx_bps"`
	RxBps       int64  `json:"rx_bps"`
	ActiveConns int64  `json:"active_conns"`
	Requests    int64  `json:"requests"`
}

type RealtimeTrafficSnapshot struct {
	TxRateBps      int64        `json:"tx_rate_bps"`
	RxRateBps      int64        `json:"rx_rate_bps"`
	PeakTxRateBps  int64        `json:"peak_tx_rate_bps"`
	PeakRxRateBps  int64        `json:"peak_rx_rate_bps"`
	RequestsPerMin int64        `json:"requests_per_min"`
	History        []SpeedPoint `json:"history"`
}

type ActiveConnInfo struct {
	ID           int64     `json:"id"`
	Protocol     string    `json:"protocol"`
	AccountName  string    `json:"account_name"`
	ClientIP     string    `json:"client_ip"`
	Target       string    `json:"target"`
	TargetHost   string    `json:"target_host"`
	TargetRegion string    `json:"target_region"`
	NodeID       int64     `json:"node_id"`
	NodeName     string    `json:"node_name"`
	ExitRegion   string    `json:"exit_region"`
	ExitIP       string    `json:"exit_ip"`
	StartedAt    time.Time `json:"started_at"`
	DurationMs   int64     `json:"duration_ms"`
	TxBytes      int64     `json:"tx_bytes"`
	RxBytes      int64     `json:"rx_bytes"`
}

type FlowRoute struct {
	OriginRegion  string   `json:"origin_region"`
	ExitRegion    string   `json:"exit_region"`
	TargetRegion  string   `json:"target_region"`
	ActiveConns   int      `json:"active_conns"`
	Requests      int64    `json:"requests"`
	TxBytes       int64    `json:"tx_bytes"`
	RxBytes       int64    `json:"rx_bytes"`
	LastSeenMs    int64    `json:"last_seen_ms"`
	SampleTargets []string `json:"sample_targets"`
	SampleNodes   []string `json:"sample_nodes"`
}

type CountryFlowStat struct {
	Region      string `json:"region"`
	ActiveConns int    `json:"active_conns"`
	Requests    int64  `json:"requests"`
	TxBytes     int64  `json:"tx_bytes"`
	RxBytes     int64  `json:"rx_bytes"`
}

type TrafficMapFlows struct {
	Flows               []FlowRoute       `json:"flows"`
	TopExits            []CountryFlowStat `json:"top_exits"`
	TopTargets          []CountryFlowStat `json:"top_targets"`
	ActiveList          []ActiveConnInfo  `json:"active_list"`
	TotalWindowRequests int64             `json:"total_window_requests"`
}

type StickyBinding struct {
	NodeID   int64
	ExpireAt time.Time
}

// StateStore abstracts high-frequency runtime state so the default in-memory implementation
// can later be swapped to Redis for multi-instance clustering.
type StateStore interface {
	// Sticky session management
	GetStickyNode(key string) (int64, bool)
	SetStickyNode(key string, nodeID int64, ttl time.Duration)
	DeleteStickyNode(key string)
	ActiveStickyCount() int

	// Account concurrency & traffic tracking
	TryAcquireConn(accountID int64, maxConcurrency int) bool
	ReleaseConn(accountID int64)
	ActiveConnections() int64
	AccountActiveConnections(accountID int64) int64

	AddAccountTraffic(accountID int64, bytes int64)
	GetAccountPendingTraffic(accountID int64) int64
	DrainAccountTraffic() map[int64]int64

	AddNodeTraffic(nodeID int64, txBytes, rxBytes int64)
	DrainNodeTraffic() map[int64]TrafficDelta

	// Live real-time byte rate & request sampling (lock-free hot path)
	AddLiveTraffic(txDelta, rxDelta int64)
	IncLiveRequest()
	SampleRealtime()
	GetRealtimeTraffic() RealtimeTrafficSnapshot

	// Live active connections & 3-hop traffic map aggregation
	RegisterActiveConn(info ActiveConnInfo) int64
	UpdateActiveConnBytes(connID, txDelta, rxDelta int64)
	UnregisterActiveConn(connID int64)
	BackfillTargetRegion(host, region string)
	GetTrafficMapSnapshot(originRegion string, window time.Duration) TrafficMapFlows

	// Circuit breaker / cooldown state
	RecordNodeFailure(nodeID int64, threshold int, cooldown time.Duration) (tripped bool, fails int)
	RecordNodeSuccess(nodeID int64)
	IsNodeInCooldown(nodeID int64) bool
	GetNodeCooldownUntil(nodeID int64) (time.Time, bool)
	ResetNodeCooldown(nodeID int64)

	// Recent access log ring buffer
	PushAccessLog(entry model.AccessLog)
	ListAccessLogs(limit int) []model.AccessLog

	// Hourly traffic & request statistics (rolling 24h)
	RecordHourlyTraffic(txBytes, rxBytes int64)
	GetHourlyTraffic(hours int) []HourlyTrafficPoint

	// Per-pool target-URL / CF-shield exclusion tracking
	SetPoolBlockedNodes(poolID int64, blocked map[int64]string)
	IsNodeBlockedInPool(poolID, nodeID int64) bool
	GetPoolBlockedCount(poolID int64) int
	ClearPoolBlockedNodes(poolID int64)
}
