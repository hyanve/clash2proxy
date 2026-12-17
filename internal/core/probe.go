package core

import (
	"context"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"clash2proxy/internal/model"
	"clash2proxy/internal/repo"
	"clash2proxy/internal/store"
)

type URLTestResult struct {
	NodeID       int64  `json:"node_id"`
	NodeName     string `json:"node_name,omitempty"`
	NodeRegion   string `json:"node_region,omitempty"`
	ExitIP       string `json:"exit_ip,omitempty"`
	URL          string `json:"url"`
	Reachable    bool   `json:"reachable"`
	StatusCode   int    `json:"status_code"`
	LatencyMs    int    `json:"latency_ms"`
	CFBlocked    bool   `json:"cf_blocked"`
	CFReason     string `json:"cf_reason,omitempty"`
	ServerHeader string `json:"server_header,omitempty"`
	Title        string `json:"title,omitempty"`
	Error        string `json:"error,omitempty"`
}

var htmlTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

type ProbeResult struct {
	NodeID       int64
	Alive        bool
	LatencyMs    int
	ExitIP       string
	ProbedRegion string
}

type Prober struct {
	dialer   Dialer
	repo     repo.Repository
	state    store.StateStore
	onUpdate func()
}

func NewProber(dialer Dialer, r repo.Repository, s store.StateStore, onUpdate func()) *Prober {
	return &Prober{
		dialer:   dialer,
		repo:     r,
		state:    s,
		onUpdate: onUpdate,
	}
}

// ParseCFTrace parses Cloudflare /cdn-cgi/trace key=value lines for ip and loc.
func ParseCFTrace(body string) (exitIP string, loc string) {
	for _, line := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "ip":
			exitIP = strings.TrimSpace(v)
		case "loc":
			loc = NormalizeRegion(v)
		}
	}
	return exitIP, loc
}

// ProbeNode runs a connectivity & exit-IP/region probe for a single node.
func (p *Prober) ProbeNode(ctx context.Context, node model.Node, settings model.SystemSettings) ProbeResult {
	timeout := time.Duration(settings.ProbeTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	probeURL := settings.ProbeURL
	if probeURL == "" {
		probeURL = "http://cp.cloudflare.com/cdn-cgi/trace"
	}

	res := ProbeResult{NodeID: node.ID}

	// Try primary trace endpoint first
	body, latencyMs, ok := p.httpGetViaNode(ctx, node.ID, probeURL, timeout)
	if ok {
		res.Alive = true
		res.LatencyMs = latencyMs
		if ip, loc := ParseCFTrace(body); ip != "" || loc != "" {
			res.ExitIP = ip
			res.ProbedRegion = loc
		}
		return res
	}

	// Fallback to generate_204 if configured
	if settings.ProbeFallbackURL != "" && settings.ProbeFallbackURL != probeURL {
		_, latencyMs, ok := p.httpGetViaNode(ctx, node.ID, settings.ProbeFallbackURL, timeout)
		if ok {
			res.Alive = true
			res.LatencyMs = latencyMs
			res.ExitIP = node.ExitIP
			res.ProbedRegion = node.ProbedRegion
			return res
		}
	}

	return res
}

func (p *Prober) httpGetViaNode(ctx context.Context, nodeID int64, targetURL string, timeout time.Duration) (string, int, bool) {
	pCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			h, port, err := SplitHostPortUint16(addr)
			if err != nil {
				return nil, err
			}
			return p.dialer.DialNode(dCtx, nodeID, h, port)
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}

	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", 0, false
	}
	req.Header.Set("User-Agent", "clash2proxy-probe/1.0")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, false
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", 0, false
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	lat := int(time.Since(start).Milliseconds())
	if lat <= 0 {
		lat = 1
	}
	return string(b), lat, true
}

// ProbeNodes probes a slice of nodes concurrently, persists results, and refreshes runtime indices.
func (p *Prober) ProbeNodes(ctx context.Context, nodes []model.Node, settings model.SystemSettings) []ProbeResult {
	concurrency := settings.ProbeConcurrency
	if concurrency <= 0 {
		concurrency = 16
	}

	sem := make(chan struct{}, concurrency)
	results := make([]ProbeResult, len(nodes))
	var wg sync.WaitGroup

	for i, n := range nodes {
		if !n.Enabled {
			continue
		}
		wg.Add(1)
		go func(idx int, node model.Node) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			r := p.ProbeNode(ctx, node, settings)
			results[idx] = r

			now := time.Now().UTC()
			node.LastProbeAt = &now
			node.Alive = r.Alive
			if r.Alive {
				node.LatencyMs = r.LatencyMs
				node.FailCount = 0
				if r.ExitIP != "" {
					node.ExitIP = r.ExitIP
				}
				if r.ProbedRegion != "" {
					node.ProbedRegion = r.ProbedRegion
				}
				if p.state != nil {
					p.state.RecordNodeSuccess(node.ID)
				}
			} else {
				node.FailCount++
			}
			_ = p.repo.UpdateNodeProbeResult(ctx, &node)
		}(i, n)
	}

	wg.Wait()
	if p.onUpdate != nil {
		p.onUpdate()
	}
	return results
}

const DefaultTestUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// TestNodeURL tests accessing an arbitrary target URL through a specific node and detects
// Cloudflare shield / JS challenge / Turnstile / WAF blocks.
func (p *Prober) TestNodeURL(ctx context.Context, nodeID int64, targetURL, userAgent string, timeout time.Duration) URLTestResult {
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	targetURL = strings.TrimSpace(targetURL)
	if !strings.HasPrefix(strings.ToLower(targetURL), "http://") && !strings.HasPrefix(strings.ToLower(targetURL), "https://") {
		targetURL = "https://" + targetURL
	}
	res := URLTestResult{
		NodeID: nodeID,
		URL:    targetURL,
	}

	pCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			h, port, err := SplitHostPortUint16(addr)
			if err != nil {
				return nil, err
			}
			return p.dialer.DialNode(dCtx, nodeID, h, port)
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}

	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		ua = DefaultTestUserAgent
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,zh-CN;q=0.8")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	lat := int(time.Since(start).Milliseconds())
	if lat <= 0 {
		lat = 1
	}
	res.Reachable = true
	res.StatusCode = resp.StatusCode
	res.LatencyMs = lat
	res.ServerHeader = resp.Header.Get("Server")

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	body := string(bodyBytes)

	if m := htmlTitleRe.FindStringSubmatch(body); len(m) > 1 {
		res.Title = strings.TrimSpace(strings.Join(strings.Fields(m[1]), " "))
	}

	res.CFBlocked, res.CFReason = DetectCloudflareShield(resp.StatusCode, resp.Header, body)
	return res
}

// TestNodesURL runs TestNodeURL concurrently across a batch of nodes.
func (p *Prober) TestNodesURL(ctx context.Context, nodes []model.Node, targetURL, userAgent string, concurrency int, timeout time.Duration) []URLTestResult {
	if concurrency <= 0 {
		concurrency = 16
	}
	sem := make(chan struct{}, concurrency)
	results := make([]URLTestResult, len(nodes))
	var wg sync.WaitGroup

	for i, n := range nodes {
		wg.Add(1)
		go func(idx int, node model.Node) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = URLTestResult{
					NodeID:     node.ID,
					NodeName:   node.Name,
					NodeRegion: node.EffectiveRegion(),
					ExitIP:     node.ExitIP,
					URL:        targetURL,
					Error:      ctx.Err().Error(),
				}
				return
			}
			r := p.TestNodeURL(ctx, node.ID, targetURL, userAgent, timeout)
			r.NodeName = node.Name
			r.NodeRegion = node.EffectiveRegion()
			r.ExitIP = node.ExitIP
			results[idx] = r
		}(i, n)
	}

	wg.Wait()
	return results
}

// DetectCloudflareShield inspects HTTP status, headers, and HTML body for Cloudflare challenge/WAF signatures.
func DetectCloudflareShield(statusCode int, headers http.Header, body string) (bool, string) {
	cfMitigated := strings.ToLower(strings.TrimSpace(headers.Get("Cf-Mitigated")))
	if cfMitigated != "" {
		return true, "cf-mitigated: " + cfMitigated
	}

	lowerBody := strings.ToLower(body)
	server := strings.ToLower(headers.Get("Server"))
	isCF := strings.Contains(server, "cloudflare") || headers.Get("Cf-Ray") != ""

	switch {
	case strings.Contains(lowerBody, "challenges.cloudflare.com/turnstile"):
		return true, "Cloudflare Turnstile Challenge"
	case strings.Contains(lowerBody, "/cdn-cgi/challenge-platform/") || strings.Contains(lowerBody, "cf_chl_opt") || strings.Contains(lowerBody, "cf-browser-verification"):
		return true, "Cloudflare JS / Managed Challenge"
	case strings.Contains(lowerBody, "<title>just a moment...</title>"):
		return true, "Cloudflare Challenge (Just a moment...)"
	case strings.Contains(lowerBody, "attention required! | cloudflare") || strings.Contains(lowerBody, "sorry, you have been blocked"):
		return true, "Cloudflare WAF Block"
	case isCF && (statusCode == http.StatusForbidden || statusCode == http.StatusServiceUnavailable || statusCode == http.StatusTooManyRequests):
		return true, "Cloudflare HTTP " + http.StatusText(statusCode)
	}
	return false, ""
}
