package store

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clash2proxy/internal/model"
)

const (
	realtimeHistoryCap = 60
	recentFlowsCap     = 500
	activeListLimit    = 30
)

type circuitEntry struct {
	fails         int
	cooldownUntil time.Time
}

type liveActiveConn struct {
	info    ActiveConnInfo
	txBytes atomic.Int64
	rxBytes atomic.Int64
}

type recentFlowRecord struct {
	timestamp    time.Time
	targetHost   string
	targetRegion string
	exitRegion   string
	nodeName     string
	txBytes      int64
	rxBytes      int64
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

	// Lock-free real-time counters
	liveTxTotal  atomic.Int64
	liveRxTotal  atomic.Int64
	liveReqTotal atomic.Int64

	rtMu        sync.RWMutex
	prevLiveTx  int64
	prevLiveRx  int64
	prevLiveReq int64
	rtHistory   []SpeedPoint
	rtNext      int
	rtCount     int

	// Active connections & recent 3-hop flow ring buffer
	flowMu       sync.RWMutex
	activeSeq    atomic.Int64
	activeMap    map[int64]*liveActiveConn
	recentFlows  []recentFlowRecord
	recentNext   int
	recentCount  int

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
		rtHistory:   make([]SpeedPoint, realtimeHistoryCap),
		activeMap:   make(map[int64]*liveActiveConn, 64),
		recentFlows: make([]recentFlowRecord, recentFlowsCap),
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

// --- Real-time byte rate & request sampling ---

func (m *MemoryStore) AddLiveTraffic(txDelta, rxDelta int64) {
	if txDelta > 0 {
		m.liveTxTotal.Add(txDelta)
	}
	if rxDelta > 0 {
		m.liveRxTotal.Add(rxDelta)
	}
}

func (m *MemoryStore) IncLiveRequest() {
	m.liveReqTotal.Add(1)
}

func (m *MemoryStore) SampleRealtime() {
	now := time.Now()
	curTx := m.liveTxTotal.Load()
	curRx := m.liveRxTotal.Load()
	curReq := m.liveReqTotal.Load()
	active := m.ActiveConnections()

	m.rtMu.Lock()
	txDelta := curTx - m.prevLiveTx
	rxDelta := curRx - m.prevLiveRx
	reqDelta := curReq - m.prevLiveReq
	if txDelta < 0 {
		txDelta = 0
	}
	if rxDelta < 0 {
		rxDelta = 0
	}
	if reqDelta < 0 {
		reqDelta = 0
	}
	m.prevLiveTx = curTx
	m.prevLiveRx = curRx
	m.prevLiveReq = curReq

	m.rtHistory[m.rtNext] = SpeedPoint{
		Timestamp:   now.Unix(),
		Time:        now.Format("15:04:05"),
		TxBps:       txDelta,
		RxBps:       rxDelta,
		ActiveConns: active,
		Requests:    reqDelta,
	}
	m.rtNext = (m.rtNext + 1) % realtimeHistoryCap
	if m.rtCount < realtimeHistoryCap {
		m.rtCount++
	}
	m.rtMu.Unlock()
}

func (m *MemoryStore) GetRealtimeTraffic() RealtimeTrafficSnapshot {
	m.rtMu.RLock()
	defer m.rtMu.RUnlock()

	snap := RealtimeTrafficSnapshot{
		History: make([]SpeedPoint, 0, realtimeHistoryCap),
	}

	// Pad leading zeros so chart always has a stable 60s horizontal axis
	now := time.Now()
	if m.rtCount < realtimeHistoryCap {
		missing := realtimeHistoryCap - m.rtCount
		for i := missing; i > 0; i-- {
			t := now.Add(-time.Duration(i+m.rtCount) * time.Second)
			snap.History = append(snap.History, SpeedPoint{
				Timestamp: t.Unix(),
				Time:      t.Format("15:04:05"),
			})
		}
	}

	start := (m.rtNext - m.rtCount + realtimeHistoryCap) % realtimeHistoryCap
	for i := 0; i < m.rtCount; i++ {
		pt := m.rtHistory[(start+i)%realtimeHistoryCap]
		snap.History = append(snap.History, pt)
		if pt.TxBps > snap.PeakTxRateBps {
			snap.PeakTxRateBps = pt.TxBps
		}
		if pt.RxBps > snap.PeakRxRateBps {
			snap.PeakRxRateBps = pt.RxBps
		}
		snap.RequestsPerMin += pt.Requests
		if i == m.rtCount-1 {
			snap.TxRateBps = pt.TxBps
			snap.RxRateBps = pt.RxBps
		}
	}
	return snap
}

// --- Live active connections & 3-hop traffic flow tracking ---

func (m *MemoryStore) RegisterActiveConn(info ActiveConnInfo) int64 {
	id := m.activeSeq.Add(1)
	info.ID = id
	if info.StartedAt.IsZero() {
		info.StartedAt = time.Now()
	}
	info.TargetHost = strings.ToLower(strings.TrimSpace(info.TargetHost))
	if info.TargetRegion == "" {
		info.TargetRegion = "OTHER"
	}
	if info.ExitRegion == "" {
		info.ExitRegion = "OTHER"
	}

	lc := &liveActiveConn{info: info}
	m.flowMu.Lock()
	m.activeMap[id] = lc
	m.flowMu.Unlock()
	return id
}

func (m *MemoryStore) UpdateActiveConnBytes(connID, txDelta, rxDelta int64) {
	if connID <= 0 || (txDelta <= 0 && rxDelta <= 0) {
		return
	}
	m.flowMu.RLock()
	lc, ok := m.activeMap[connID]
	m.flowMu.RUnlock()
	if !ok {
		return
	}
	if txDelta > 0 {
		lc.txBytes.Add(txDelta)
	}
	if rxDelta > 0 {
		lc.rxBytes.Add(rxDelta)
	}
}

func (m *MemoryStore) UnregisterActiveConn(connID int64) {
	if connID <= 0 {
		return
	}
	m.flowMu.Lock()
	lc, ok := m.activeMap[connID]
	if ok {
		delete(m.activeMap, connID)
		m.recentFlows[m.recentNext] = recentFlowRecord{
			timestamp:    time.Now(),
			targetHost:   lc.info.TargetHost,
			targetRegion: lc.info.TargetRegion,
			exitRegion:   lc.info.ExitRegion,
			nodeName:     lc.info.NodeName,
			txBytes:      lc.txBytes.Load(),
			rxBytes:      lc.rxBytes.Load(),
		}
		m.recentNext = (m.recentNext + 1) % recentFlowsCap
		if m.recentCount < recentFlowsCap {
			m.recentCount++
		}
	}
	m.flowMu.Unlock()
}

func (m *MemoryStore) BackfillTargetRegion(host, region string) {
	host = strings.ToLower(strings.TrimSpace(host))
	region = strings.ToUpper(strings.TrimSpace(region))
	if host == "" || region == "" || region == "OTHER" {
		return
	}
	m.flowMu.Lock()
	for _, lc := range m.activeMap {
		if lc.info.TargetHost == host {
			lc.info.TargetRegion = region
		}
	}
	for i := 0; i < m.recentCount; i++ {
		if m.recentFlows[i].targetHost == host {
			m.recentFlows[i].targetRegion = region
		}
	}
	m.flowMu.Unlock()
}

func (m *MemoryStore) GetTrafficMapSnapshot(originRegion string, window time.Duration) TrafficMapFlows {
	if originRegion == "" {
		originRegion = "CN"
	}
	if window <= 0 {
		window = 10 * time.Minute
	}
	now := time.Now()
	cutoff := now.Add(-window)

	type flowAgg struct {
		route   FlowRoute
		targets map[string]struct{}
		nodes   map[string]struct{}
	}
	routeMap := make(map[string]*flowAgg)
	exitMap := make(map[string]*CountryFlowStat)
	targetMap := make(map[string]*CountryFlowStat)

	addSample := func(exitReg, targetReg, targetHost, nodeName string, tx, rx int64, seenAt time.Time, isActive bool) {
		if exitReg == "" {
			exitReg = "OTHER"
		}
		if targetReg == "" {
			targetReg = "OTHER"
		}
		key := exitReg + "->" + targetReg
		fa, ok := routeMap[key]
		if !ok {
			fa = &flowAgg{
				route: FlowRoute{
					OriginRegion: originRegion,
					ExitRegion:   exitReg,
					TargetRegion: targetReg,
				},
				targets: make(map[string]struct{}),
				nodes:   make(map[string]struct{}),
			}
			routeMap[key] = fa
		}
		if isActive {
			fa.route.ActiveConns++
		}
		fa.route.Requests++
		fa.route.TxBytes += tx
		fa.route.RxBytes += rx
		ms := seenAt.UnixMilli()
		if ms > fa.route.LastSeenMs {
			fa.route.LastSeenMs = ms
		}
		if targetHost != "" && len(fa.targets) < 4 {
			fa.targets[targetHost] = struct{}{}
		}
		if nodeName != "" && len(fa.nodes) < 3 {
			fa.nodes[nodeName] = struct{}{}
		}

		es, ok := exitMap[exitReg]
		if !ok {
			es = &CountryFlowStat{Region: exitReg}
			exitMap[exitReg] = es
		}
		if isActive {
			es.ActiveConns++
		}
		es.Requests++
		es.TxBytes += tx
		es.RxBytes += rx

		ts, ok := targetMap[targetReg]
		if !ok {
			ts = &CountryFlowStat{Region: targetReg}
			targetMap[targetReg] = ts
		}
		if isActive {
			ts.ActiveConns++
		}
		ts.Requests++
		ts.TxBytes += tx
		ts.RxBytes += rx
	}

	var activeList []ActiveConnInfo
	var totalReqs int64

	m.flowMu.RLock()
	activeList = make([]ActiveConnInfo, 0, len(m.activeMap))
	for _, lc := range m.activeMap {
		tx := lc.txBytes.Load()
		rx := lc.rxBytes.Load()
		cp := lc.info
		cp.TxBytes = tx
		cp.RxBytes = rx
		cp.DurationMs = now.Sub(cp.StartedAt).Milliseconds()
		activeList = append(activeList, cp)
		addSample(cp.ExitRegion, cp.TargetRegion, cp.TargetHost, cp.NodeName, tx, rx, now, true)
		totalReqs++
	}
	for i := 0; i < m.recentCount; i++ {
		idx := (m.recentNext - 1 - i + recentFlowsCap) % recentFlowsCap
		rec := m.recentFlows[idx]
		if rec.timestamp.Before(cutoff) {
			break
		}
		addSample(rec.exitRegion, rec.targetRegion, rec.targetHost, rec.nodeName, rec.txBytes, rec.rxBytes, rec.timestamp, false)
		totalReqs++
	}
	m.flowMu.RUnlock()

	sort.Slice(activeList, func(i, j int) bool {
		return activeList[i].StartedAt.After(activeList[j].StartedAt)
	})
	if len(activeList) > activeListLimit {
		activeList = activeList[:activeListLimit]
	}

	flows := make([]FlowRoute, 0, len(routeMap))
	for _, fa := range routeMap {
		for t := range fa.targets {
			fa.route.SampleTargets = append(fa.route.SampleTargets, t)
		}
		sort.Strings(fa.route.SampleTargets)
		for n := range fa.nodes {
			fa.route.SampleNodes = append(fa.route.SampleNodes, n)
		}
		sort.Strings(fa.route.SampleNodes)
		flows = append(flows, fa.route)
	}
	sort.Slice(flows, func(i, j int) bool {
		if flows[i].ActiveConns != flows[j].ActiveConns {
			return flows[i].ActiveConns > flows[j].ActiveConns
		}
		if flows[i].Requests != flows[j].Requests {
			return flows[i].Requests > flows[j].Requests
		}
		return (flows[i].TxBytes + flows[i].RxBytes) > (flows[j].TxBytes + flows[j].RxBytes)
	})

	topExits := make([]CountryFlowStat, 0, len(exitMap))
	for _, s := range exitMap {
		topExits = append(topExits, *s)
	}
	sortCountryFlowStats(topExits)

	topTargets := make([]CountryFlowStat, 0, len(targetMap))
	for _, s := range targetMap {
		topTargets = append(topTargets, *s)
	}
	sortCountryFlowStats(topTargets)

	return TrafficMapFlows{
		Flows:               flows,
		TopExits:            topExits,
		TopTargets:          topTargets,
		ActiveList:          activeList,
		TotalWindowRequests: totalReqs,
	}
}

func sortCountryFlowStats(list []CountryFlowStat) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].ActiveConns != list[j].ActiveConns {
			return list[i].ActiveConns > list[j].ActiveConns
		}
		if list[i].Requests != list[j].Requests {
			return list[i].Requests > list[j].Requests
		}
		return (list[i].TxBytes + list[i].RxBytes) > (list[j].TxBytes + list[j].RxBytes)
	})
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
