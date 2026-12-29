package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"clash2proxy/internal/core"
	"clash2proxy/internal/model"
	"clash2proxy/internal/proxy"
)

// --- Setup & Auth ---

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	count, err := s.app.Repo.CountAdminUsers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"initialized": count > 0})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()

	ctx := r.Context()
	count, err := s.app.Repo.CountAdminUsers(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if count > 0 {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "system is already initialized"})
		return
	}

	var req struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ListenAddr      string `json:"listen_addr"`
		BlockPrivateIPs *bool  `json:"block_private_ips"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON payload"})
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 3 || len(req.Password) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "username must be >= 3 chars and password >= 6 chars"})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "hash password failed"})
		return
	}
	admin := &model.AdminUser{
		Username:     req.Username,
		PasswordHash: string(hash),
	}
	if err := s.app.Repo.CreateAdminUser(ctx, admin); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	// Save initial settings
	settings := model.DefaultSystemSettings()
	if req.BlockPrivateIPs != nil {
		settings.BlockPrivateIPs = *req.BlockPrivateIPs
	}
	_ = s.app.Repo.SaveSettings(ctx, settings)

	// Create primary mixed proxy listener
	listenAddr := strings.TrimSpace(req.ListenAddr)
	if listenAddr == "" {
		listenAddr = ":10800"
	}
	listeners, _ := s.app.Repo.ListProxyListeners(ctx)
	if len(listeners) == 0 {
		_ = s.app.Repo.CreateProxyListener(ctx, &model.ProxyListener{
			Name:       "Primary Mixed Proxy",
			ListenAddr: listenAddr,
			Enabled:    true,
			IsPrimary:  true,
		})
	}
	_ = s.app.ReloadAll(ctx)

	token, err := s.signToken(admin.ID, admin.Username)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":    token,
		"username": admin.Username,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if s.isLoginBlocked(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too many failed login attempts, try again later"})
		return
	}

	ctx := r.Context()
	count, _ := s.app.Repo.CountAdminUsers(ctx)
	if count == 0 {
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{"error": "system not initialized"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request"})
		return
	}
	u, err := s.app.Repo.GetAdminUserByUsername(ctx, strings.TrimSpace(req.Username))
	if err != nil || u == nil {
		s.recordLoginFailure(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid username or password"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)); err != nil {
		s.recordLoginFailure(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid username or password"})
		return
	}
	s.clearLoginFailures(ip)
	token, err := s.signToken(u.ID, u.Username)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "username": u.Username})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxAdminKey).(*adminClaims)
	writeJSON(w, http.StatusOK, map[string]any{"id": claims.UserID, "username": claims.Username})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxAdminKey).(*adminClaims)
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.NewPassword) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "new password must be at least 6 chars"})
		return
	}
	u, err := s.app.Repo.GetAdminUserByUsername(r.Context(), claims.Username)
	if err != nil || u == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "user not found"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.OldPassword)); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "current password is incorrect"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := s.app.Repo.UpdateAdminPassword(r.Context(), u.ID, string(hash)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	newToken, _ := s.signToken(u.ID, u.Username)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "token": newToken})
}

// --- Dashboard ---

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	nodes, _ := s.app.Repo.ListNodes(ctx)
	subs, _ := s.app.Repo.ListSubscriptions(ctx)
	accounts, _ := s.app.Repo.ListProxyAccounts(ctx)

	var enabledNodes, healthyNodes int
	uniqueIPs := make(map[string]struct{})
	var totalTraffic int64

	for _, n := range nodes {
		totalTraffic += n.TotalTxBytes + n.TotalRxBytes
		if n.Enabled {
			enabledNodes++
			if n.Alive && !s.app.State.IsNodeInCooldown(n.ID) {
				healthyNodes++
				if n.ExitIP != "" {
					uniqueIPs[n.ExitIP] = struct{}{}
				}
			}
		}
	}
	for _, acc := range accounts {
		totalTraffic += s.app.State.GetAccountPendingTraffic(acc.ID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_nodes":            len(nodes),
		"enabled_nodes":          enabledNodes,
		"healthy_nodes":          healthyNodes,
		"unique_exit_ips":        len(uniqueIPs),
		"active_connections":     s.app.State.ActiveConnections(),
		"active_sticky_sessions": s.app.State.ActiveStickyCount(),
		"total_subscriptions":    len(subs),
		"total_accounts":         len(accounts),
		"total_traffic_bytes":    totalTraffic,
		"region_stats":           s.app.Dispatcher.RegionStats(),
		"hourly_stats":           s.app.State.GetHourlyTraffic(24),
	})
}

func (s *Server) handleDashboardRealtime(w http.ResponseWriter, r *http.Request) {
	windowSec := 600
	if q := r.URL.Query().Get("window_sec"); q != "" {
		if v, err := strconv.Atoi(q); err == nil && v >= 60 && v <= 3600 {
			windowSec = v
		}
	}

	rtTraffic := s.app.State.GetRealtimeTraffic()
	rtMetrics := s.app.RuntimeSnapshot()

	origin := core.OriginInfo{Region: "CN"}
	if s.app.Geo != nil {
		origin = s.app.Geo.GetOrigin()
	}

	flowSnap := s.app.State.GetTrafficMapSnapshot(origin.Region, time.Duration(windowSec)*time.Second)

	writeJSON(w, http.StatusOK, map[string]any{
		"runtime": map[string]any{
			"mem_alloc_bytes":        rtMetrics.MemAllocBytes,
			"mem_inuse_bytes":        rtMetrics.MemInuseBytes,
			"mem_sys_bytes":          rtMetrics.MemSysBytes,
			"num_gc":                 rtMetrics.NumGC,
			"goroutines":             rtMetrics.Goroutines,
			"uptime_sec":             rtMetrics.UptimeSec,
			"loaded_adapters":        rtMetrics.LoadedAdapters,
			"core_version":           rtMetrics.CoreVersion,
			"go_version":             rtMetrics.GoVersion,
			"active_connections":     s.app.State.ActiveConnections(),
			"active_sticky_sessions": s.app.State.ActiveStickyCount(),
			"tx_rate_bps":            rtTraffic.TxRateBps,
			"rx_rate_bps":            rtTraffic.RxRateBps,
			"peak_tx_rate_bps":       rtTraffic.PeakTxRateBps,
			"peak_rx_rate_bps":       rtTraffic.PeakRxRateBps,
			"requests_per_min":       rtTraffic.RequestsPerMin,
		},
		"speed_history": rtTraffic.History,
		"traffic_map": map[string]any{
			"origin":                origin,
			"nodes_by_region":       s.app.Dispatcher.RegionStats(),
			"flows":                 flowSnap.Flows,
			"top_exits":             flowSnap.TopExits,
			"top_targets":           flowSnap.TopTargets,
			"active_list":           flowSnap.ActiveList,
			"total_window_requests": flowSnap.TotalWindowRequests,
		},
	})
}

func (s *Server) handleSetDashboardOrigin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OriginRegion string `json:"origin_region"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	reg := strings.TrimSpace(req.OriginRegion)
	if reg != "" {
		reg = core.NormalizeRegion(reg)
		if reg == "OTHER" {
			reg = ""
		}
	}

	settings, err := s.app.Repo.GetSettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	settings.OriginRegion = reg
	if err := s.app.Repo.SaveSettings(r.Context(), settings); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if s.app.Geo != nil {
		s.app.Geo.SetManualOrigin(reg)
		if reg == "" {
			s.app.Geo.DetectOriginAsync()
		}
		writeJSON(w, http.StatusOK, s.app.Geo.GetOrigin())
		return
	}
	writeJSON(w, http.StatusOK, core.OriginInfo{Region: reg})
}

