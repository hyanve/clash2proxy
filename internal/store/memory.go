package store

import (
	"sync"
	"sync/atomic"
	"time"

	"clash2proxy/internal/model"
)

type circuitEntry struct {
	fails         int
	cooldownUntil time.Time
}

// MemoryStore is a high-performance in-process implementation of StateStore.
type MemoryStore struct {
	stickyMu sync.RWMutex
	sticky   map[string]StickyBinding

	connMu     sync.Mutex
	activeConn int64
	acctConns  map[int64]int64

	trafficMu   sync.Mutex
	acctTraffic map[int64]int64
	nodeTraffic map[int64]TrafficDelta

	circuitMu sync.RWMutex
	circuits  map[int64]*circuitEntry

	logMu    sync.RWMutex
	logs     []model.AccessLog
	logCap   int
	logNext  int
	logCount int
	logSeq   atomic.Int64

	hourlyMu sync.RWMutex
	hourly   map[int64]*HourlyTrafficPoint // key: unix timestamp truncated to hour

	poolBlockMu sync.RWMutex
	poolBlocked map[int64]map[int64]string // poolID -> nodeID -> reason
}

func NewMemoryStore(logCapacity int) *MemoryStore {
	if logCapacity <= 0 {
		logCapacity = 2000
	}
	return &MemoryStore{
		sticky:      make(map[string]StickyBinding),
		acctConns:   make(map[int64]int64),
		acctTraffic: make(map[int64]int64),
		nodeTraffic: make(map[int64]TrafficDelta),
		circuits:    make(map[int64]*circuitEntry),
		logs:        make([]model.AccessLog, logCapacity),
		logCap:      logCapacity,
		hourly:      make(map[int64]*HourlyTrafficPoint),
		poolBlocked: make(map[int64]map[int64]string),
	}
}

func (m *MemoryStore) GetStickyNode(key string) (int64, bool) {
	m.stickyMu.RLock()
	b, ok := m.sticky[key]
	m.stickyMu.RUnlock()
	if !ok {
		return 0, false
	}
	if time.Now().After(b.ExpireAt) {
		m.stickyMu.Lock()
		if cur, exists := m.sticky[key]; exists && time.Now().After(cur.ExpireAt) {
			delete(m.sticky, key)
		}
		m.stickyMu.Unlock()
		return 0, false
	}
	return b.NodeID, true
}

func (m *MemoryStore) SetStickyNode(key string, nodeID int64, ttl time.Duration) {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	m.stickyMu.Lock()
	m.sticky[key] = StickyBinding{
		NodeID:   nodeID,
		ExpireAt: time.Now().Add(ttl),
	}
	m.stickyMu.Unlock()
}

func (m *MemoryStore) DeleteStickyNode(key string) {
	m.stickyMu.Lock()
	delete(m.sticky, key)
	m.stickyMu.Unlock()
}

func (m *MemoryStore) ActiveStickyCount() int {
	now := time.Now()
	m.stickyMu.Lock()
	defer m.stickyMu.Unlock()
	count := 0
	for k, b := range m.sticky {
		if now.After(b.ExpireAt) {
			delete(m.sticky, k)
		} else {
			count++
		}
	}
	return count
}

func (m *MemoryStore) TryAcquireConn(accountID int64, maxConcurrency int) bool {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	cur := m.acctConns[accountID]
	if maxConcurrency > 0 && cur >= int64(maxConcurrency) {
		return false
	}
	m.acctConns[accountID] = cur + 1
	m.activeConn++
	return true
}

func (m *MemoryStore) ReleaseConn(accountID int64) {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	if cur := m.acctConns[accountID]; cur > 0 {
		m.acctConns[accountID] = cur - 1
	}
	if m.activeConn > 0 {
		m.activeConn--
	}
}

func (m *MemoryStore) ActiveConnections() int64 {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	return m.activeConn
}

func (m *MemoryStore) AccountActiveConnections(accountID int64) int64 {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	return m.acctConns[accountID]
}

func (m *MemoryStore) AddAccountTraffic(accountID int64, bytes int64) {
	if bytes <= 0 {
		return
	}
	m.trafficMu.Lock()
	m.acctTraffic[accountID] += bytes
	m.trafficMu.Unlock()
}

func (m *MemoryStore) GetAccountPendingTraffic(accountID int64) int64 {
	m.trafficMu.Lock()
	defer m.trafficMu.Unlock()
	return m.acctTraffic[accountID]
}

func (m *MemoryStore) DrainAccountTraffic() map[int64]int64 {
	m.trafficMu.Lock()
	defer m.trafficMu.Unlock()
	if len(m.acctTraffic) == 0 {
		return nil
	}
	out := m.acctTraffic
	m.acctTraffic = make(map[int64]int64)
	return out
}

func (m *MemoryStore) AddNodeTraffic(nodeID int64, txBytes, rxBytes int64) {
	if txBytes <= 0 && rxBytes <= 0 {
		return
	}
	m.trafficMu.Lock()
	d := m.nodeTraffic[nodeID]
	d.TxBytes += txBytes
	d.RxBytes += rxBytes
	m.nodeTraffic[nodeID] = d
	m.trafficMu.Unlock()
}

func (m *MemoryStore) DrainNodeTraffic() map[int64]TrafficDelta {
	m.trafficMu.Lock()
	defer m.trafficMu.Unlock()
	if len(m.nodeTraffic) == 0 {
		return nil
	}
	out := m.nodeTraffic
	m.nodeTraffic = make(map[int64]TrafficDelta)
	return out
}

