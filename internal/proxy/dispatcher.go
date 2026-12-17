package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"clash2proxy/internal/core"
	"clash2proxy/internal/model"
	"clash2proxy/internal/store"
)

var (
	ErrNoAvailableNode       = errors.New("no healthy proxy node available for criteria")
	ErrStrictStickyUnavailable = errors.New("sticky session node unavailable (strict mode)")
)

type DispatchRequest struct {
	AccountID     int64
	PoolID        int64
	Region        string
	SessionID     string
	StickyMinutes int
	Strict        bool
	TargetHost    string
	TargetPort    uint16
}

type Dispatcher struct {
	dialer core.Dialer
	state  store.StateStore

	mu       sync.RWMutex
	nodes    map[int64]model.Node
	nodeList []model.Node
	pools    map[int64]model.NodePool
	settings model.SystemSettings

	rrSeq atomic.Uint64
}

func NewDispatcher(dialer core.Dialer, state store.StateStore) *Dispatcher {
	return &Dispatcher{
		dialer:   dialer,
		state:    state,
		nodes:    make(map[int64]model.Node),
		pools:    make(map[int64]model.NodePool),
		settings: model.DefaultSystemSettings(),
	}
}

func (d *Dispatcher) Reload(nodes []model.Node, pools []model.NodePool, settings model.SystemSettings) {
	nodeMap := make(map[int64]model.Node, len(nodes))
	list := make([]model.Node, len(nodes))
	copy(list, nodes)
	for _, n := range nodes {
		nodeMap[n.ID] = n
	}

	poolMap := make(map[int64]model.NodePool, len(pools))
	for _, p := range pools {
		poolMap[p.ID] = p
	}

	d.mu.Lock()
	d.nodes = nodeMap
	d.nodeList = list
	d.pools = poolMap
	d.settings = settings
	d.mu.Unlock()
}

// filterCandidates returns healthy, enabled, non-cooldown nodes matching poolID and region.
func (d *Dispatcher) filterCandidates(poolID int64, region string, excluded map[int64]struct{}) []model.Node {
	d.mu.RLock()
	nodes := d.nodeList
	pool, hasPool := d.pools[poolID]
	d.mu.RUnlock()

	var subSet map[int64]struct{}
	var regSet map[string]struct{}
	var nodeSet map[int64]struct{}
	if poolID > 0 && hasPool {
		if len(pool.SubscriptionIDs) > 0 {
			subSet = make(map[int64]struct{}, len(pool.SubscriptionIDs))
			for _, id := range pool.SubscriptionIDs {
				subSet[id] = struct{}{}
			}
		}
		if len(pool.Regions) > 0 {
			regSet = make(map[string]struct{}, len(pool.Regions))
			for _, r := range pool.Regions {
				regSet[core.NormalizeRegion(r)] = struct{}{}
			}
		}
		if len(pool.NodeIDs) > 0 {
			nodeSet = make(map[int64]struct{}, len(pool.NodeIDs))
			for _, id := range pool.NodeIDs {
				nodeSet[id] = struct{}{}
			}
		}
	}

	region = core.NormalizeRegion(region)
	out := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		if !n.Enabled || !n.Alive {
			continue
		}
		if _, skip := excluded[n.ID]; skip {
			continue
		}
		if d.state != nil && d.state.IsNodeInCooldown(n.ID) {
			continue
		}

		// Pool membership check
		if poolID > 0 && hasPool {
			if len(nodeSet) > 0 {
				if _, ok := nodeSet[n.ID]; !ok {
					continue
				}
			}
			if len(subSet) > 0 {
				if _, ok := subSet[n.SubscriptionID]; !ok {
					continue
				}
			}
			if len(regSet) > 0 {
				if _, ok := regSet[n.EffectiveRegion()]; !ok {
					continue
				}
			}
			if pool.TargetProbeURL != "" && d.state != nil && d.state.IsNodeBlockedInPool(poolID, n.ID) {
				continue
			}
		}

		// Strict region match (never cross-region fallback!)
		if region != "" && n.EffectiveRegion() != region {
			continue
		}
		out = append(out, n)
	}
	return out
}

// pickRotating selects a node while deduplicating by real ExitIP so consecutive requests
// spread across distinct egress IPs instead of hitting multiple relay lines sharing one landing IP.
func (d *Dispatcher) pickRotating(candidates []model.Node) model.Node {
	if len(candidates) == 1 {
		return candidates[0]
	}

	groups := make(map[string][]model.Node, len(candidates))
	keys := make([]string, 0, len(candidates))
	for _, n := range candidates {
		k := n.ExitIP
		if k == "" {
			k = fmt.Sprintf("node:%d", n.ID)
		}
		if _, exists := groups[k]; !exists {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], n)
	}
	sort.Strings(keys)

	seq := d.rrSeq.Add(1) - 1
	chosenKey := keys[seq%uint64(len(keys))]
	bucket := groups[chosenKey]
	return bucket[(seq/uint64(len(keys)))%uint64(len(bucket))]
}