type coreUpdateResult struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	HasUpdate      bool   `json:"has_update"`
	ReleaseURL     string `json:"release_url"`
	PublishedAt    string `json:"published_at,omitempty"`
	GoVersion      string `json:"go_version"`
}

func (s *Server) handleCheckCoreUpdate(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")

	if !force {
		s.coreUpdateMu.Lock()
		if s.coreUpdateCache != nil && time.Since(s.coreUpdateAt) < 10*time.Minute {
			cached := *s.coreUpdateCache
			s.coreUpdateMu.Unlock()
			writeJSON(w, http.StatusOK, cached)
			return
		}
		s.coreUpdateMu.Unlock()
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	latestTag, releaseURL, publishedAt, err := s.fetchLatestMihomoRelease(ctx)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":           "failed to check latest Mihomo release: " + err.Error(),
			"current_version": s.app.CoreVersion(),
			"go_version":      s.app.GoVersion(),
		})
		return
	}

	cur := s.app.CoreVersion()
	res := coreUpdateResult{
		CurrentVersion: cur,
		LatestVersion:  latestTag,
		HasUpdate:      compareSemver(latestTag, cur) > 0,
		ReleaseURL:     releaseURL,
		PublishedAt:    publishedAt,
		GoVersion:      s.app.GoVersion(),
	}

	s.coreUpdateMu.Lock()
	cp := res
	s.coreUpdateCache = &cp
	s.coreUpdateAt = time.Now()
	s.coreUpdateMu.Unlock()

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) fetchLatestMihomoRelease(ctx context.Context) (tag, url, publishedAt string, err error) {
	const apiURL = "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest"

	doFetch := func(tr *http.Transport) (string, string, string, error) {
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr, Timeout: 6 * time.Second}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if reqErr != nil {
			return "", "", "", reqErr
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "clash2proxy/1.0")
		resp, doErr := client.Do(req)
		if doErr != nil {
			return "", "", "", doErr
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", "", "", http.ErrNotSupported
		}
		var body struct {
			TagName     string `json:"tag_name"`
			HTMLURL     string `json:"html_url"`
			PublishedAt string `json:"published_at"`
		}
		if decErr := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&body); decErr != nil {
			return "", "", "", decErr
		}
		return strings.TrimSpace(body.TagName), strings.TrimSpace(body.HTMLURL), strings.TrimSpace(body.PublishedAt), nil
	}

	// 1. Try direct first
	tag, url, publishedAt, err = doFetch(&http.Transport{DisableKeepAlives: true})
	if err == nil && tag != "" {
		return tag, url, publishedAt, nil
	}

	// 2. Fallback via healthy proxy pool node if direct GitHub API is blocked
	if s.app.Dispatcher != nil {
		poolTr := &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
				h, port, splitErr := core.SplitHostPortUint16(addr)
				if splitErr != nil {
					return nil, splitErr
				}
				conn, _, _, dialErr := s.app.Dispatcher.DialWithRetry(dCtx, proxy.DispatchRequest{
					TargetHost: h,
					TargetPort: port,
				})
				return conn, dialErr
			},
		}
		if t2, u2, p2, e2 := doFetch(poolTr); e2 == nil && t2 != "" {
			return t2, u2, p2, nil
		}
	}
	return "", "", "", err
}

