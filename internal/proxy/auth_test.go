package proxy

import (
	"testing"

	"clash2proxy/internal/model"
	"clash2proxy/internal/store"
)

func TestParseUsernameParams(t *testing.T) {
	c1 := ParseUsernameParams("spider_01")
	if c1.BaseUsername != "spider_01" || c1.Region != "" || c1.SessionID != "" {
		t.Fatalf("unexpected c1: %+v", c1)
	}

	c2 := ParseUsernameParams("spider_01-region-uk")
	if c2.BaseUsername != "spider_01" || c2.Region != "GB" || c2.SessionID != "" {
		t.Fatalf("unexpected c2: %+v", c2)
	}

	c3 := ParseUsernameParams("spider_01-region-US-sid-job42-t-15")
	if c3.BaseUsername != "spider_01" || c3.Region != "US" || c3.SessionID != "job42" || c3.StickyMinutes != 15 || c3.Strict {
		t.Fatalf("unexpected c3: %+v", c3)
	}

	c4 := ParseUsernameParams("spider_01-region-JP-sid-abc-t-5-strict")
	if !c4.Strict || c4.Region != "JP" || c4.SessionID != "abc" || c4.StickyMinutes != 5 {
		t.Fatalf("unexpected c4: %+v", c4)
	}
}

func TestAuthenticatorAndWhitelist(t *testing.T) {
	st := store.NewMemoryStore(10)
	auth := NewAuthenticator(st)
	auth.Reload([]model.ProxyAccount{
		{
			ID:                1,
			Username:          "alice",
			Password:          "secret123",
			Enabled:           true,
			TrafficLimitBytes: 1000,
			TrafficUsedBytes:  400,
			IPWhitelist:       []string{"10.0.0.5", "192.168.10.0/24"},
		},
	})

	// Basic auth with dynamic params from whitelisted IP
	acc, creds, err := auth.Authenticate("192.168.10.99:5555", "alice-region-US-sid-s1-t-10", "secret123")
	if err != nil || acc.ID != 1 || creds.Region != "US" || creds.SessionID != "s1" || creds.StickyMinutes != 10 {
		t.Fatalf("auth failed: err=%v acc=%+v creds=%+v", err, acc, creds)
	}

	// Non-whitelisted IP MUST be rejected even with valid credentials
	if _, _, err := auth.Authenticate("1.2.3.4:5555", "alice", "secret123"); err != ErrIPNotWhitelisted {
		t.Fatalf("expected ErrIPNotWhitelisted, got %v", err)
	}

	// Passwordless request MUST be rejected even from whitelisted IP
	if _, _, err := auth.Authenticate("192.168.10.99:4321", "", ""); err != ErrAuthRequired {
		t.Fatalf("expected ErrAuthRequired without credentials, got %v", err)
	}

	// Wrong password
	if _, _, err := auth.Authenticate("192.168.10.99:5555", "alice", "wrong"); err != ErrAuthInvalid {
		t.Fatalf("expected ErrAuthInvalid, got %v", err)
	}

	// Traffic quota exceeded via pending cache
	st.AddAccountTraffic(1, 600)
	if _, _, err := auth.Authenticate("192.168.10.99:5555", "alice", "secret123"); err != ErrTrafficExceeded {
		t.Fatalf("expected ErrTrafficExceeded, got %v", err)
	}
}
