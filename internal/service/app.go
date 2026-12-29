package service

import (
	"context"
	"fmt"
	"log"
	"net"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"clash2proxy/internal/core"
	"clash2proxy/internal/model"
	"clash2proxy/internal/proxy"
	"clash2proxy/internal/repo"
	"clash2proxy/internal/store"
)

type RuntimeMetrics struct {
	MemAllocBytes  uint64 `json:"mem_alloc_bytes"`
	MemInuseBytes  uint64 `json:"mem_inuse_bytes"`
	MemSysBytes    uint64 `json:"mem_sys_bytes"`
	NumGC          uint32 `json:"num_gc"`
	Goroutines     int    `json:"goroutines"`
	UptimeSec      int64  `json:"uptime_sec"`
	LoadedAdapters int    `json:"loaded_adapters"`
	CoreVersion    string `json:"core_version"`
	GoVersion      string `json:"go_version"`
}

type App struct {
	Repo       repo.Repository
	State      store.StateStore
	Engine     *core.MihomoEngine
	Geo        *core.GeoResolver
	Prober     *core.Prober
	Auth       *proxy.Authenticator
	Guard      *proxy.TargetGuard
	Dispatcher *proxy.Dispatcher
	Listeners  *proxy.ListenerManager

	startTime   time.Time
	coreVersion string
	goVersion   string
	stopCh      chan struct{}
	stopOnce    sync.Once
	probeMu     sync.Mutex
	probing     bool

	memMu      sync.RWMutex
	cachedMem  RuntimeMetrics
	memSampled time.Time
}

func detectEmbeddedCoreVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == "github.com/metacubex/mihomo" {
				if dep.Replace != nil && dep.Replace.Version != "" {
					return dep.Replace.Version
				}
				if dep.Version != "" {
					return dep.Version
				}
			}
		}
	}
	return "unknown"
}

func NewApp(r repo.Repository, st store.StateStore) *App {
	eng := core.NewMihomoEngine()
	geo := core.NewGeoResolver("", func(host, region string) {
		if st != nil {
			st.BackfillTargetRegion(host, region)
		}
	})
	auth := proxy.NewAuthenticator(st)
	guard := proxy.NewTargetGuard()
	disp := proxy.NewDispatcher(eng, st)
	lm := proxy.NewListenerManager(auth, guard, disp, st)
	lm.SetGeoResolver(geo)

	app := &App{
		Repo:        r,
		State:       st,
		Engine:      eng,
		Geo:         geo,
		Auth:        auth,
		Guard:       guard,
		Dispatcher:  disp,
		Listeners:   lm,
		startTime:   time.Now(),
		coreVersion: detectEmbeddedCoreVersion(),
		goVersion:   runtime.Version(),
		stopCh:      make(chan struct{}),
	}
	app.Prober = core.NewProber(eng, r, st, func() {
		_ = app.ReloadRuntime(context.Background())
	})
	return app
}

func (a *App) CoreVersion() string {
	return a.coreVersion
}

func (a *App) GoVersion() string {
	return a.goVersion
}

// Start loads all persisted state into memory, starts proxy listeners, and launches background workers.
func (a *App) Start(ctx context.Context) error {
	if err := a.ReloadAll(ctx); err != nil {
		return err
	}
	a.Geo.DetectOriginAsync()
	a.refreshMemStats()
	go a.realtimeLoop()
	go a.trafficFlushLoop()
	go a.probeLoop()
	go a.subscriptionSyncLoop()
	return nil
}

// Stop flushes pending traffic counters and shuts down all proxy listeners and adapters.
func (a *App) Stop() {
	a.stopOnce.Do(func() {
		close(a.stopCh)
		a.FlushTraffic(context.Background())
		a.Listeners.CloseAll()
		a.Engine.Close()
		if a.Geo != nil {
			a.Geo.Close()
		}
		_ = a.Repo.Close()
	})
}

func (a *App) refreshMemStats() {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	a.memMu.Lock()
	a.cachedMem = RuntimeMetrics{
		MemAllocBytes: ms.Alloc,
		MemInuseBytes: ms.HeapInuse,
		MemSysBytes:   ms.Sys,
		NumGC:         ms.NumGC,
	}
	a.memSampled = time.Now()
	a.memMu.Unlock()
}

