package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

const (
	maxGeoHostCache   = 1024
	maxGeoPrefixCache = 1024
	hostCacheTTL      = 6 * time.Hour
	prefixCacheTTL    = 24 * time.Hour
	geoQueueSize      = 64
	geoAPIInterval    = 1500 * time.Millisecond // <= 40 req/min, gentle on free APIs & CPU
)

type geoCacheEntry struct {
	region    string
	expiresAt time.Time
}

type geoJob struct {
	host string
}

type OriginInfo struct {
	Region       string `json:"region"`
	IP           string `json:"ip,omitempty"`
	AutoDetected bool   `json:"auto_detected"`
}

// GeoResolver resolves destination hosts/IPs to ISO-3166-1 alpha-2 country codes
// with minimal CPU, RAM, and network overhead:
//  1. Optional local MaxMind Country/City .mmdb (zero network, microsecond lookups)
//  2. Bounded in-memory host & /24 subnet prefix cache
//  3. Instant ccTLD & well-known domain hints so proxy forwarding is never blocked
//  4. Single rate-limited background worker for real DNS + lightweight country lookup
type GeoResolver struct {
	mu          sync.RWMutex
	mmdb        *maxminddb.Reader
	hostCache   map[string]geoCacheEntry
	prefixCache map[string]geoCacheEntry
	inFlight    map[string]struct{}

	originMu     sync.RWMutex
	manualOrigin string
	autoOrigin   string
	autoIP       string

	onResolved func(host, region string)
	queue      chan geoJob
	stopCh     chan struct{}
	stopOnce   sync.Once
	httpClient *http.Client
	disableNet bool // for deterministic unit tests
}

func NewGeoResolver(dataDir string, onResolved func(host, region string)) *GeoResolver {
	g := &GeoResolver{
		hostCache:   make(map[string]geoCacheEntry, 128),
		prefixCache: make(map[string]geoCacheEntry, 128),
		inFlight:    make(map[string]struct{}, 32),
		onResolved:  onResolved,
		queue:       make(chan geoJob, geoQueueSize),
		stopCh:      make(chan struct{}),
		httpClient: &http.Client{
			Timeout: 4 * time.Second,
			Transport: &http.Transport{
				DisableKeepAlives: true,
			},
		},
	}
	if dataDir != "" {
		g.tryLoadMMDB(dataDir)
	}
	go g.worker()
	return g
}

// LoadMMDB optionally opens a local MaxMind Country/City .mmdb from dataDir if present.
func (g *GeoResolver) LoadMMDB(dataDir string) {
	if dataDir == "" {
		return
	}
	g.tryLoadMMDB(dataDir)
}

func (g *GeoResolver) tryLoadMMDB(dataDir string) {
	candidates := []string{
		filepath.Join(dataDir, "GeoLite2-Country.mmdb"),
		filepath.Join(dataDir, "Country.mmdb"),
		filepath.Join(dataDir, "GeoLite2-City.mmdb"),
		filepath.Join(dataDir, "geoip.mmdb"),
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if reader, err := maxminddb.Open(p); err == nil {
				g.mu.Lock()
				if g.mmdb != nil {
					_ = g.mmdb.Close()
				}
				g.mmdb = reader
				g.mu.Unlock()
				return
			}
		}
	}
}

func (g *GeoResolver) Close() {
	g.stopOnce.Do(func() {
		close(g.stopCh)
		g.mu.Lock()
		if g.mmdb != nil {
			_ = g.mmdb.Close()
			g.mmdb = nil
		}
		g.mu.Unlock()
	})
}

// SetManualOrigin updates the user-configured origin region override (empty = auto).
func (g *GeoResolver) SetManualOrigin(region string) {
	norm := NormalizeRegion(region)
	if norm == "OTHER" {
		norm = ""
	}
	g.originMu.Lock()
	g.manualOrigin = norm
	g.originMu.Unlock()
}

