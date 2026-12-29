package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"clash2proxy/internal/crypto"
	"clash2proxy/internal/repo"
	"clash2proxy/internal/service"
	"clash2proxy/internal/store"
)

func TestSetupLockAndAPIFlow(t *testing.T) {
	dir := t.TempDir()
	key, err := crypto.LoadOrCreateMasterKey("", filepath.Join(dir, ".master.key"))
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	fc, _ := crypto.NewFieldCipher(key)
	r, err := repo.NewSQLiteRepo(filepath.Join(dir, "test.db"), fc)
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	st := store.NewMemoryStore(100)
	app := service.NewApp(r, st)
	defer app.Stop()

	srv := NewServer(app, []byte("test-jwt-secret-32-bytes-long!!!"), nil)
	h := srv.Handler()

	// 1. Setup status should be false
	req := httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup status code=%d", rec.Code)
	}
	var stResp struct {
		Initialized bool `json:"initialized"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &stResp)
	if stResp.Initialized {
		t.Fatalf("expected initialized=false")
	}

	// 2. Run setup
	setupBody := `{"username":"admin","password":"password123","listen_addr":"127.0.0.1:0"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(setupBody))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tokResp)
	if tokResp.Token == "" {
		t.Fatalf("expected JWT token from setup")
	}

	// 3. Re-running setup MUST return 403 Forbidden
	req = httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(setupBody))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on duplicate setup, got %d", rec.Code)
	}

	// 4. Create YAML subscription with Bearer JWT
	subPayload := map[string]any{
		"name":        "Local YAML",
		"source_type": "file",
		"content": "proxies:\n  - name: \"🇭🇰 HK-01\"\n    type: socks5\n    server: 198.51.100.1\n    port: 1080\n",
	}
	b, _ := json.Marshal(subPayload)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/subscriptions", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create sub failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Create proxy account
	accPayload := `{"username":"spider_1","password":"pass1234","enabled":true}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/accounts", bytes.NewBufferString(accPayload))
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create account failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Check dashboard & realtime dashboard + origin override
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard failed: %d", rec.Code)
	}
	var dash map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &dash)
	if dash["total_nodes"].(float64) != 1 || dash["total_accounts"].(float64) != 1 {
		t.Fatalf("unexpected dashboard stats: %+v", dash)
	}

	// Update origin region to SG and inspect realtime endpoint
	req = httptest.NewRequest(http.MethodPut, "/api/v1/dashboard/origin", bytes.NewBufferString(`{"origin_region":"sg"}`))
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("set origin failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/realtime", nil)
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard realtime failed: %d %s", rec.Code, rec.Body.String())
	}
	var rtResp struct {
		Runtime struct {
			MemAllocBytes uint64 `json:"mem_alloc_bytes"`
			Goroutines    int    `json:"goroutines"`
		} `json:"runtime"`
		SpeedHistory []any `json:"speed_history"`
		TrafficMap   struct {
			Origin struct {
				Region string `json:"region"`
			} `json:"origin"`
		} `json:"traffic_map"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rtResp); err != nil {
		t.Fatalf("decode realtime response: %v", err)
	}
	if rtResp.Runtime.MemAllocBytes == 0 || rtResp.Runtime.Goroutines <= 0 || len(rtResp.SpeedHistory) == 0 || rtResp.TrafficMap.Origin.Region != "SG" {
		t.Fatalf("unexpected realtime response: %+v", rtResp)
	}

	// 7. Login brute-force rate limit (10 failed attempts -> 429)
	badLogin := `{"username":"admin","password":"wrongpassword"}`
	for i := 0; i < 10; i++ {
		req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(badLogin))
		req.RemoteAddr = "198.51.100.77:12345"
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(badLogin))
	req.RemoteAddr = "198.51.100.77:12345"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 10 failed logins, got %d", rec.Code)
	}
}

func TestCompareSemver(t *testing.T) {
	if compareSemver("v1.19.36", "v1.19.35") <= 0 {
		t.Fatalf("expected v1.19.36 > v1.19.35")
	}
	if compareSemver("v1.19.35", "v1.19.35") != 0 {
		t.Fatalf("expected v1.19.35 == v1.19.35")
	}
	if compareSemver("v1.19.34", "v1.19.35") >= 0 {
		t.Fatalf("expected v1.19.34 < v1.19.35")
	}
	if compareSemver("v1.20.0-alpha", "v1.19.99") <= 0 {
		t.Fatalf("expected v1.20.0-alpha > v1.19.99")
	}
}