func (m *MemoryStore) RecordNodeFailure(nodeID int64, threshold int, cooldown time.Duration) (bool, int) {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 2 * time.Minute
	}
	m.circuitMu.Lock()
	defer m.circuitMu.Unlock()
	c, ok := m.circuits[nodeID]
	if !ok {
		c = &circuitEntry{}
		m.circuits[nodeID] = c
	}
	c.fails++
	if c.fails >= threshold {
		c.cooldownUntil = time.Now().Add(cooldown)
		return true, c.fails
	}
	return false, c.fails
}

func (m *MemoryStore) RecordNodeSuccess(nodeID int64) {
	m.circuitMu.Lock()
	delete(m.circuits, nodeID)
	m.circuitMu.Unlock()
}

func (m *MemoryStore) IsNodeInCooldown(nodeID int64) bool {
	m.circuitMu.RLock()
	c, ok := m.circuits[nodeID]
	if !ok {
		m.circuitMu.RUnlock()
		return false
	}
	until := c.cooldownUntil
	m.circuitMu.RUnlock()
	return !until.IsZero() && time.Now().Before(until)
}

func (m *MemoryStore) GetNodeCooldownUntil(nodeID int64) (time.Time, bool) {
	m.circuitMu.RLock()
	defer m.circuitMu.RUnlock()
	c, ok := m.circuits[nodeID]
	if !ok || c.cooldownUntil.IsZero() || time.Now().After(c.cooldownUntil) {
		return time.Time{}, false
	}
	return c.cooldownUntil, true
}

func (m *MemoryStore) ResetNodeCooldown(nodeID int64) {
	m.circuitMu.Lock()
	delete(m.circuits, nodeID)
	m.circuitMu.Unlock()
}

func (m *MemoryStore) PushAccessLog(entry model.AccessLog) {
	entry.ID = m.logSeq.Add(1)
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now()
	}
	m.logMu.Lock()
	m.logs[m.logNext] = entry
	m.logNext = (m.logNext + 1) % m.logCap
	if m.logCount < m.logCap {
		m.logCount++
	}
	m.logMu.Unlock()
}

func (m *MemoryStore) ListAccessLogs(limit int) []model.AccessLog {
	m.logMu.RLock()
	defer m.logMu.RUnlock()
	n := m.logCount
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]model.AccessLog, 0, n)
	for i := 0; i < n; i++ {
		idx := (m.logNext - 1 - i + m.logCap) % m.logCap
		out = append(out, m.logs[idx])
	}
	return out
}

func (m *MemoryStore) RecordHourlyTraffic(txBytes, rxBytes int64) {
	now := time.Now()
	bucket := now.Truncate(time.Hour).Unix()
	cutoff := now.Add(-48 * time.Hour).Truncate(time.Hour).Unix()

	m.hourlyMu.Lock()
	pt, ok := m.hourly[bucket]
	if !ok {
		pt = &HourlyTrafficPoint{Hour: time.Unix(bucket, 0).Format("15:00")}
		m.hourly[bucket] = pt
	}
	pt.TxBytes += txBytes
	pt.RxBytes += rxBytes
	pt.TotalBytes += txBytes + rxBytes
	pt.Requests++
	for k := range m.hourly {
		if k < cutoff {
			delete(m.hourly, k)
		}
	}
	m.hourlyMu.Unlock()
}

func (m *MemoryStore) GetHourlyTraffic(hours int) []HourlyTrafficPoint {
	if hours <= 0 {
		hours = 24
	}
	nowHour := time.Now().Truncate(time.Hour)
	out := make([]HourlyTrafficPoint, 0, hours)

	m.hourlyMu.RLock()
	for i := hours - 1; i >= 0; i-- {
		t := nowHour.Add(-time.Duration(i) * time.Hour)
		ts := t.Unix()
		if pt, ok := m.hourly[ts]; ok {
			cp := *pt
			cp.Hour = t.Format("15:00")
			out = append(out, cp)
		} else {
			out = append(out, HourlyTrafficPoint{Hour: t.Format("15:00")})
		}
	}
	m.hourlyMu.RUnlock()
	return out
}

func (m *MemoryStore) SetPoolBlockedNodes(poolID int64, blocked map[int64]string) {
	cp := make(map[int64]string, len(blocked))
	for k, v := range blocked {
		cp[k] = v
	}
	m.poolBlockMu.Lock()
	m.poolBlocked[poolID] = cp
	m.poolBlockMu.Unlock()
}

func (m *MemoryStore) IsNodeBlockedInPool(poolID, nodeID int64) bool {
	m.poolBlockMu.RLock()
	defer m.poolBlockMu.RUnlock()
	bm, ok := m.poolBlocked[poolID]
	if !ok {
		return false
	}
	_, blocked := bm[nodeID]
	return blocked
}

func (m *MemoryStore) GetPoolBlockedCount(poolID int64) int {
	m.poolBlockMu.RLock()
	defer m.poolBlockMu.RUnlock()
	return len(m.poolBlocked[poolID])
}

func (m *MemoryStore) ClearPoolBlockedNodes(poolID int64) {
	m.poolBlockMu.Lock()
	delete(m.poolBlocked, poolID)
	m.poolBlockMu.Unlock()
}