// GetOrigin returns the effective local gateway origin country info.
func (g *GeoResolver) GetOrigin() OriginInfo {
	g.originMu.RLock()
	manual := g.manualOrigin
	auto := g.autoOrigin
	ip := g.autoIP
	g.originMu.RUnlock()

	if manual != "" {
		return OriginInfo{Region: manual, IP: ip, AutoDetected: false}
	}
	if auto != "" {
		return OriginInfo{Region: auto, IP: ip, AutoDetected: true}
	}
	return OriginInfo{Region: "CN", IP: ip, AutoDetected: false}
}

// DetectOriginAsync performs a single direct lightweight CF trace check to infer host country.
func (g *GeoResolver) DetectOriginAsync() {
	if g.disableNet {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://cp.cloudflare.com/cdn-cgi/trace", nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", "clash2proxy-geo/1.0")
		resp, err := g.httpClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			return
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		ip, loc := ParseCFTrace(string(body))
		if loc != "" || ip != "" {
			g.originMu.Lock()
			if loc != "" && loc != "OTHER" {
				g.autoOrigin = loc
			}
			if ip != "" {
				g.autoIP = ip
			}
			g.originMu.Unlock()
		}
	}()
}

// LookupTarget returns the best-known ISO country code for a target host (or IP)
// without blocking the proxy path. If not yet cached, it enqueues a background lookup
// and returns an immediate heuristic guess when available.
func (g *GeoResolver) LookupTarget(rawHost string) string {
	host := normalizeTargetHost(rawHost)
	if host == "" {
		return "OTHER"
	}

	now := time.Now()
	g.mu.RLock()
	if ent, ok := g.hostCache[host]; ok && now.Before(ent.expiresAt) {
		g.mu.RUnlock()
		return ent.region
	}
	g.mu.RUnlock()

	// Literal IP fast path
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
			return "OTHER"
		}
		if reg := g.lookupMMDB(addr); reg != "" {
			g.setHostCache(host, reg)
			return reg
		}
		if reg := g.getPrefixCache(addr); reg != "" {
			g.setHostCache(host, reg)
			return reg
		}
		g.enqueue(host)
		return "OTHER"
	}

	// Domain path: enqueue async resolution and immediately return lightweight hint
	g.enqueue(host)
	if hint := guessRegionFromDomain(host); hint != "" {
		return hint
	}
	return "OTHER"
}

func (g *GeoResolver) enqueue(host string) {
	if g.disableNet {
		return
	}
	g.mu.Lock()
	if _, exists := g.inFlight[host]; exists {
		g.mu.Unlock()
		return
	}
	g.inFlight[host] = struct{}{}
	g.mu.Unlock()

	select {
	case g.queue <- geoJob{host: host}:
	default:
		// Drop under burst pressure to preserve low resource usage
		g.mu.Lock()
		delete(g.inFlight, host)
		g.mu.Unlock()
	}
}

func (g *GeoResolver) worker() {
	var lastAPICall time.Time
	for {
		select {
		case <-g.stopCh:
			return
		case job := <-g.queue:
			reg := g.resolveJob(job.host, &lastAPICall)
			g.mu.Lock()
			delete(g.inFlight, job.host)
			g.mu.Unlock()

			if reg != "" {
				g.setHostCache(job.host, reg)
				if g.onResolved != nil {
					g.onResolved(job.host, reg)
				}
			}
		}
	}
}

