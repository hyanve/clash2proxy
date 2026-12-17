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

type StickyBinding struct {
	NodeID    int64
	ExpireAt  time.Time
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