// DialWithRetry selects a node according to pool/region/sticky/rotating rules and transparently
// retries on dial failures while applying passive circuit-breaking.
func (d *Dispatcher) DialWithRetry(ctx context.Context, req DispatchRequest) (net.Conn, *model.Node, int, error) {
	d.mu.RLock()
	settings := d.settings
	d.mu.RUnlock()

	maxRetries := settings.MaxRetryCount
	if maxRetries <= 0 {
		maxRetries = 1
	}
	dialTimeout := time.Duration(settings.DialTimeoutSec) * time.Second
	if dialTimeout <= 0 {
		dialTimeout = 6 * time.Second
	}
	stickyTTL := time.Duration(req.StickyMinutes) * time.Minute
	if stickyTTL <= 0 {
		defMin := settings.DefaultStickyTTLMin
		if defMin <= 0 {
			defMin = 10
		}
		stickyTTL = time.Duration(defMin) * time.Minute
	}
	cbThreshold := settings.CircuitBreakThreshold
	if cbThreshold <= 0 {
		cbThreshold = 3
	}
	cbCooldown := time.Duration(settings.CircuitBreakCooldownSec) * time.Second
	if cbCooldown <= 0 {
		cbCooldown = 120 * time.Second
	}

	excluded := make(map[int64]struct{}, maxRetries)
	stickyKey := ""
	if req.SessionID != "" {
		stickyKey = fmt.Sprintf("%d:%d:%s:%s", req.AccountID, req.PoolID, core.NormalizeRegion(req.Region), req.SessionID)
	}

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		candidates := d.filterCandidates(req.PoolID, req.Region, excluded)
		if len(candidates) == 0 {
			if lastErr != nil {
				return nil, nil, attempt, lastErr
			}
			return nil, nil, attempt, ErrNoAvailableNode
		}

		var chosen model.Node
		if stickyKey != "" && d.state != nil {
			boundID, exists := d.state.GetStickyNode(stickyKey)
			matched := false
			if exists {
				for _, c := range candidates {
					if c.ID == boundID {
						chosen = c
						matched = true
						break
					}
				}
				if !matched && req.Strict {
					return nil, nil, attempt, ErrStrictStickyUnavailable
				}
			}
			if !matched {
				chosen = d.pickRotating(candidates)
				d.state.SetStickyNode(stickyKey, chosen.ID, stickyTTL)
			}
		} else {
			chosen = d.pickRotating(candidates)
		}

		dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
		conn, err := d.dialer.DialNode(dialCtx, chosen.ID, req.TargetHost, req.TargetPort)
		cancel()

		if err == nil {
			if d.state != nil {
				d.state.RecordNodeSuccess(chosen.ID)
			}
			cp := chosen
			return conn, &cp, attempt, nil
		}

		lastErr = err
		excluded[chosen.ID] = struct{}{}
		if d.state != nil {
			d.state.RecordNodeFailure(chosen.ID, cbThreshold, cbCooldown)
			if stickyKey != "" && req.Strict {
				return nil, &chosen, attempt, fmt.Errorf("%w: %v", ErrStrictStickyUnavailable, err)
			}
		}
	}

	return nil, nil, maxRetries, lastErr
}

// RegionSummary returns counts of healthy nodes and distinct exit IPs per region.
type RegionStat struct {
	Region        string `json:"region"`
	TotalNodes    int    `json:"total_nodes"`
	HealthyNodes  int    `json:"healthy_nodes"`
	UniqueExitIPs int    `json:"unique_exit_ips"`
}

func (d *Dispatcher) RegionStats() []RegionStat {
	d.mu.RLock()
	nodes := d.nodeList
	d.mu.RUnlock()

	type acc struct {
		total   int
		healthy int
		ips     map[string]struct{}
	}
	m := make(map[string]*acc)
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		reg := n.EffectiveRegion()
		a, ok := m[reg]
		if !ok {
			a = &acc{ips: make(map[string]struct{})}
			m[reg] = a
		}
		a.total++
		if n.Alive && (d.state == nil || !d.state.IsNodeInCooldown(n.ID)) {
			a.healthy++
			if n.ExitIP != "" {
				a.ips[n.ExitIP] = struct{}{}
			}
		}
	}

	out := make([]RegionStat, 0, len(m))
	for reg, a := range m {
		out = append(out, RegionStat{
			Region:        reg,
			TotalNodes:    a.total,
			HealthyNodes:  a.healthy,
			UniqueExitIPs: len(a.ips),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].HealthyNodes != out[j].HealthyNodes {
			return out[i].HealthyNodes > out[j].HealthyNodes
		}
		return out[i].Region < out[j].Region
	})
	return out
}