// compareSemver compares two vX.Y.Z version strings; returns >0 if a > b, 0 if equal, <0 if a < b.
func compareSemver(a, b string) int {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			if n, err := strconv.Atoi(parts[i]); err == nil {
				out[i] = n
			}
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

// --- Subscriptions ---

func (s *Server) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := s.app.Repo.ListSubscriptions(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, subs)
}

func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name              string `json:"name"`
		SourceType        string `json:"source_type"` // "url", "file", "manual"
		URL               string `json:"url"`
		ProxyMode         string `json:"proxy_mode"` // "direct", "pool", "custom"
		ProxyURL          string `json:"proxy_url"`
		Content           string `json:"content"` // YAML / Base64 / URI lines (also from QR code)
		AutoUpdateMinutes int    `json:"auto_update_minutes"`
		IncludeRegex      string `json:"include_regex"`
		ExcludeRegex      string `json:"exclude_regex"`
		Enabled           *bool  `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = "Subscription " + time.Now().Format("01-02 15:04")
	}
	if req.SourceType == "" {
		if strings.TrimSpace(req.URL) != "" {
			req.SourceType = "url"
		} else {
			req.SourceType = "file"
		}
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.AutoUpdateMinutes <= 0 && req.SourceType == "url" {
		req.AutoUpdateMinutes = 720
	}

	sub := &model.Subscription{
		Name:              req.Name,
		SourceType:        req.SourceType,
		URL:               core.UnwrapClashURL(req.URL),
		ProxyMode:         req.ProxyMode,
		ProxyURL:          strings.TrimSpace(req.ProxyURL),
		AutoUpdateMinutes: req.AutoUpdateMinutes,
		IncludeRegex:      req.IncludeRegex,
		ExcludeRegex:      req.ExcludeRegex,
		Enabled:           enabled,
	}
	if err := s.app.Repo.CreateSubscription(r.Context(), sub); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	var syncErr error
	var count int
	if sub.SourceType == "url" && sub.URL != "" {
		count, syncErr = s.app.SyncSubscriptionByID(r.Context(), sub.ID, "", "")
	} else if strings.TrimSpace(req.Content) != "" {
		count, syncErr = s.app.SyncSubscriptionContent(r.Context(), sub, []byte(req.Content), nil)
	}

	updated, _ := s.app.Repo.GetSubscription(r.Context(), sub.ID)
	if updated == nil {
		updated = sub
	}
	resp := map[string]any{
		"subscription": updated,
		"synced_nodes": count,
	}
	if syncErr != nil {
		resp["sync_error"] = syncErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	existing, err := s.app.Repo.GetSubscription(r.Context(), id)
	if err != nil || existing == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "subscription not found"})
		return
	}
	var req struct {
		Name              *string `json:"name"`
		URL               *string `json:"url"`
		ProxyMode         *string `json:"proxy_mode"`
		ProxyURL          *string `json:"proxy_url"`
		AutoUpdateMinutes *int    `json:"auto_update_minutes"`
		IncludeRegex      *string `json:"include_regex"`
		ExcludeRegex      *string `json:"exclude_regex"`
		Enabled           *bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.URL != nil {
		existing.URL = core.UnwrapClashURL(*req.URL)
	}
	if req.ProxyMode != nil {
		existing.ProxyMode = strings.TrimSpace(*req.ProxyMode)
	}
	if req.ProxyURL != nil {
		existing.ProxyURL = strings.TrimSpace(*req.ProxyURL)
	}
	if req.AutoUpdateMinutes != nil {
		existing.AutoUpdateMinutes = *req.AutoUpdateMinutes
	}
	if req.IncludeRegex != nil {
		existing.IncludeRegex = *req.IncludeRegex
	}
	if req.ExcludeRegex != nil {
		existing.ExcludeRegex = *req.ExcludeRegex
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if err := s.app.Repo.UpdateSubscription(r.Context(), existing); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	if err := s.app.Repo.DeleteSubscription(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSyncSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	var req struct {
		ProxyMode string `json:"proxy_mode"`
		ProxyURL  string `json:"proxy_url"`
	}
	_ = decodeJSON(r, &req) // optional body
	count, err := s.app.SyncSubscriptionByID(r.Context(), id, req.ProxyMode, req.ProxyURL)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"synced_nodes": count})
}

// --- Nodes ---

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.app.Repo.ListNodes(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type nodeView struct {
		model.Node
		EffectiveRegion string `json:"effective_region"`
		InCooldown      bool   `json:"in_cooldown"`
	}
	out := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		inCD := s.app.State.IsNodeInCooldown(n.ID)
		if until, ok := s.app.State.GetNodeCooldownUntil(n.ID); ok {
			u := until
			n.CooldownUntil = &u
		}
		out = append(out, nodeView{
			Node:            n,
			EffectiveRegion: n.EffectiveRegion(),
			InCooldown:      inCD,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	var req struct {
		Enabled      bool   `json:"enabled"`
		ManualRegion string `json:"manual_region"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	if err := s.app.Repo.UpdateNodeMeta(r.Context(), id, req.Enabled, req.ManualRegion); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	if err := s.app.Repo.DeleteNode(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleProbeNode(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	node, err := s.app.Repo.GetNode(r.Context(), id)
	if err != nil || node == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "node not found"})
		return
	}
	settings, _ := s.app.Repo.GetSettings(r.Context())
	res := s.app.Prober.ProbeNodes(r.Context(), []model.Node{*node}, settings)
	if len(res) > 0 {
		writeJSON(w, http.StatusOK, res[0])
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestNodeURL(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	var req struct {
		URL       string `json:"url"`
		UserAgent string `json:"user_agent"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "url is required"})
		return
	}
	node, err := s.app.Repo.GetNode(r.Context(), id)
	if err != nil || node == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "node not found"})
		return
	}
	res := s.app.Prober.TestNodeURL(r.Context(), node.ID, req.URL, req.UserAgent, 15*time.Second)
	res.NodeName = node.Name
	res.NodeRegion = node.EffectiveRegion()
	res.ExitIP = node.ExitIP
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBatchTestNodeURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL       string  `json:"url"`
		UserAgent string  `json:"user_agent"`
		NodeIDs   []int64 `json:"node_ids"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "url is required"})
		return
	}
	allNodes, err := s.app.Repo.ListNodes(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	var targets []model.Node
	if len(req.NodeIDs) > 0 {
		idSet := make(map[int64]struct{}, len(req.NodeIDs))
		for _, id := range req.NodeIDs {
			idSet[id] = struct{}{}
		}
		for _, n := range allNodes {
			if _, ok := idSet[n.ID]; ok {
				targets = append(targets, n)
			}
		}
	} else {
		for _, n := range allNodes {
			if n.Enabled {
				targets = append(targets, n)
			}
		}
	}

	settings, _ := s.app.Repo.GetSettings(r.Context())
	results := s.app.Prober.TestNodesURL(r.Context(), targets, req.URL, req.UserAgent, settings.ProbeConcurrency, 12*time.Second)

	rank := func(r core.URLTestResult) int {
		if r.Reachable && !r.CFBlocked && r.StatusCode >= 200 && r.StatusCode < 400 {
			return 0
		}
		if r.Reachable && !r.CFBlocked {
			return 1
		}
		if r.CFBlocked {
			return 2
		}
		return 3
	}
	sort.Slice(results, func(i, j int) bool {
		ri, rj := rank(results[i]), rank(results[j])
		if ri != rj {
			return ri < rj
		}
		return results[i].LatencyMs < results[j].LatencyMs
	})

	var passed, cfBlocked, failed int
	for _, r := range results {
		if !r.Reachable {
			failed++
		} else if r.CFBlocked {
			cfBlocked++
		} else {
			passed++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"url":        req.URL,
		"total":      len(results),
		"passed":     passed,
		"cf_blocked": cfBlocked,
		"failed":     failed,
		"results":    results,
	})
}

