package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"clash2proxy/internal/crypto"
	"clash2proxy/internal/model"
)

type SQLiteRepo struct {
	db     *sql.DB
	cipher *crypto.FieldCipher
}

func NewSQLiteRepo(dbPath string, cipher *crypto.FieldCipher) (*SQLiteRepo, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer safety
	db.SetMaxIdleConns(1)

	r := &SQLiteRepo{db: db, cipher: cipher}
	if err := r.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return r, nil
}

func (r *SQLiteRepo) Close() error {
	return r.db.Close()
}

func (r *SQLiteRepo) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS admin_users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS system_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			payload TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS subscriptions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			source_type TEXT NOT NULL,
			url TEXT NOT NULL DEFAULT '',
			proxy_mode TEXT NOT NULL DEFAULT 'direct',
			proxy_url TEXT NOT NULL DEFAULT '',
			auto_update_minutes INTEGER NOT NULL DEFAULT 720,
			include_regex TEXT NOT NULL DEFAULT '',
			exclude_regex TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			upload_bytes INTEGER NOT NULL DEFAULT 0,
			download_bytes INTEGER NOT NULL DEFAULT 0,
			total_bytes INTEGER NOT NULL DEFAULT 0,
			expire_at DATETIME,
			node_count INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			last_sync_at DATETIME,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS nodes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			subscription_id INTEGER NOT NULL,
			fingerprint TEXT NOT NULL,
			name TEXT NOT NULL,
			protocol TEXT NOT NULL,
			raw_config TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			parsed_region TEXT NOT NULL DEFAULT '',
			probed_region TEXT NOT NULL DEFAULT '',
			manual_region TEXT NOT NULL DEFAULT '',
			exit_ip TEXT NOT NULL DEFAULT '',
			latency_ms INTEGER NOT NULL DEFAULT 0,
			alive INTEGER NOT NULL DEFAULT 0,
			fail_count INTEGER NOT NULL DEFAULT 0,
			last_probe_at DATETIME,
			total_tx_bytes INTEGER NOT NULL DEFAULT 0,
			total_rx_bytes INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			UNIQUE(subscription_id, fingerprint),
			FOREIGN KEY(subscription_id) REFERENCES subscriptions(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS node_pools (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			subscription_ids TEXT NOT NULL DEFAULT '[]',
			regions TEXT NOT NULL DEFAULT '[]',
			node_ids TEXT NOT NULL DEFAULT '[]',
			target_probe_url TEXT NOT NULL DEFAULT '',
			target_probe_ua TEXT NOT NULL DEFAULT '',
			exclude_cf_blocked INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS proxy_accounts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			expire_at DATETIME,
			traffic_limit_bytes INTEGER NOT NULL DEFAULT 0,
			traffic_used_bytes INTEGER NOT NULL DEFAULT 0,
			max_concurrency INTEGER NOT NULL DEFAULT 0,
			default_pool_id INTEGER NOT NULL DEFAULT 0,
			ip_whitelist TEXT NOT NULL DEFAULT '[]',
			remark TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS proxy_listeners (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			listen_addr TEXT NOT NULL UNIQUE,
			tls_enabled INTEGER NOT NULL DEFAULT 0,
			tls_cert_pem TEXT NOT NULL DEFAULT '',
			tls_key_pem TEXT NOT NULL DEFAULT '',
			default_pool_id INTEGER NOT NULL DEFAULT 0,
			default_region TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			is_primary INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS blacklist_rules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			rule_type TEXT NOT NULL,
			pattern TEXT NOT NULL,
			remark TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			built_in INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL
		);`,
	}
	for _, s := range stmts {
		if _, err := r.db.Exec(s); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	// Idempotent column migrations for existing databases
	_, _ = r.db.Exec(`ALTER TABLE subscriptions ADD COLUMN proxy_mode TEXT NOT NULL DEFAULT 'direct'`)
	_, _ = r.db.Exec(`ALTER TABLE subscriptions ADD COLUMN proxy_url TEXT NOT NULL DEFAULT ''`)
	_, _ = r.db.Exec(`ALTER TABLE blacklist_rules ADD COLUMN built_in INTEGER NOT NULL DEFAULT 0`)
	_, _ = r.db.Exec(`ALTER TABLE node_pools ADD COLUMN target_probe_url TEXT NOT NULL DEFAULT ''`)
	_, _ = r.db.Exec(`ALTER TABLE node_pools ADD COLUMN target_probe_ua TEXT NOT NULL DEFAULT ''`)
	_, _ = r.db.Exec(`ALTER TABLE node_pools ADD COLUMN exclude_cf_blocked INTEGER NOT NULL DEFAULT 1`)

	// Seed immutable built-in private/SSRF CIDR rules if missing
	builtIns := []struct {
		ruleType string
		pattern  string
		remark   string
	}{
		{"ip_cidr", "127.0.0.0/8", "IPv4 Loopback (SSRF)"},
		{"ip_cidr", "10.0.0.0/8", "RFC1918 Private A (SSRF)"},
		{"ip_cidr", "172.16.0.0/12", "RFC1918 Private B (SSRF)"},
		{"ip_cidr", "192.168.0.0/16", "RFC1918 Private C (SSRF)"},
		{"ip_cidr", "169.254.0.0/16", "Link-Local / Cloud Metadata (SSRF)"},
		{"ip_cidr", "0.0.0.0/8", "Unspecified Network (SSRF)"},
		{"ip_cidr", "::1/128", "IPv6 Loopback (SSRF)"},
		{"ip_cidr", "fc00::/7", "IPv6 Unique Local (SSRF)"},
		{"ip_cidr", "fe80::/10", "IPv6 Link-Local (SSRF)"},
	}
	now := time.Now().UTC()
	for _, bi := range builtIns {
		var exists int
		_ = r.db.QueryRow(`SELECT COUNT(*) FROM blacklist_rules WHERE rule_type = ? AND pattern = ? AND built_in = 1`, bi.ruleType, bi.pattern).Scan(&exists)
		if exists == 0 {
			_, _ = r.db.Exec(`INSERT INTO blacklist_rules (rule_type, pattern, remark, enabled, built_in, created_at) VALUES (?, ?, ?, 1, 1, ?)`,
				bi.ruleType, bi.pattern, bi.remark, now)
		}
	}

	// Clean up any dangling subscription/node/pool references left from earlier deletions
	if tx, err := r.db.Begin(); err == nil {
		if err := pruneNodePoolRefsTx(context.Background(), tx); err == nil {
			_, _ = tx.Exec(`UPDATE proxy_accounts SET default_pool_id = 0, updated_at = ? WHERE default_pool_id != 0 AND default_pool_id NOT IN (SELECT id FROM node_pools)`, now)
			_, _ = tx.Exec(`UPDATE proxy_listeners SET default_pool_id = 0, updated_at = ? WHERE default_pool_id != 0 AND default_pool_id NOT IN (SELECT id FROM node_pools)`, now)
			_ = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
	}
	return nil
}

func (r *SQLiteRepo) enc(v string) (string, error) {
	if r.cipher == nil {
		return v, nil
	}
	return r.cipher.Encrypt(v)
}

func (r *SQLiteRepo) dec(v string) (string, error) {
	if r.cipher == nil {
		return v, nil
	}
	return r.cipher.Decrypt(v)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullTimeToPtr(nt sql.NullTime) *time.Time {
	if !nt.Valid {
		return nil
	}
	t := nt.Time
	return &t
}

func ptrToNullTime(t *time.Time) sql.NullTime {
	if t == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *t, Valid: true}
}

// --- Admin Users ---

func (r *SQLiteRepo) CountAdminUsers(ctx context.Context) (int, error) {
	var c int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users`).Scan(&c)
	return c, err
}