func (g *GeoResolver) resolveJob(host string, lastAPICall *time.Time) string {
	var addr netip.Addr
	if parsed, err := netip.ParseAddr(host); err == nil {
		addr = parsed.Unmap()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		cancel()
		if err != nil || len(ips) == 0 {
			return guessRegionFromDomain(host)
		}
		for _, ip := range ips {
			if a, ok := netip.AddrFromSlice(ip.IP); ok {
				a = a.Unmap()
				if a.Is4() && !a.IsPrivate() && !a.IsLoopback() {
					addr = a
					break
				}
				if !addr.IsValid() && !a.IsPrivate() && !a.IsLoopback() {
					addr = a
				}
			}
		}
		if !addr.IsValid() {
			return guessRegionFromDomain(host)
		}
	}

	if reg := g.lookupMMDB(addr); reg != "" {
		return reg
	}
	if reg := g.getPrefixCache(addr); reg != "" {
		return reg
	}

	// Rate-limited minimal HTTP country lookup (~35 bytes JSON response)
	if wait := geoAPIInterval - time.Since(*lastAPICall); wait > 0 {
		select {
		case <-g.stopCh:
			return ""
		case <-time.After(wait):
		}
	}
	*lastAPICall = time.Now()

	if reg := g.queryIPCountry(addr.String()); reg != "" {
		g.setPrefixCache(addr, reg)
		return reg
	}
	return guessRegionFromDomain(host)
}