func (s *Server) handleProbeAllNodes(w http.ResponseWriter, r *http.Request) {
	started := s.app.TriggerProbeAll()
	writeJSON(w, http.StatusOK, map[string]any{"started": started})
}

// --- Node Pools ---

func (s *Server) handleListPools(w http.ResponseWriter, r *http.Request) {
	pools, err := s.app.Repo.ListNodePools(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type poolView struct {
		model.NodePool
		BlockedNodeCount int `json:"blocked_node_count"`
	}
	out := make([]poolView, 0, len(pools))
	for _, p := range pools {
		out = append(out, poolView{
			NodePool:         p,
			BlockedNodeCount: s.app.State.GetPoolBlockedCount(p.ID),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreatePool(w http.ResponseWriter, r *http.Request) {
	var p model.NodePool
	if err := decodeJSON(r, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "pool name is required"})
		return
	}
	if err := s.app.Repo.CreateNodePool(r.Context(), &p); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	if strings.TrimSpace(p.TargetProbeURL) != "" {
		go func(id int64) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			_, _, _ = s.app.ProbePoolTarget(ctx, id)
		}(p.ID)
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleUpdatePool(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	var p model.NodePool
	if err := decodeJSON(r, &p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	p.ID = id
	if err := s.app.Repo.UpdateNodePool(r.Context(), &p); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	if strings.TrimSpace(p.TargetProbeURL) != "" {
		go func(pid int64) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			_, _, _ = s.app.ProbePoolTarget(ctx, pid)
		}(p.ID)
	} else {
		s.app.State.ClearPoolBlockedNodes(p.ID)
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeletePool(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	if err := s.app.Repo.DeleteNodePool(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.app.State.ClearPoolBlockedNodes(id)
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleProbePool(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	total, excluded, err := s.app.ProbePoolTarget(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":    total,
		"excluded": excluded,
		"passed":   total - excluded,
	})
}

// --- Proxy Accounts ---

var validAccountUsernameRe = regexp.MustCompile(`^[a-zA-Z0-9_]{2,64}$`)

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.app.Repo.ListProxyAccounts(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type accountView struct {
		model.ProxyAccount
		ActiveConnections int64 `json:"active_connections"`
	}
	out := make([]accountView, 0, len(accounts))
	for _, a := range accounts {
		a.TrafficUsedBytes += s.app.State.GetAccountPendingTraffic(a.ID)
		out = append(out, accountView{
			ProxyAccount:      a,
			ActiveConnections: s.app.State.AccountActiveConnections(a.ID),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	var acc model.ProxyAccount
	if err := decodeJSON(r, &acc); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	acc.Username = strings.TrimSpace(acc.Username)
	if !validAccountUsernameRe.MatchString(acc.Username) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "username must be 2-64 alphanumeric/underscore characters (no hyphens so dynamic -region/-sid params parse cleanly)"})
		return
	}
	if len(acc.Password) < 4 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "password must be at least 4 characters"})
		return
	}
	if err := s.app.Repo.CreateProxyAccount(r.Context(), &acc); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, acc)
}

func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	var acc model.ProxyAccount
	if err := decodeJSON(r, &acc); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	acc.ID = id
	acc.Username = strings.TrimSpace(acc.Username)
	if !validAccountUsernameRe.MatchString(acc.Username) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "username must be 2-64 alphanumeric/underscore characters"})
		return
	}
	if err := s.app.Repo.UpdateProxyAccount(r.Context(), &acc); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, acc)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	if err := s.app.Repo.DeleteProxyAccount(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Proxy Listeners ---

func (s *Server) handleListListeners(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Repo.ListProxyListeners(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	// Do not expose raw TLS private key PEM in list responses
	for i := range list {
		if list[i].TLSKeyPEM != "" {
			list[i].TLSKeyPEM = "***configured***"
		}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateListener(w http.ResponseWriter, r *http.Request) {
	var l model.ProxyListener
	if err := decodeJSON(r, &l); err != nil || strings.TrimSpace(l.ListenAddr) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "listen_addr is required"})
		return
	}
	if strings.TrimSpace(l.Name) == "" {
		l.Name = "Listener " + l.ListenAddr
	}
	if err := s.app.Repo.CreateProxyListener(r.Context(), &l); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := s.app.ReloadListeners(r.Context()); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"listener": l, "warning": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) handleUpdateListener(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	existing, err := s.app.Repo.GetProxyListener(r.Context(), id)
	if err != nil || existing == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "listener not found"})
		return
	}
	var l model.ProxyListener
	if err := decodeJSON(r, &l); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	l.ID = id
	if l.TLSKeyPEM == "***configured***" || (l.TLSEnabled && l.TLSKeyPEM == "") {
		l.TLSKeyPEM = existing.TLSKeyPEM
	}
	if l.TLSEnabled && l.TLSCertPEM == "" {
		l.TLSCertPEM = existing.TLSCertPEM
	}
	if err := s.app.Repo.UpdateProxyListener(r.Context(), &l); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadListeners(r.Context())
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) handleDeleteListener(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	if err := s.app.Repo.DeleteProxyListener(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadListeners(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Blacklist ---

func (s *Server) handleListBlacklist(w http.ResponseWriter, r *http.Request) {
	rules, err := s.app.Repo.ListBlacklistRules(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleCreateBlacklist(w http.ResponseWriter, r *http.Request) {
	var rule model.BlacklistRule
	if err := decodeJSON(r, &rule); err != nil || strings.TrimSpace(rule.Pattern) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "pattern is required"})
		return
	}
	if rule.RuleType == "" {
		rule.RuleType = "domain_suffix"
	}
	if err := s.app.Repo.CreateBlacklistRule(r.Context(), &rule); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleBatchCreateBlacklist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RuleType string `json:"rule_type"`
		Lines    string `json:"lines"`
		Remark   string `json:"remark"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	if req.RuleType == "" {
		req.RuleType = "domain_suffix"
	}
	created := 0
	for _, line := range strings.Split(req.Lines, "\n") {
		pat := strings.TrimSpace(line)
		if pat == "" || strings.HasPrefix(pat, "#") {
			continue
		}
		rule := &model.BlacklistRule{
			RuleType: req.RuleType,
			Pattern:  pat,
			Remark:   req.Remark,
			Enabled:  true,
		}
		if err := s.app.Repo.CreateBlacklistRule(r.Context(), rule); err == nil {
			created++
		}
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"created": created})
}

func (s *Server) handleUpdateBlacklist(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	var rule model.BlacklistRule
	if err := decodeJSON(r, &rule); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	rule.ID = id
	if err := s.app.Repo.UpdateBlacklistRule(r.Context(), &rule); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleDeleteBlacklist(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid id"})
		return
	}
	if err := s.app.Repo.DeleteBlacklistRule(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Live Logs & Settings ---

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if q := r.URL.Query().Get("limit"); q != "" {
		if v, err := strconv.Atoi(q); err == nil && v > 0 && v <= 2000 {
			limit = v
		}
	}
	writeJSON(w, http.StatusOK, s.app.State.ListAccessLogs(limit))
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.app.Repo.GetSettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var settings model.SystemSettings
	if err := decodeJSON(r, &settings); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	if err := s.app.Repo.SaveSettings(r.Context(), settings); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.app.ReloadRuntime(context.Background())
	writeJSON(w, http.StatusOK, settings)
}