func (r *SQLiteRepo) CreateAdminUser(ctx context.Context, user *model.AdminUser) error {
	now := time.Now().UTC()
	user.CreatedAt = now
	user.UpdatedAt = now
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO admin_users (username, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		user.Username, user.PasswordHash, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	user.ID = id
	return nil
}

func (r *SQLiteRepo) GetAdminUserByUsername(ctx context.Context, username string) (*model.AdminUser, error) {
	u := &model.AdminUser{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, username, password_hash, created_at, updated_at FROM admin_users WHERE username = ?`,
		username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (r *SQLiteRepo) UpdateAdminPassword(ctx context.Context, id int64, passwordHash string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE admin_users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		passwordHash, time.Now().UTC(), id)
	return err
}

// --- System Settings ---

func (r *SQLiteRepo) GetSettings(ctx context.Context) (model.SystemSettings, error) {
	def := model.DefaultSystemSettings()
	var payload string
	err := r.db.QueryRowContext(ctx, `SELECT payload FROM system_settings WHERE id = 1`).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	if err := json.Unmarshal([]byte(payload), &def); err != nil {
		return def, err
	}
	return def, nil
}

func (r *SQLiteRepo) SaveSettings(ctx context.Context, s model.SystemSettings) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx,
		`INSERT INTO system_settings (id, payload, updated_at) VALUES (1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at`,
		string(b), time.Now().UTC())
	return err
}

// --- Subscriptions ---

func (r *SQLiteRepo) scanSubscription(scan func(dest ...any) error) (model.Subscription, error) {
	var s model.Subscription
	var enabled int
	var encURL, encProxyURL string
	var expireAt, lastSync sql.NullTime
	err := scan(
		&s.ID, &s.Name, &s.SourceType, &encURL, &s.ProxyMode, &encProxyURL, &s.AutoUpdateMinutes,
		&s.IncludeRegex, &s.ExcludeRegex, &enabled,
		&s.UploadBytes, &s.DownloadBytes, &s.TotalBytes, &expireAt,
		&s.NodeCount, &s.LastError, &lastSync, &s.CreatedAt, &s.UpdatedAt,
	)
	if err != nil {
		return s, err
	}
	if s.ProxyMode == "" {
		s.ProxyMode = "direct"
	}
	s.Enabled = enabled == 1
	s.ExpireAt = nullTimeToPtr(expireAt)
	s.LastSyncAt = nullTimeToPtr(lastSync)
	if s.URL, err = r.dec(encURL); err != nil {
		return s, err
	}
	s.ProxyURL, err = r.dec(encProxyURL)
	return s, err
}

func (r *SQLiteRepo) ListSubscriptions(ctx context.Context) ([]model.Subscription, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, source_type, url, proxy_mode, proxy_url, auto_update_minutes, include_regex, exclude_regex, enabled, upload_bytes, download_bytes, total_bytes, expire_at, node_count, last_error, last_sync_at, created_at, updated_at FROM subscriptions ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Subscription, 0)
	for rows.Next() {
		s, err := r.scanSubscription(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) GetSubscription(ctx context.Context, id int64) (*model.Subscription, error) {
	row := r.db.QueryRowContext(ctx, `SELECT id, name, source_type, url, proxy_mode, proxy_url, auto_update_minutes, include_regex, exclude_regex, enabled, upload_bytes, download_bytes, total_bytes, expire_at, node_count, last_error, last_sync_at, created_at, updated_at FROM subscriptions WHERE id = ?`, id)
	s, err := r.scanSubscription(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SQLiteRepo) CreateSubscription(ctx context.Context, sub *model.Subscription) error {
	now := time.Now().UTC()
	sub.CreatedAt = now
	sub.UpdatedAt = now
	if sub.ProxyMode == "" {
		sub.ProxyMode = "direct"
	}
	encURL, err := r.enc(sub.URL)
	if err != nil {
		return err
	}
	encProxyURL, err := r.enc(sub.ProxyURL)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO subscriptions (name, source_type, url, proxy_mode, proxy_url, auto_update_minutes, include_regex, exclude_regex, enabled, upload_bytes, download_bytes, total_bytes, expire_at, node_count, last_error, last_sync_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.Name, sub.SourceType, encURL, sub.ProxyMode, encProxyURL, sub.AutoUpdateMinutes, sub.IncludeRegex, sub.ExcludeRegex,
		boolToInt(sub.Enabled), sub.UploadBytes, sub.DownloadBytes, sub.TotalBytes,
		ptrToNullTime(sub.ExpireAt), sub.NodeCount, sub.LastError, ptrToNullTime(sub.LastSyncAt), now, now)
	if err != nil {
		return err
	}
	sub.ID, _ = res.LastInsertId()
	return nil
}

func (r *SQLiteRepo) UpdateSubscription(ctx context.Context, sub *model.Subscription) error {
	sub.UpdatedAt = time.Now().UTC()
	if sub.ProxyMode == "" {
		sub.ProxyMode = "direct"
	}
	encURL, err := r.enc(sub.URL)
	if err != nil {
		return err
	}
	encProxyURL, err := r.enc(sub.ProxyURL)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx,
		`UPDATE subscriptions SET name=?, source_type=?, url=?, proxy_mode=?, proxy_url=?, auto_update_minutes=?, include_regex=?, exclude_regex=?, enabled=?, upload_bytes=?, download_bytes=?, total_bytes=?, expire_at=?, node_count=?, last_error=?, last_sync_at=?, updated_at=? WHERE id=?`,
		sub.Name, sub.SourceType, encURL, sub.ProxyMode, encProxyURL, sub.AutoUpdateMinutes, sub.IncludeRegex, sub.ExcludeRegex,
		boolToInt(sub.Enabled), sub.UploadBytes, sub.DownloadBytes, sub.TotalBytes,
		ptrToNullTime(sub.ExpireAt), sub.NodeCount, sub.LastError, ptrToNullTime(sub.LastSyncAt), sub.UpdatedAt, sub.ID)
	return err
}

func (r *SQLiteRepo) DeleteSubscription(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
		return err
	}
	if err := pruneNodePoolRefsTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Nodes ---

func (r *SQLiteRepo) scanNode(scan func(dest ...any) error) (model.Node, error) {
	var n model.Node
	var enabled, alive int
	var encRaw string
	var lastProbe sql.NullTime
	err := scan(
		&n.ID, &n.SubscriptionID, &n.Fingerprint, &n.Name, &n.Protocol, &encRaw,
		&enabled, &n.ParsedRegion, &n.ProbedRegion, &n.ManualRegion,
		&n.ExitIP, &n.LatencyMs, &alive, &n.FailCount, &lastProbe,
		&n.TotalTxBytes, &n.TotalRxBytes, &n.CreatedAt, &n.UpdatedAt,
	)
	if err != nil {
		return n, err
	}
	n.Enabled = enabled == 1
	n.Alive = alive == 1
	n.LastProbeAt = nullTimeToPtr(lastProbe)
	n.RawConfig, err = r.dec(encRaw)
	return n, err
}

func (r *SQLiteRepo) ListNodes(ctx context.Context) ([]model.Node, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, subscription_id, fingerprint, name, protocol, raw_config, enabled, parsed_region, probed_region, manual_region, exit_ip, latency_ms, alive, fail_count, last_probe_at, total_tx_bytes, total_rx_bytes, created_at, updated_at FROM nodes ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Node, 0)
	for rows.Next() {
		n, err := r.scanNode(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) ListNodesBySubscription(ctx context.Context, subID int64) ([]model.Node, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, subscription_id, fingerprint, name, protocol, raw_config, enabled, parsed_region, probed_region, manual_region, exit_ip, latency_ms, alive, fail_count, last_probe_at, total_tx_bytes, total_rx_bytes, created_at, updated_at FROM nodes WHERE subscription_id = ? ORDER BY id ASC`, subID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Node, 0)
	for rows.Next() {
		n, err := r.scanNode(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) GetNode(ctx context.Context, id int64) (*model.Node, error) {
	row := r.db.QueryRowContext(ctx, `SELECT id, subscription_id, fingerprint, name, protocol, raw_config, enabled, parsed_region, probed_region, manual_region, exit_ip, latency_ms, alive, fail_count, last_probe_at, total_tx_bytes, total_rx_bytes, created_at, updated_at FROM nodes WHERE id = ?`, id)
	n, err := r.scanNode(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (r *SQLiteRepo) UpsertNode(ctx context.Context, node *model.Node) error {
	now := time.Now().UTC()
	encRaw, err := r.enc(node.RawConfig)
	if err != nil {
		return err
	}
	// Preserve enabled, manual_region, probed_region, exit_ip, latency_ms, alive, traffic on conflict
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO nodes (subscription_id, fingerprint, name, protocol, raw_config, enabled, parsed_region, probed_region, manual_region, exit_ip, latency_ms, alive, fail_count, last_probe_at, total_tx_bytes, total_rx_bytes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(subscription_id, fingerprint) DO UPDATE SET
			name = excluded.name,
			protocol = excluded.protocol,
			raw_config = excluded.raw_config,
			parsed_region = excluded.parsed_region,
			updated_at = excluded.updated_at`,
		node.SubscriptionID, node.Fingerprint, node.Name, node.Protocol, encRaw,
		boolToInt(node.Enabled), node.ParsedRegion, node.ProbedRegion, node.ManualRegion,
		node.ExitIP, node.LatencyMs, boolToInt(node.Alive), node.FailCount, ptrToNullTime(node.LastProbeAt),
		node.TotalTxBytes, node.TotalRxBytes, now, now)
	if err != nil {
		return err
	}
	return r.db.QueryRowContext(ctx,
		`SELECT id FROM nodes WHERE subscription_id = ? AND fingerprint = ?`,
		node.SubscriptionID, node.Fingerprint).Scan(&node.ID)
}

func (r *SQLiteRepo) UpdateNodeMeta(ctx context.Context, id int64, enabled bool, manualRegion string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE nodes SET enabled = ?, manual_region = ?, updated_at = ? WHERE id = ?`,
		boolToInt(enabled), strings.ToUpper(strings.TrimSpace(manualRegion)), time.Now().UTC(), id)
	return err
}

func (r *SQLiteRepo) UpdateNodeProbeResult(ctx context.Context, node *model.Node) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE nodes SET probed_region=?, exit_ip=?, latency_ms=?, alive=?, fail_count=?, last_probe_at=?, updated_at=? WHERE id=?`,
		node.ProbedRegion, node.ExitIP, node.LatencyMs, boolToInt(node.Alive), node.FailCount,
		ptrToNullTime(node.LastProbeAt), time.Now().UTC(), node.ID)
	return err
}

func (r *SQLiteRepo) AddNodeTraffic(ctx context.Context, nodeID int64, txBytes, rxBytes int64) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE nodes SET total_tx_bytes = total_tx_bytes + ?, total_rx_bytes = total_rx_bytes + ?, updated_at = ? WHERE id = ?`,
		txBytes, rxBytes, time.Now().UTC(), nodeID)
	return err
}

func (r *SQLiteRepo) DeleteNode(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
		return err
	}
	if err := pruneNodePoolRefsTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLiteRepo) DeleteNodesNotInFingerprints(ctx context.Context, subID int64, keep []string) (int64, error) {
	if len(keep) == 0 {
		res, err := r.db.ExecContext(ctx, `DELETE FROM nodes WHERE subscription_id = ?`, subID)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
	placeholders := make([]string, len(keep))
	args := make([]any, 0, len(keep)+1)
	args = append(args, subID)
	for i, fp := range keep {
		placeholders[i] = "?"
		args = append(args, fp)
	}
	q := fmt.Sprintf(`DELETE FROM nodes WHERE subscription_id = ? AND fingerprint NOT IN (%s)`, strings.Join(placeholders, ","))
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Node Pools ---

func (r *SQLiteRepo) ListNodePools(ctx context.Context) ([]model.NodePool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, description, subscription_ids, regions, node_ids, target_probe_url, target_probe_ua, exclude_cf_blocked, created_at, updated_at FROM node_pools ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.NodePool, 0)
	for rows.Next() {
		var p model.NodePool
		var subJSON, regJSON, nodeJSON string
		var excCF int
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &subJSON, &regJSON, &nodeJSON, &p.TargetProbeURL, &p.TargetProbeUA, &excCF, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.ExcludeCFBlocked = excCF == 1
		_ = json.Unmarshal([]byte(subJSON), &p.SubscriptionIDs)
		_ = json.Unmarshal([]byte(regJSON), &p.Regions)
		_ = json.Unmarshal([]byte(nodeJSON), &p.NodeIDs)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) GetNodePool(ctx context.Context, id int64) (*model.NodePool, error) {
	var p model.NodePool
	var subJSON, regJSON, nodeJSON string
	var excCF int
	err := r.db.QueryRowContext(ctx, `SELECT id, name, description, subscription_ids, regions, node_ids, target_probe_url, target_probe_ua, exclude_cf_blocked, created_at, updated_at FROM node_pools WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Description, &subJSON, &regJSON, &nodeJSON, &p.TargetProbeURL, &p.TargetProbeUA, &excCF, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.ExcludeCFBlocked = excCF == 1
	_ = json.Unmarshal([]byte(subJSON), &p.SubscriptionIDs)
	_ = json.Unmarshal([]byte(regJSON), &p.Regions)
	_ = json.Unmarshal([]byte(nodeJSON), &p.NodeIDs)
	return &p, nil
}

func (r *SQLiteRepo) CreateNodePool(ctx context.Context, pool *model.NodePool) error {
	now := time.Now().UTC()
	pool.CreatedAt = now
	pool.UpdatedAt = now
	subJSON, _ := json.Marshal(nonNilInt64s(pool.SubscriptionIDs))
	regJSON, _ := json.Marshal(nonNilStrings(pool.Regions))
	nodeJSON, _ := json.Marshal(nonNilInt64s(pool.NodeIDs))
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO node_pools (name, description, subscription_ids, regions, node_ids, target_probe_url, target_probe_ua, exclude_cf_blocked, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pool.Name, pool.Description, string(subJSON), string(regJSON), string(nodeJSON),
		strings.TrimSpace(pool.TargetProbeURL), strings.TrimSpace(pool.TargetProbeUA), boolToInt(pool.ExcludeCFBlocked), now, now)
	if err != nil {
		return err
	}
	pool.ID, _ = res.LastInsertId()
	return nil
}

func (r *SQLiteRepo) UpdateNodePool(ctx context.Context, pool *model.NodePool) error {
	pool.UpdatedAt = time.Now().UTC()
	subJSON, _ := json.Marshal(nonNilInt64s(pool.SubscriptionIDs))
	regJSON, _ := json.Marshal(nonNilStrings(pool.Regions))
	nodeJSON, _ := json.Marshal(nonNilInt64s(pool.NodeIDs))
	_, err := r.db.ExecContext(ctx,
		`UPDATE node_pools SET name=?, description=?, subscription_ids=?, regions=?, node_ids=?, target_probe_url=?, target_probe_ua=?, exclude_cf_blocked=?, updated_at=? WHERE id=?`,
		pool.Name, pool.Description, string(subJSON), string(regJSON), string(nodeJSON),
		strings.TrimSpace(pool.TargetProbeURL), strings.TrimSpace(pool.TargetProbeUA), boolToInt(pool.ExcludeCFBlocked), pool.UpdatedAt, pool.ID)
	return err
}

func (r *SQLiteRepo) DeleteNodePool(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM node_pools WHERE id = ?`, id); err != nil {
		return err
	}
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE proxy_accounts SET default_pool_id = 0, updated_at = ? WHERE default_pool_id = ?`, now, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE proxy_listeners SET default_pool_id = 0, updated_at = ? WHERE default_pool_id = ?`, now, id); err != nil {
		return err
	}
	return tx.Commit()
}

func pruneNodePoolRefsTx(ctx context.Context, tx *sql.Tx) error {
	validSubs := make(map[int64]struct{})
	subRows, err := tx.QueryContext(ctx, `SELECT id FROM subscriptions`)
	if err != nil {
		return err
	}
	for subRows.Next() {
		var sid int64
		if err := subRows.Scan(&sid); err != nil {
			_ = subRows.Close()
			return err
		}
		validSubs[sid] = struct{}{}
	}
	if err := subRows.Err(); err != nil {
		_ = subRows.Close()
		return err
	}
	_ = subRows.Close()

	validNodes := make(map[int64]struct{})
	nodeRows, err := tx.QueryContext(ctx, `SELECT id FROM nodes`)
	if err != nil {
		return err
	}
	for nodeRows.Next() {
		var nid int64
		if err := nodeRows.Scan(&nid); err != nil {
			_ = nodeRows.Close()
			return err
		}
		validNodes[nid] = struct{}{}
	}
	if err := nodeRows.Err(); err != nil {
		_ = nodeRows.Close()
		return err
	}
	_ = nodeRows.Close()

	type poolPatch struct {
		id      int64
		subJSON string
		nodJSON string
	}
	var patches []poolPatch

	poolRows, err := tx.QueryContext(ctx, `SELECT id, subscription_ids, node_ids FROM node_pools`)
	if err != nil {
		return err
	}
	for poolRows.Next() {
		var pid int64
		var subRaw, nodRaw string
		if err := poolRows.Scan(&pid, &subRaw, &nodRaw); err != nil {
			_ = poolRows.Close()
			return err
		}
		var subIDs, nodeIDs []int64
		_ = json.Unmarshal([]byte(subRaw), &subIDs)
		_ = json.Unmarshal([]byte(nodRaw), &nodeIDs)

		filteredSubs := make([]int64, 0, len(subIDs))
		for _, sid := range subIDs {
			if _, ok := validSubs[sid]; ok {
				filteredSubs = append(filteredSubs, sid)
			}
		}
		filteredNodes := make([]int64, 0, len(nodeIDs))
		for _, nid := range nodeIDs {
			if _, ok := validNodes[nid]; ok {
				filteredNodes = append(filteredNodes, nid)
			}
		}
		if len(filteredSubs) != len(subIDs) || len(filteredNodes) != len(nodeIDs) {
			sb, _ := json.Marshal(filteredSubs)
			nb, _ := json.Marshal(filteredNodes)
			patches = append(patches, poolPatch{
				id:      pid,
				subJSON: string(sb),
				nodJSON: string(nb),
			})
		}
	}
	if err := poolRows.Err(); err != nil {
		_ = poolRows.Close()
		return err
	}
	_ = poolRows.Close()

	now := time.Now().UTC()
	for _, p := range patches {
		if _, err := tx.ExecContext(ctx, `UPDATE node_pools SET subscription_ids = ?, node_ids = ?, updated_at = ? WHERE id = ?`,
			p.subJSON, p.nodJSON, now, p.id); err != nil {
			return err
		}
	}
	return nil
}

// --- Proxy Accounts ---

func (r *SQLiteRepo) scanProxyAccount(scan func(dest ...any) error) (model.ProxyAccount, error) {
	var a model.ProxyAccount
	var enabled int
	var encPass, wlJSON string
	var expireAt sql.NullTime
	err := scan(
		&a.ID, &a.Username, &encPass, &enabled, &expireAt,
		&a.TrafficLimitBytes, &a.TrafficUsedBytes, &a.MaxConcurrency,
		&a.DefaultPoolID, &wlJSON, &a.Remark, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return a, err
	}
	a.Enabled = enabled == 1
	a.ExpireAt = nullTimeToPtr(expireAt)
	_ = json.Unmarshal([]byte(wlJSON), &a.IPWhitelist)
	if a.IPWhitelist == nil {
		a.IPWhitelist = []string{}
	}
	a.Password, err = r.dec(encPass)
	return a, err
}

func (r *SQLiteRepo) ListProxyAccounts(ctx context.Context) ([]model.ProxyAccount, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, username, password, enabled, expire_at, traffic_limit_bytes, traffic_used_bytes, max_concurrency, default_pool_id, ip_whitelist, remark, created_at, updated_at FROM proxy_accounts ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ProxyAccount, 0)
	for rows.Next() {
		a, err := r.scanProxyAccount(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) GetProxyAccount(ctx context.Context, id int64) (*model.ProxyAccount, error) {
	row := r.db.QueryRowContext(ctx, `SELECT id, username, password, enabled, expire_at, traffic_limit_bytes, traffic_used_bytes, max_concurrency, default_pool_id, ip_whitelist, remark, created_at, updated_at FROM proxy_accounts WHERE id = ?`, id)
	a, err := r.scanProxyAccount(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *SQLiteRepo) GetProxyAccountByUsername(ctx context.Context, username string) (*model.ProxyAccount, error) {
	row := r.db.QueryRowContext(ctx, `SELECT id, username, password, enabled, expire_at, traffic_limit_bytes, traffic_used_bytes, max_concurrency, default_pool_id, ip_whitelist, remark, created_at, updated_at FROM proxy_accounts WHERE username = ?`, username)
	a, err := r.scanProxyAccount(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *SQLiteRepo) CreateProxyAccount(ctx context.Context, acc *model.ProxyAccount) error {
	now := time.Now().UTC()
	acc.CreatedAt = now
	acc.UpdatedAt = now
	encPass, err := r.enc(acc.Password)
	if err != nil {
		return err
	}
	wlJSON, _ := json.Marshal(nonNilStrings(acc.IPWhitelist))
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO proxy_accounts (username, password, enabled, expire_at, traffic_limit_bytes, traffic_used_bytes, max_concurrency, default_pool_id, ip_whitelist, remark, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		acc.Username, encPass, boolToInt(acc.Enabled), ptrToNullTime(acc.ExpireAt),
		acc.TrafficLimitBytes, acc.TrafficUsedBytes, acc.MaxConcurrency,
		acc.DefaultPoolID, string(wlJSON), acc.Remark, now, now)
	if err != nil {
		return err
	}
	acc.ID, _ = res.LastInsertId()
	return nil
}

func (r *SQLiteRepo) UpdateProxyAccount(ctx context.Context, acc *model.ProxyAccount) error {
	acc.UpdatedAt = time.Now().UTC()
	encPass, err := r.enc(acc.Password)
	if err != nil {
		return err
	}
	wlJSON, _ := json.Marshal(nonNilStrings(acc.IPWhitelist))
	_, err = r.db.ExecContext(ctx,
		`UPDATE proxy_accounts SET username=?, password=?, enabled=?, expire_at=?, traffic_limit_bytes=?, max_concurrency=?, default_pool_id=?, ip_whitelist=?, remark=?, updated_at=? WHERE id=?`,
		acc.Username, encPass, boolToInt(acc.Enabled), ptrToNullTime(acc.ExpireAt),
		acc.TrafficLimitBytes, acc.MaxConcurrency, acc.DefaultPoolID, string(wlJSON), acc.Remark, acc.UpdatedAt, acc.ID)
	return err
}

func (r *SQLiteRepo) AddAccountTraffic(ctx context.Context, accountID int64, deltaBytes int64) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE proxy_accounts SET traffic_used_bytes = traffic_used_bytes + ?, updated_at = ? WHERE id = ?`,
		deltaBytes, time.Now().UTC(), accountID)
	return err
}

func (r *SQLiteRepo) DeleteProxyAccount(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM proxy_accounts WHERE id = ?`, id)
	return err
}

// --- Proxy Listeners ---

func (r *SQLiteRepo) scanProxyListener(scan func(dest ...any) error) (model.ProxyListener, error) {
	var l model.ProxyListener
	var tlsEnabled, enabled, isPrimary int
	var encCert, encKey string
	err := scan(
		&l.ID, &l.Name, &l.ListenAddr, &tlsEnabled, &encCert, &encKey,
		&l.DefaultPoolID, &l.DefaultRegion, &enabled, &isPrimary, &l.CreatedAt, &l.UpdatedAt,
	)
	if err != nil {
		return l, err
	}
	l.TLSEnabled = tlsEnabled == 1
	l.Enabled = enabled == 1
	l.IsPrimary = isPrimary == 1
	if l.TLSCertPEM, err = r.dec(encCert); err != nil {
		return l, err
	}
	if l.TLSKeyPEM, err = r.dec(encKey); err != nil {
		return l, err
	}
	return l, nil
}

func (r *SQLiteRepo) ListProxyListeners(ctx context.Context) ([]model.ProxyListener, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, listen_addr, tls_enabled, tls_cert_pem, tls_key_pem, default_pool_id, default_region, enabled, is_primary, created_at, updated_at FROM proxy_listeners ORDER BY is_primary DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ProxyListener, 0)
	for rows.Next() {
		l, err := r.scanProxyListener(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) GetProxyListener(ctx context.Context, id int64) (*model.ProxyListener, error) {
	row := r.db.QueryRowContext(ctx, `SELECT id, name, listen_addr, tls_enabled, tls_cert_pem, tls_key_pem, default_pool_id, default_region, enabled, is_primary, created_at, updated_at FROM proxy_listeners WHERE id = ?`, id)
	l, err := r.scanProxyListener(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (r *SQLiteRepo) CreateProxyListener(ctx context.Context, l *model.ProxyListener) error {
	now := time.Now().UTC()
	l.CreatedAt = now
	l.UpdatedAt = now
	encCert, err := r.enc(l.TLSCertPEM)
	if err != nil {
		return err
	}
	encKey, err := r.enc(l.TLSKeyPEM)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO proxy_listeners (name, listen_addr, tls_enabled, tls_cert_pem, tls_key_pem, default_pool_id, default_region, enabled, is_primary, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.Name, l.ListenAddr, boolToInt(l.TLSEnabled), encCert, encKey,
		l.DefaultPoolID, strings.ToUpper(strings.TrimSpace(l.DefaultRegion)),
		boolToInt(l.Enabled), boolToInt(l.IsPrimary), now, now)
	if err != nil {
		return err
	}
	l.ID, _ = res.LastInsertId()
	return nil
}

func (r *SQLiteRepo) UpdateProxyListener(ctx context.Context, l *model.ProxyListener) error {
	l.UpdatedAt = time.Now().UTC()
	encCert, err := r.enc(l.TLSCertPEM)
	if err != nil {
		return err
	}
	encKey, err := r.enc(l.TLSKeyPEM)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx,
		`UPDATE proxy_listeners SET name=?, listen_addr=?, tls_enabled=?, tls_cert_pem=?, tls_key_pem=?, default_pool_id=?, default_region=?, enabled=?, is_primary=?, updated_at=? WHERE id=?`,
		l.Name, l.ListenAddr, boolToInt(l.TLSEnabled), encCert, encKey,
		l.DefaultPoolID, strings.ToUpper(strings.TrimSpace(l.DefaultRegion)),
		boolToInt(l.Enabled), boolToInt(l.IsPrimary), l.UpdatedAt, l.ID)
	return err
}

func (r *SQLiteRepo) DeleteProxyListener(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM proxy_listeners WHERE id = ?`, id)
	return err
}

// --- Blacklist Rules ---

func (r *SQLiteRepo) ListBlacklistRules(ctx context.Context) ([]model.BlacklistRule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, rule_type, pattern, remark, enabled, built_in, created_at FROM blacklist_rules ORDER BY built_in DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.BlacklistRule, 0)
	for rows.Next() {
		var b model.BlacklistRule
		var enabled, builtIn int
		if err := rows.Scan(&b.ID, &b.RuleType, &b.Pattern, &b.Remark, &enabled, &builtIn, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.Enabled = enabled == 1
		b.BuiltIn = builtIn == 1
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *SQLiteRepo) CreateBlacklistRule(ctx context.Context, rule *model.BlacklistRule) error {
	rule.CreatedAt = time.Now().UTC()
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO blacklist_rules (rule_type, pattern, remark, enabled, built_in, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		rule.RuleType, strings.TrimSpace(rule.Pattern), rule.Remark, boolToInt(rule.Enabled), boolToInt(rule.BuiltIn), rule.CreatedAt)
	if err != nil {
		return err
	}
	rule.ID, _ = res.LastInsertId()
	return nil
}

func (r *SQLiteRepo) UpdateBlacklistRule(ctx context.Context, rule *model.BlacklistRule) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE blacklist_rules SET rule_type=?, pattern=?, remark=?, enabled=? WHERE id=? AND built_in = 0`,
		rule.RuleType, strings.TrimSpace(rule.Pattern), rule.Remark, boolToInt(rule.Enabled), rule.ID)
	return err
}

func (r *SQLiteRepo) DeleteBlacklistRule(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM blacklist_rules WHERE id = ? AND built_in = 0`, id)
	return err
}

func nonNilInt64s(in []int64) []int64 {
	if in == nil {
		return []int64{}
	}
	return in
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