// RuntimeSnapshot returns cached core memory & live Go/Mihomo runtime metrics without triggering
// repeated ReadMemStats pauses on every API call.
func (a *App) RuntimeSnapshot() RuntimeMetrics {
	a.memMu.RLock()
	needSample := a.memSampled.IsZero() || time.Since(a.memSampled) > 3*time.Second
	m := a.cachedMem
	a.memMu.RUnlock()

	if needSample {
		a.refreshMemStats()
		a.memMu.RLock()
		m = a.cachedMem
		a.memMu.RUnlock()
	}
	m.Goroutines = runtime.NumGoroutine()
	m.UptimeSec = int64(time.Since(a.startTime).Seconds())
	m.CoreVersion = a.coreVersion
	m.GoVersion = a.goVersion
	if a.Engine != nil {
		m.LoadedAdapters = a.Engine.AdapterCount()
	}
	return m
}

func (a *App) realtimeLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	ticks := 0
	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			if a.State != nil {
				a.State.SampleRealtime()
			}
			ticks++
			if ticks%2 == 0 {
				a.refreshMemStats()
			}
		}
	}
}

// ReloadRuntime refreshes in-memory nodes, pools, settings, auth, guard, and Mihomo adapters.
func (a *App) ReloadRuntime(ctx context.Context) error {
	settings, err := a.Repo.GetSettings(ctx)
	if err != nil {
		return err
	}
	subs, err := a.Repo.ListSubscriptions(ctx)
	if err != nil {
		return err
	}
	disabledSubs := make(map[int64]struct{})
	for _, s := range subs {
		if !s.Enabled {
			disabledSubs[s.ID] = struct{}{}
		}
	}
	nodes, err := a.Repo.ListNodes(ctx)
	if err != nil {
		return err
	}
	for i := range nodes {
		if _, off := disabledSubs[nodes[i].SubscriptionID]; off {
			nodes[i].Enabled = false
		}
	}
	pools, err := a.Repo.ListNodePools(ctx)
	if err != nil {
		return err
	}
	accounts, err := a.Repo.ListProxyAccounts(ctx)
	if err != nil {
		return err
	}
	rules, err := a.Repo.ListBlacklistRules(ctx)
	if err != nil {
		return err
	}

	if err := a.Engine.SyncNodes(nodes); err != nil {
		return err
	}
	a.Dispatcher.Reload(nodes, pools, settings)
	a.Auth.Reload(accounts)
	if a.Geo != nil {
		a.Geo.SetManualOrigin(settings.OriginRegion)
	}
	// Private/internal IP protection is always enforced via built-in rules + guard
	a.Guard.Reload(rules, true)
	return nil
}

// ReloadListeners reconciles active proxy listeners with DB config.
func (a *App) ReloadListeners(ctx context.Context) error {
	listeners, err := a.Repo.ListProxyListeners(ctx)
	if err != nil {
		return err
	}
	return a.Listeners.Reconcile(listeners)
}

func (a *App) ReloadAll(ctx context.Context) error {
	if err := a.ReloadRuntime(ctx); err != nil {
		return err
	}
	return a.ReloadListeners(ctx)
}

// SyncSubscriptionContent parses raw subscription/YAML/URI content, performs incremental Diff in DB,
// updates runtime adapters, and triggers an async connectivity probe for the synced nodes.
func (a *App) SyncSubscriptionContent(ctx context.Context, sub *model.Subscription, raw []byte, meta *core.SubscriptionMeta) (int, error) {
	settings, _ := a.Repo.GetSettings(ctx)
	excludeRe := sub.ExcludeRegex
	if excludeRe == "" {
		excludeRe = settings.DefaultExcludeRegex
	}

	parsed, err := core.ParseNodes(raw, sub.IncludeRegex, excludeRe)
	if err != nil {
		sub.LastError = err.Error()
		_ = a.Repo.UpdateSubscription(ctx, sub)
		return 0, err
	}

	keepFPs := make([]string, 0, len(parsed))
	for _, p := range parsed {
		node := core.ConvertParsedToModel(sub.ID, p)
		if err := a.Repo.UpsertNode(ctx, node); err != nil {
			continue
		}
		keepFPs = append(keepFPs, p.Fingerprint)
	}

	_, _ = a.Repo.DeleteNodesNotInFingerprints(ctx, sub.ID, keepFPs)

	now := time.Now().UTC()
	sub.LastSyncAt = &now
	sub.NodeCount = len(keepFPs)
	sub.LastError = ""
	if meta != nil {
		if meta.TotalBytes > 0 {
			sub.UploadBytes = meta.UploadBytes
			sub.DownloadBytes = meta.DownloadBytes
			sub.TotalBytes = meta.TotalBytes
		}
		if meta.ExpireAt != nil {
			sub.ExpireAt = meta.ExpireAt
		}
	}
	if err := a.Repo.UpdateSubscription(ctx, sub); err != nil {
		return len(keepFPs), err
	}

	_ = a.ReloadRuntime(ctx)

	// Trigger immediate async probe for this subscription's nodes
	go func(subID int64) {
		pCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		nodes, err := a.Repo.ListNodesBySubscription(pCtx, subID)
		if err != nil || len(nodes) == 0 {
			return
		}
		s, _ := a.Repo.GetSettings(pCtx)
		a.Prober.ProbeNodes(pCtx, nodes, s)
	}(sub.ID)

	return len(keepFPs), nil
}

