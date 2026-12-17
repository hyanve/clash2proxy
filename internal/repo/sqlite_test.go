package repo

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"clash2proxy/internal/crypto"
	"clash2proxy/internal/model"
)

func TestSQLiteRepoEncryptedAtRest(t *testing.T) {
	dir := t.TempDir()
	key, err := crypto.LoadOrCreateMasterKey("", filepath.Join(dir, ".master.key"))
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	fc, err := crypto.NewFieldCipher(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	dbPath := filepath.Join(dir, "test.db")
	r, err := NewSQLiteRepo(dbPath, fc)
	if err != nil {
		t.Fatalf("NewSQLiteRepo: %v", err)
	}
	defer r.Close()

	ctx := context.Background()

	// Create subscription with secret URL
	sub := &model.Subscription{
		Name:       "Airport A",
		SourceType: "url",
		URL:        "https://sub.example.com/clash?token=secret_token_999",
		Enabled:    true,
	}
	if err := r.CreateSubscription(ctx, sub); err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}

	// Verify raw DB column is encrypted
	var rawURL string
	if err := r.db.QueryRow(`SELECT url FROM subscriptions WHERE id = ?`, sub.ID).Scan(&rawURL); err != nil {
		t.Fatalf("raw query url: %v", err)
	}
	if !crypto.IsEncrypted(rawURL) || strings.Contains(rawURL, "secret_token_999") {
		t.Fatalf("expected encrypted url in db, got %q", rawURL)
	}

	// Verify repository decrypts transparently
	gotSub, err := r.GetSubscription(ctx, sub.ID)
	if err != nil || gotSub == nil {
		t.Fatalf("GetSubscription: %v", err)
	}
	if gotSub.URL != sub.URL {
		t.Fatalf("decrypted URL mismatch: got %q, want %q", gotSub.URL, sub.URL)
	}

	// Verify node raw_config encryption and upsert preserves manual_region
	node := &model.Node{
		SubscriptionID: sub.ID,
		Fingerprint:    "fp-1",
		Name:           "HK-01",
		Protocol:       "vmess",
		RawConfig:      `{"name":"HK-01","type":"vmess","uuid":"secret-uuid-111"}`,
		Enabled:        true,
		ParsedRegion:   "HK",
	}
	if err := r.UpsertNode(ctx, node); err != nil {
		t.Fatalf("UpsertNode: %v", err)
	}
	if err := r.UpdateNodeMeta(ctx, node.ID, false, "SG"); err != nil {
		t.Fatalf("UpdateNodeMeta: %v", err)
	}

	// Re-upsert same fingerprint should preserve enabled=false and manual_region=SG
	node.Name = "HK-01-Renamed"
	node.Enabled = true
	if err := r.UpsertNode(ctx, node); err != nil {
		t.Fatalf("UpsertNode 2: %v", err)
	}
	gotNode, err := r.GetNode(ctx, node.ID)
	if err != nil || gotNode == nil {
		t.Fatalf("GetNode: %v", err)
	}
	if gotNode.Enabled != false || gotNode.ManualRegion != "SG" || gotNode.Name != "HK-01-Renamed" {
		t.Fatalf("upsert did not preserve metadata: %+v", gotNode)
	}
	var rawNodeCfg string
	_ = r.db.QueryRow(`SELECT raw_config FROM nodes WHERE id = ?`, node.ID).Scan(&rawNodeCfg)
	if !crypto.IsEncrypted(rawNodeCfg) || strings.Contains(rawNodeCfg, "secret-uuid-111") {
		t.Fatalf("expected encrypted node raw_config, got %q", rawNodeCfg)
	}

	// Verify proxy account password encryption
	acc := &model.ProxyAccount{
		Username: "spider_01",
		Password: "mySuperSecretPassword!",
		Enabled:  true,
	}
	if err := r.CreateProxyAccount(ctx, acc); err != nil {
		t.Fatalf("CreateProxyAccount: %v", err)
	}
	var rawPass string
	_ = r.db.QueryRow(`SELECT password FROM proxy_accounts WHERE id = ?`, acc.ID).Scan(&rawPass)
	if !crypto.IsEncrypted(rawPass) || strings.Contains(rawPass, "mySuperSecretPassword") {
		t.Fatalf("expected encrypted password in db, got %q", rawPass)
	}
	gotAcc, err := r.GetProxyAccountByUsername(ctx, "spider_01")
	if err != nil || gotAcc.Password != acc.Password {
		t.Fatalf("GetProxyAccountByUsername mismatch: %v %+v", err, gotAcc)
	}
}
