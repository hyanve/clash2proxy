package proxy

import (
	"testing"

	"clash2proxy/internal/model"
)

func TestTargetGuard(t *testing.T) {
	g := NewTargetGuard()
	g.Reload([]model.BlacklistRule{
		{RuleType: "domain_suffix", Pattern: "bad.com", Enabled: true},
		{RuleType: "domain_wildcard", Pattern: "ads.*.example.org", Enabled: true},
		{RuleType: "ip_cidr", Pattern: "203.0.113.0/24", Enabled: true},
	}, true)

	blockedCases := []string{
		"127.0.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"localhost",
		"sub.bad.com",
		"bad.com",
		"ads.us.example.org",
		"203.0.113.55",
	}
	for _, h := range blockedCases {
		if blocked, _ := g.Check(h); !blocked {
			t.Errorf("expected %q to be blocked", h)
		}
	}

	allowedCases := []string{
		"example.com",
		"notbad.com",
		"8.8.8.8",
	}
	for _, h := range allowedCases {
		if blocked, reason := g.Check(h); blocked {
			t.Errorf("expected %q to be allowed, blocked by: %s", h, reason)
		}
	}
}