// SyncSubscriptionByID fetches a URL subscription and syncs its nodes.
// Optional overrideMode ("direct" | "pool" | "custom") and overrideProxyURL override the subscription's saved proxy setting.
func (a *App) SyncSubscriptionByID(ctx context.Context, id int64, overrideMode, overrideProxyURL string) (int, error) {
	sub, err := a.Repo.GetSubscription(ctx, id)
	if err != nil {
		return 0, err
	}
	if sub == nil {
		return 0, fmt.Errorf("subscription %d not found", id)
	}
	if sub.SourceType != "url" || sub.URL == "" {
		return sub.NodeCount, fmt.Errorf("subscription %q is not a URL subscription", sub.Name)
	}

	mode := strings.ToLower(strings.TrimSpace(overrideMode))
	if mode == "" {
		mode = strings.ToLower(strings.TrimSpace(sub.ProxyMode))
	}
	proxyURL := strings.TrimSpace(overrideProxyURL)
	if proxyURL == "" {
		proxyURL = strings.TrimSpace(sub.ProxyURL)
	}

	opts := core.FetchOptions{Timeout: 30 * time.Second}
	switch mode {
	case "pool":
		opts.CustomDialContext = func(dCtx context.Context, network, addr string) (net.Conn, error) {
			h, port, err := core.SplitHostPortUint16(addr)
			if err != nil {
				return nil, err
			}
			conn, _, _, err := a.Dispatcher.DialWithRetry(dCtx, proxy.DispatchRequest{
				TargetHost: h,
				TargetPort: port,
			})
			return conn, err
		}
	case "custom":
		opts.ProxyURL = proxyURL
	}

	raw, meta, err := core.FetchSubscriptionWithOptions(ctx, sub.URL, opts)
	if err != nil {
		sub.LastError = err.Error()
		_ = a.Repo.UpdateSubscription(ctx, sub)
		return 0, err
	}
	return a.SyncSubscriptionContent(ctx, sub, raw, &meta)
}

