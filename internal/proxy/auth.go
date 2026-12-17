package proxy

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"clash2proxy/internal/core"
	"clash2proxy/internal/model"
	"clash2proxy/internal/store"
)

var (
	ErrAuthRequired     = errors.New("proxy authentication required")
	ErrAuthInvalid      = errors.New("invalid proxy credentials")
	ErrIPNotWhitelisted = errors.New("client IP not in account whitelist")
	ErrAccountDisabled  = errors.New("proxy account disabled")
	ErrAccountExpired   = errors.New("proxy account expired")
	ErrTrafficExceeded  = errors.New("proxy account traffic quota exceeded")
	ErrConcurrencyLimit = errors.New("proxy account max concurrency reached")
)

type ParsedCredentials struct {
	BaseUsername  string
	Region        string
	SessionID     string
	StickyMinutes int
	Strict        bool
}

// ParseUsernameParams parses commercial-style dynamic username parameters:
//   - "alice"                              -> Rotating IP (all regions)
//   - "alice-region-US"                    -> Rotating IP (US)
//   - "alice-region-US-sid-job1-t-10"      -> Sticky IP (US, session job1, 10 min)
//   - "alice-region-US-sid-job1-t-10-strict" -> Sticky IP strict mode
func ParseUsernameParams(raw string) ParsedCredentials {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ParsedCredentials{}
	}
	tokens := strings.Split(raw, "-")
	res := ParsedCredentials{
		BaseUsername: tokens[0],
	}
	for i := 1; i < len(tokens); i++ {
		key := strings.ToLower(tokens[i])
		switch key {
		case "region", "country":
			if i+1 < len(tokens) {
				i++
				res.Region = core.NormalizeRegion(tokens[i])
			}
		case "sid", "session":
			if i+1 < len(tokens) {
				i++
				res.SessionID = tokens[i]
			}
		case "t", "ttl":
			if i+1 < len(tokens) {
				i++
				val := strings.TrimSuffix(strings.ToLower(tokens[i]), "m")
				if mins, err := strconv.Atoi(val); err == nil && mins > 0 {
					res.StickyMinutes = mins
				}
			}
		case "strict":
			res.Strict = true
			if i+1 < len(tokens) && (tokens[i+1] == "1" || strings.EqualFold(tokens[i+1], "true")) {
				i++
			}
		}
	}
	return res
}

type accountEntry struct {
	account  *model.ProxyAccount
	prefixes []netip.Prefix
}

type Authenticator struct {
	mu         sync.RWMutex
	byUsername map[string]accountEntry
	state      store.StateStore
}

func NewAuthenticator(state store.StateStore) *Authenticator {
	return &Authenticator{
		byUsername: make(map[string]accountEntry),
		state:      state,
	}
}

func (a *Authenticator) Reload(accounts []model.ProxyAccount) {
	byUser := make(map[string]accountEntry, len(accounts))

	for i := range accounts {
		cp := accounts[i]
		var prefixes []netip.Prefix
		for _, entry := range cp.IPWhitelist {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			if p, err := netip.ParsePrefix(entry); err == nil {
				prefixes = append(prefixes, p)
			} else if ip, err := netip.ParseAddr(entry); err == nil {
				bits := 32
				if ip.Is6() {
					bits = 128
				}
				prefixes = append(prefixes, netip.PrefixFrom(ip, bits))
			}
		}
		byUser[cp.Username] = accountEntry{account: &cp, prefixes: prefixes}
	}

	a.mu.Lock()
	a.byUsername = byUser
	a.mu.Unlock()
}

// Authenticate always requires valid username & password.
// If the account configures IPWhitelist, clientIP MUST also match one of the whitelisted IPs/CIDRs.
func (a *Authenticator) Authenticate(clientIP, rawUser, password string) (*model.ProxyAccount, ParsedCredentials, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if rawUser == "" {
		return nil, ParsedCredentials{}, ErrAuthRequired
	}

	creds := ParseUsernameParams(rawUser)
	entry, ok := a.byUsername[creds.BaseUsername]
	if !ok {
		return nil, creds, ErrAuthInvalid
	}
	acc := entry.account
	if subtle.ConstantTimeCompare([]byte(acc.Password), []byte(password)) != 1 {
		return nil, creds, ErrAuthInvalid
	}

	if !acc.Enabled {
		return nil, creds, ErrAccountDisabled
	}

	if len(entry.prefixes) > 0 {
		ipStr := clientIP
		if h, _, err := net.SplitHostPort(clientIP); err == nil {
			ipStr = h
		}
		addr, err := netip.ParseAddr(ipStr)
		if err != nil {
			return nil, creds, ErrIPNotWhitelisted
		}
		addr = addr.Unmap()
		allowed := false
		for _, p := range entry.prefixes {
			if p.Contains(addr) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, creds, ErrIPNotWhitelisted
		}
	}

	if acc.ExpireAt != nil && time.Now().After(*acc.ExpireAt) {
		return nil, creds, ErrAccountExpired
	}
	if acc.TrafficLimitBytes > 0 {
		used := acc.TrafficUsedBytes
		if a.state != nil {
			used += a.state.GetAccountPendingTraffic(acc.ID)
		}
		if used >= acc.TrafficLimitBytes {
			return nil, creds, ErrTrafficExceeded
		}
	}

	return acc, creds, nil
}
