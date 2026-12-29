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

func TestDeleteCascadesPoolAndReferenceCleanup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "cascade.db")
	r, err := NewSQLiteRepo(dbPath, nil)
	if err != nil {
		t.Fatalf("NewSQLiteRepo: %v", err)
	}

	ctx := context.Background()

	sub1 := &model.Subscription{Name: "Sub1", SourceType: "file", Enabled: true}
	sub2 := &model.Subscription{Name: "Sub2", SourceType: "file", Enabled: true}
	if err := r.CreateSubscription(ctx, sub1); err != nil {
		t.Fatalf("CreateSubscription sub1: %v", err)
	}
	if err := r.CreateSubscription(ctx, sub2); err != nil {
		t.Fatalf("CreateSubscription sub2: %v", err)
	}

	n1 := &model.Node{SubscriptionID: sub1.ID, Fingerprint: "fp1", Name: "N1", Protocol: "socks5", RawConfig: "{}", Enabled: true}
	n2 := &model.Node{SubscriptionID: sub2.ID, Fingerprint: "fp2", Name: "N2", Protocol: "socks5", RawConfig: "{}", Enabled: true}
	if err := r.UpsertNode(ctx, n1); err != nil {
		t.Fatalf("UpsertNode n1: %v", err)
	}
	if err := r.UpsertNode(ctx, n2); err != nil {
		t.Fatalf("UpsertNode n2: %v", err)
	}

	pool := &model.NodePool{
		Name:            "Pool A",
		SubscriptionIDs: []int64{sub1.ID, sub2.ID},
		NodeIDs:         []int64{n1.ID, n2.ID},
	}
	if err := r.CreateNodePool(ctx, pool); err != nil {
		t.Fatalf("CreateNodePool: %v", err)
	}

	// Delete sub1 -> pool should only retain sub2 and n2
	if err := r.DeleteSubscription(ctx, sub1.ID); err != nil {
		t.Fatalf("DeleteSubscription: %v", err)
	}
	gotPool, err := r.GetNodePool(ctx, pool.ID)
	if err != nil || gotPool == nil {
		t.Fatalf("GetNodePool: %v", err)
	}
	if len(gotPool.SubscriptionIDs) != 1 || gotPool.SubscriptionIDs[0] != sub2.ID {
		t.Fatalf("expected pool subscription_ids=[%d], got %v", sub2.ID, gotPool.SubscriptionIDs)
	}
	if len(gotPool.NodeIDs) != 1 || gotPool.NodeIDs[0] != n2.ID {
		t.Fatalf("expected pool node_ids=[%d], got %v", n2.ID, gotPool.NodeIDs)
	}

	// Bind account and listener to pool, then delete pool -> default_pool_id should reset to 0
	acc := &model.ProxyAccount{Username: "u_pool", Password: "secret", Enabled: true, DefaultPoolID: pool.ID}
	if err := r.CreateProxyAccount(ctx, acc); err != nil {
		t.Fatalf("CreateProxyAccount: %v", err)
	}
	ln := &model.ProxyListener{Name: "L1", ListenAddr: "127.0.0.1:19999", Enabled: true, DefaultPoolID: pool.ID}
	if err := r.CreateProxyListener(ctx, ln); err != nil {
		t.Fatalf("CreateProxyListener: %v", err)
	}
	if err := r.DeleteNodePool(ctx, pool.ID); err != nil {
		t.Fatalf("DeleteNodePool: %v", err)
	}
	gotAcc, _ := r.GetProxyAccount(ctx, acc.ID)
	if gotAcc == nil || gotAcc.DefaultPoolID != 0 {
		t.Fatalf("expected account default_pool_id=0, got %+v", gotAcc)
	}
	gotLn, _ := r.GetProxyListener(ctx, ln.ID)
	if gotLn == nil || gotLn.DefaultPoolID != 0 {
		t.Fatalf("expected listener default_pool_id=0, got %+v", gotLn)
	}

	// Simulate legacy DB with dangling subscription ID, reopen repo -> migrate should clean it
	stalePool := &model.NodePool{Name: "Stale Pool", SubscriptionIDs: []int64{sub2.ID, 99999}}
	if err := r.CreateNodePool(ctx, stalePool); err != nil {
		t.Fatalf("CreateNodePool stale: %v", err)
	}
	_ = r.Close()

	r2, err := NewSQLiteRepo(dbPath, nil)
	if err != nil {
		t.Fatalf("reopen NewSQLiteRepo: %v", err)
	}
	defer r2.Close()

	cleaned, err := r2.GetNodePool(ctx, stalePool.ID)
	if err != nil || cleaned == nil {
		t.Fatalf("GetNodePool after reopen: %v", err)
	}
	if len(cleaned.SubscriptionIDs) != 1 || cleaned.SubscriptionIDs[0] != sub2.ID {
		t.Fatalf("expected stale subscription_ids cleaned to [%d], got %v", sub2.ID, cleaned.SubscriptionIDs)
	}
}
