package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/common/convert"
	"gopkg.in/yaml.v3"

	"clash2proxy/internal/model"
)

type clashConfigDoc struct {
	Proxies []map[string]any `yaml:"proxies"`
}

type SubscriptionMeta struct {
	UploadBytes       int64
	DownloadBytes     int64
	TotalBytes        int64
	ExpireAt          *time.Time
	UpdateIntervalMin int
}

type ParsedNode struct {
	Fingerprint  string
	Name         string
	Protocol     string
	RawConfig    string
	ParsedRegion string
}

// UnwrapClashURL extracts the actual subscription URL from clash://install-config?url=...
func UnwrapClashURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(raw), "clash://") {
		if u, err := url.Parse(raw); err == nil {
			if inner := u.Query().Get("url"); inner != "" {
				return inner
			}
		}
	}
	return raw
}

type FetchOptions struct {
	Timeout           time.Duration
	ProxyURL          string
	CustomDialContext func(ctx context.Context, network, addr string) (net.Conn, error)
}

// FetchSubscription downloads a subscription URL directly.
func FetchSubscription(ctx context.Context, rawURL string, timeout time.Duration) ([]byte, SubscriptionMeta, error) {
	return FetchSubscriptionWithOptions(ctx, rawURL, FetchOptions{Timeout: timeout})
}

// FetchSubscriptionWithOptions downloads a subscription URL mimicking Mihomo/FlClash User-Agent,
// optionally routing through a custom HTTP/HTTPS/SOCKS5 proxy URL or a custom DialContext (e.g. pool nodes).
func FetchSubscriptionWithOptions(ctx context.Context, rawURL string, opts FetchOptions) ([]byte, SubscriptionMeta, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	target := UnwrapClashURL(rawURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, SubscriptionMeta{}, err
	}
	req.Header.Set("User-Agent", "clash.meta/1.19.0")
	req.Header.Set("Accept", "*/*")

	transport := &http.Transport{
		DisableKeepAlives: true,
	}
	if opts.CustomDialContext != nil {
		transport.DialContext = opts.CustomDialContext
	} else if strings.TrimSpace(opts.ProxyURL) != "" {
		parsedProxy, err := url.Parse(strings.TrimSpace(opts.ProxyURL))
		if err != nil {
			return nil, SubscriptionMeta{}, fmt.Errorf("invalid proxy_url: %w", err)
		}
		transport.Proxy = http.ProxyURL(parsedProxy)
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, SubscriptionMeta{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, SubscriptionMeta{}, fmt.Errorf("subscription HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20)) // 20 MB cap
	if err != nil {
		return nil, SubscriptionMeta{}, err
	}

	meta := ParseSubscriptionUserinfo(resp.Header.Get("Subscription-Userinfo"))
	if iv := strings.TrimSpace(resp.Header.Get("Profile-Update-Interval")); iv != "" {
		if hours, err := strconv.Atoi(iv); err == nil && hours > 0 {
			meta.UpdateIntervalMin = hours * 60
		}
	}
	return body, meta, nil
}

// ParseSubscriptionUserinfo parses "upload=123; download=456; total=789; expire=1700000000".
func ParseSubscriptionUserinfo(header string) SubscriptionMeta {
	var meta SubscriptionMeta
	if strings.TrimSpace(header) == "" {
		return meta
	}
	parts := strings.Split(header, ";")
	for _, p := range parts {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		val, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			continue
		}
		switch k {
		case "upload":
			meta.UploadBytes = val
		case "download":
			meta.DownloadBytes = val
		case "total":
			meta.TotalBytes = val
		case "expire":
			if val > 0 {
				t := time.Unix(val, 0).UTC()
				meta.ExpireAt = &t
			}
		}
	}
	return meta
}

// ParseNodes parses Clash YAML, Base64 subscriptions, or raw URI share links (ss://, vmess://, vless://, etc.),
// validates each proxy via Mihomo's adapter.ParseProxy, and applies include/exclude regex filters.
func ParseNodes(raw []byte, includePattern, excludePattern string) ([]ParsedNode, error) {
	var mappings []map[string]any

	// 1. Try standard Clash YAML ("proxies:")
	var doc clashConfigDoc
	if err := yaml.Unmarshal(raw, &doc); err == nil && len(doc.Proxies) > 0 {
		mappings = doc.Proxies
	} else {
		// 2. Try YAML list of proxy maps directly
		var list []map[string]any
		if err := yaml.Unmarshal(raw, &list); err == nil && len(list) > 0 && list[0]["type"] != nil {
			mappings = list
		}
	}

	// 3. Fallback to Mihomo's V2Ray/Base64/URI converter
	if len(mappings) == 0 {
		converted, err := convert.ConvertsV2Ray(raw)
		if err == nil && len(converted) > 0 {
			mappings = converted
		}
	}

	if len(mappings) == 0 {
		return nil, fmt.Errorf("no valid proxy nodes found in content")
	}

	var incRe, excRe *regexp.Regexp
	var err error
	if strings.TrimSpace(includePattern) != "" {
		if incRe, err = regexp.Compile(includePattern); err != nil {
			return nil, fmt.Errorf("invalid include regex: %w", err)
		}
	}
	if strings.TrimSpace(excludePattern) != "" {
		if excRe, err = regexp.Compile(excludePattern); err != nil {
			return nil, fmt.Errorf("invalid exclude regex: %w", err)
		}
	}

	seen := make(map[string]struct{}, len(mappings))
	out := make([]ParsedNode, 0, len(mappings))

	for _, m := range mappings {
		name := strings.TrimSpace(fmt.Sprint(m["name"]))
		if name == "" || name == "<nil>" {
			continue
		}
		if incRe != nil && !incRe.MatchString(name) {
			continue
		}
		if excRe != nil && excRe.MatchString(name) {
			continue
		}
		// Validate with Mihomo parser so broken/unsupported nodes don't enter the pool
		p, err := adapter.ParseProxy(m)
		if err != nil {
			continue
		}
		_ = p.Close()

		rawJSON, err := json.Marshal(m)
		if err != nil {
			continue
		}
		fp := ComputeNodeFingerprint(m)
		if _, dup := seen[fp]; dup {
			continue
		}
		seen[fp] = struct{}{}

		proto := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["type"])))
		out = append(out, ParsedNode{
			Fingerprint:  fp,
			Name:         name,
			Protocol:     proto,
			RawConfig:    string(rawJSON),
			ParsedRegion: ParseRegionFromName(name),
		})
	}
	return out, nil
}

// ComputeNodeFingerprint produces a stable fingerprint for incremental subscription diffing.
func ComputeNodeFingerprint(m map[string]any) string {
	parts := []string{
		fmt.Sprint(m["type"]),
		fmt.Sprint(m["server"]),
		fmt.Sprint(m["port"]),
		fmt.Sprint(m["uuid"]),
		fmt.Sprint(m["password"]),
		fmt.Sprint(m["cipher"]),
		fmt.Sprint(m["network"]),
		fmt.Sprint(m["servername"]),
		fmt.Sprint(m["sni"]),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:16])
}

// ConvertParsedToModel builds a model.Node from a ParsedNode.
func ConvertParsedToModel(subID int64, p ParsedNode) *model.Node {
	return &model.Node{
		SubscriptionID: subID,
		Fingerprint:    p.Fingerprint,
		Name:           p.Name,
		Protocol:       p.Protocol,
		RawConfig:      p.RawConfig,
		Enabled:        true,
		ParsedRegion:   p.ParsedRegion,
	}
}