// TriggerProbeAll runs an asynchronous probe across all enabled nodes if not already running.
func (a *App) TriggerProbeAll() bool {
	a.probeMu.Lock()
	if a.probing {
		a.probeMu.Unlock()
		return false
	}
	a.probing = true
	a.probeMu.Unlock()

	go func() {
		defer func() {
			a.probeMu.Lock()
			a.probing = false
			a.probeMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		nodes, err := a.Repo.ListNodes(ctx)
		if err != nil || len(nodes) == 0 {
			return
		}
		settings, _ := a.Repo.GetSettings(ctx)
		a.Prober.ProbeNodes(ctx, nodes, settings)
		a.ProbeAllPoolTargets(ctx)
	}()
	return true
}

// ProbePoolTarget probes all enabled/alive nodes belonging to a specific pool against its TargetProbeURL
// and automatically excludes unreachable or Cloudflare-shielded nodes from that pool.
func (a *App) ProbePoolTarget(ctx context.Context, poolID int64) (total int, excluded int, err error) {
	pool, err := a.Repo.GetNodePool(ctx, poolID)
	if err != nil || pool == nil {
		return 0, 0, fmt.Errorf("pool %d not found", poolID)
	}
	if strings.TrimSpace(pool.TargetProbeURL) == "" {
		a.State.ClearPoolBlockedNodes(pool.ID)
		return 0, 0, nil
	}
	nodes, err := a.Repo.ListNodes(ctx)
	if err != nil {
		return 0, 0, err
	}

	subSet := make(map[int64]struct{}, len(pool.SubscriptionIDs))
	for _, id := range pool.SubscriptionIDs {
		subSet[id] = struct{}{}
	}
	regSet := make(map[string]struct{}, len(pool.Regions))
	for _, r := range pool.Regions {
		regSet[core.NormalizeRegion(r)] = struct{}{}
	}
	nodeSet := make(map[int64]struct{}, len(pool.NodeIDs))
	for _, id := range pool.NodeIDs {
		nodeSet[id] = struct{}{}
	}

	var targets []model.Node
	for _, n := range nodes {
		if !n.Enabled || !n.Alive {
			continue
		}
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
		targets = append(targets, n)
	}

	settings, _ := a.Repo.GetSettings(ctx)
	results := a.Prober.TestNodesURL(ctx, targets, pool.TargetProbeURL, pool.TargetProbeUA, settings.ProbeConcurrency, 12*time.Second)

	blocked := make(map[int64]string)
	for _, r := range results {
		if !r.Reachable {
			blocked[r.NodeID] = r.Error
		} else if pool.ExcludeCFBlocked && r.CFBlocked {
			blocked[r.NodeID] = r.CFReason
		}
	}
	a.State.SetPoolBlockedNodes(pool.ID, blocked)
	return len(results), len(blocked), nil
}

// ProbeAllPoolTargets runs target-site CF probes for all node pools configured with TargetProbeURL.
func (a *App) ProbeAllPoolTargets(ctx context.Context) {
	pools, err := a.Repo.ListNodePools(ctx)
	if err != nil {
		return
	}
	for _, p := range pools {
		if strings.TrimSpace(p.TargetProbeURL) == "" {
			a.State.ClearPoolBlockedNodes(p.ID)
			continue
		}
		_, _, _ = a.ProbePoolTarget(ctx, p.ID)
	}
}

func (a *App) FlushTraffic(ctx context.Context) {
	acctDeltas := a.State.DrainAccountTraffic()
	for id, delta := range acctDeltas {
		if delta > 0 {
			_ = a.Repo.AddAccountTraffic(ctx, id, delta)
		}
	}
	nodeDeltas := a.State.DrainNodeTraffic()
	for id, d := range nodeDeltas {
		if d.TxBytes > 0 || d.RxBytes > 0 {
			_ = a.Repo.AddNodeTraffic(ctx, id, d.TxBytes, d.RxBytes)
		}
	}
	if len(acctDeltas) > 0 {
		if accounts, err := a.Repo.ListProxyAccounts(ctx); err == nil {
			a.Auth.Reload(accounts)
		}
	}
}

func (a *App) trafficFlushLoop() {
	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			a.FlushTraffic(context.Background())
		}
	}
}

func (a *App) probeLoop() {
	// Initial probe shortly after startup
	select {
	case <-a.stopCh:
		return
	case <-time.After(5 * time.Second):
		a.TriggerProbeAll()
	}

	for {
		settings, _ := a.Repo.GetSettings(context.Background())
		interval := time.Duration(settings.ProbeIntervalSec) * time.Second
		if interval < 30*time.Second {
			interval = 5 * time.Minute
		}
		select {
		case <-a.stopCh:
			return
		case <-time.After(interval):
			a.TriggerProbeAll()
		}
	}
}

func (a *App) subscriptionSyncLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			ctx := context.Background()
			subs, err := a.Repo.ListSubscriptions(ctx)
			if err != nil {
				continue
			}
			now := time.Now()
			for i := range subs {
				sub := subs[i]
				if !sub.Enabled || sub.SourceType != "url" || sub.AutoUpdateMinutes <= 0 {
					continue
				}
				due := sub.LastSyncAt == nil || now.Sub(*sub.LastSyncAt) >= time.Duration(sub.AutoUpdateMinutes)*time.Minute
				if due {
					if _, err := a.SyncSubscriptionByID(ctx, sub.ID, "", ""); err != nil {
						log.Printf("[sub] auto-sync failed for %q: %v", sub.Name, err)
					}
				}
			}
		}
	}
}
