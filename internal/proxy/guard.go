package proxy

import (
	"net/netip"
	"path/filepath"
	"strings"
	"sync"

	"clash2proxy/internal/model"
)

var privatePrefixes = func() []netip.Prefix {
	cidrs := []string{
		"127.0.0.0/8",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"169.254.0.0/16",
		"0.0.0.0/8",
		"::1/128",
		"fc00::/7",
		"fe80::/10",
	}
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		if p, err := netip.ParsePrefix(c); err == nil {
			out = append(out, p)
		}
	}
	return out
}()

type TargetGuard struct {
	mu              sync.RWMutex
	blockPrivateIPs bool
	domainSuffixes  []string
	domainWildcards []string
	ipPrefixes      []netip.Prefix
}

func NewTargetGuard() *TargetGuard {
	return &TargetGuard{blockPrivateIPs: true}
}

func (g *TargetGuard) Reload(rules []model.BlacklistRule, blockPrivateIPs bool) {
	var suffixes, wildcards []string
	var prefixes []netip.Prefix

	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		pat := strings.ToLower(strings.TrimSpace(r.Pattern))
		if pat == "" {
			continue
		}
		switch r.RuleType {
		case "domain_suffix":
			suffixes = append(suffixes, strings.TrimPrefix(pat, "."))
		case "domain_wildcard":
			wildcards = append(wildcards, pat)
		case "ip_cidr":
			if p, err := netip.ParsePrefix(pat); err == nil {
				prefixes = append(prefixes, p)
			} else if ip, err := netip.ParseAddr(pat); err == nil {
				bits := 32
				if ip.Is6() {
					bits = 128
				}
				prefixes = append(prefixes, netip.PrefixFrom(ip, bits))
			}
		}
	}

	g.mu.Lock()
	g.blockPrivateIPs = blockPrivateIPs
	g.domainSuffixes = suffixes
	g.domainWildcards = wildcards
	g.ipPrefixes = prefixes
	g.mu.Unlock()
}

// Check returns (blocked, reason) for a destination host (domain or IP).
func (g *TargetGuard) Check(host string) (bool, string) {
	h := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	if h == "" {
		return true, "empty target host"
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	if g.blockPrivateIPs {
		if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
			return true, "private host blocked (SSRF protection)"
		}
		if ip, err := netip.ParseAddr(h); err == nil {
			ip = ip.Unmap()
			for _, p := range privatePrefixes {
				if p.Contains(ip) {
					return true, "private IP blocked (SSRF protection)"
				}
			}
		}
	}

	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		for _, p := range g.ipPrefixes {
			if p.Contains(ip) {
				return true, "IP matched blacklist rule " + p.String()
			}
		}
		return false, ""
	}

	for _, s := range g.domainSuffixes {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true, "domain matched blacklist suffix " + s
		}
	}
	for _, w := range g.domainWildcards {
		if matched, err := filepath.Match(w, h); err == nil && matched {
			return true, "domain matched blacklist wildcard " + w
		}
	}

	return false, ""
}