func (g *GeoResolver) lookupMMDB(addr netip.Addr) string {
	g.mu.RLock()
	reader := g.mmdb
	g.mu.RUnlock()
	if reader == nil {
		return ""
	}
	var record struct {
		Country struct {
			ISOCode string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
		RegisteredCountry struct {
			ISOCode string `maxminddb:"iso_code"`
		} `maxminddb:"registered_country"`
	}
	ip := net.IP(addr.AsSlice())
	if err := reader.Lookup(ip, &record); err != nil {
		return ""
	}
	code := record.Country.ISOCode
	if code == "" {
		code = record.RegisteredCountry.ISOCode
	}
	if code == "" {
		return ""
	}
	return NormalizeRegion(code)
}

func (g *GeoResolver) queryIPCountry(ip string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	url := fmt.Sprintf("http://ip-api.com/json/%s?fields=status,countryCode", ip)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "clash2proxy-geo/1.0")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var res struct {
		Status      string `json:"status"`
		CountryCode string `json:"countryCode"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512)).Decode(&res); err != nil {
		return ""
	}
	if res.Status != "success" || len(res.CountryCode) != 2 {
		return ""
	}
	return NormalizeRegion(res.CountryCode)
}

func ipPrefixKey(addr netip.Addr) string {
	a := addr.Unmap()
	if a.Is4() {
		b := a.As4()
		return fmt.Sprintf("%d.%d.%d.0/24", b[0], b[1], b[2])
	}
	p, err := a.Prefix(48)
	if err != nil {
		return a.String()
	}
	return p.Masked().String()
}

func (g *GeoResolver) getPrefixCache(addr netip.Addr) string {
	k := ipPrefixKey(addr)
	now := time.Now()
	g.mu.RLock()
	ent, ok := g.prefixCache[k]
	g.mu.RUnlock()
	if ok && now.Before(ent.expiresAt) {
		return ent.region
	}
	return ""
}

func (g *GeoResolver) setPrefixCache(addr netip.Addr, region string) {
	k := ipPrefixKey(addr)
	now := time.Now()
	g.mu.Lock()
	if len(g.prefixCache) >= maxGeoPrefixCache {
		// Evict expired entries first, else clear half to stay bounded in O(n)
		for ck, cv := range g.prefixCache {
			if now.After(cv.expiresAt) {
				delete(g.prefixCache, ck)
			}
		}
		if len(g.prefixCache) >= maxGeoPrefixCache {
			n := 0
			for ck := range g.prefixCache {
				delete(g.prefixCache, ck)
				n++
				if n >= maxGeoPrefixCache/2 {
					break
				}
			}
		}
	}
	g.prefixCache[k] = geoCacheEntry{region: region, expiresAt: now.Add(prefixCacheTTL)}
	g.mu.Unlock()
}

func (g *GeoResolver) setHostCache(host, region string) {
	now := time.Now()
	g.mu.Lock()
	if len(g.hostCache) >= maxGeoHostCache {
		for ck, cv := range g.hostCache {
			if now.After(cv.expiresAt) {
				delete(g.hostCache, ck)
			}
		}
		if len(g.hostCache) >= maxGeoHostCache {
			n := 0
			for ck := range g.hostCache {
				delete(g.hostCache, ck)
				n++
				if n >= maxGeoHostCache/2 {
					break
				}
			}
		}
	}
	g.hostCache[host] = geoCacheEntry{region: region, expiresAt: now.Add(hostCacheTTL)}
	g.mu.Unlock()
}

func normalizeTargetHost(raw string) string {
	h := strings.TrimSpace(strings.ToLower(raw))
	if h == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	h = strings.TrimSuffix(h, ".")
	return h
}

var ccTLDRegionMap = map[string]string{
	"cn": "CN", "hk": "HK", "tw": "TW", "mo": "MO",
	"jp": "JP", "kr": "KR", "sg": "SG", "my": "MY",
	"th": "TH", "vn": "VN", "ph": "PH", "id": "ID",
	"in": "IN", "au": "AU", "nz": "NZ", "us": "US",
	"ca": "CA", "mx": "MX", "br": "BR", "ar": "AR",
	"cl": "CL", "pe": "PE", "uk": "GB", "gb": "GB",
	"ie": "IE", "fr": "FR", "de": "DE", "nl": "NL",
	"be": "BE", "lu": "LU", "ch": "CH", "at": "AT",
	"es": "ES", "pt": "PT", "it": "IT", "se": "SE",
	"no": "NO", "fi": "FI", "dk": "DK", "is": "IS",
	"pl": "PL", "cz": "CZ", "sk": "SK", "hu": "HU",
	"ro": "RO", "bg": "BG", "gr": "GR", "ua": "UA",
	"ru": "RU", "tr": "TR", "ae": "AE", "sa": "SA",
	"il": "IL", "za": "ZA", "eg": "EG", "ng": "NG",
	"pk": "PK", "bd": "BD", "kz": "KZ",
}

var wellKnownDomainRegion = map[string]string{
	"google.com":            "US",
	"googleapis.com":        "US",
	"gstatic.com":           "US",
	"youtube.com":           "US",
	"youtu.be":              "US",
	"github.com":            "US",
	"githubusercontent.com": "US",
	"openai.com":            "US",
	"chatgpt.com":           "US",
	"anthropic.com":         "US",
	"claude.ai":             "US",
	"cloudflare.com":        "US",
	"amazonaws.com":         "US",
	"microsoft.com":         "US",
	"live.com":              "US",
	"apple.com":             "US",
	"icloud.com":            "US",
	"x.com":                 "US",
	"twitter.com":           "US",
	"reddit.com":            "US",
	"wikipedia.org":         "US",
	"discord.com":           "US",
	"netflix.com":           "US",
	"amazon.com":            "US",
	"facebook.com":          "US",
	"instagram.com":         "US",
	"linkedin.com":          "US",
	"npmjs.org":             "US",
	"pypi.org":              "US",
	"docker.io":             "US",
	"docker.com":            "US",
	"telegram.org":          "NL",
	"spotify.com":           "SE",
	"binance.com":           "JP",
	"baidu.com":             "CN",
	"qq.com":                "CN",
	"taobao.com":            "CN",
	"tmall.com":             "CN",
	"jd.com":                "CN",
	"bilibili.com":          "CN",
	"douyin.com":            "CN",
	"zhihu.com":             "CN",
	"weibo.com":             "CN",
	"aliyun.com":            "CN",
	"aliyuncs.com":          "CN",
	"tencent.com":           "CN",
	"163.com":               "CN",
	"naver.com":             "KR",
	"kakao.com":             "KR",
	"line.me":               "JP",
	"yandex.ru":             "RU",
	"vk.com":                "RU",
}

func guessRegionFromDomain(host string) string {
	// Check exact / suffix match against well-known domains first
	for suffix, reg := range wellKnownDomainRegion {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return reg
		}
	}
	// Check country-code TLD (e.g. example.co.jp -> jp, site.de -> de)
	parts := strings.Split(host, ".")
	if len(parts) >= 2 {
		tld := parts[len(parts)-1]
		if reg, ok := ccTLDRegionMap[tld]; ok {
			return reg
		}
	}
	return ""
}
