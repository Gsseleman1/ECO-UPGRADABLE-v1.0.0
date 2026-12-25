package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func u34Percentile(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func u34ReplaceDBName(dsn, newDB string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	u.Path = "/" + newDB
	return u.String(), nil
}

type schemaParityStats struct {
	Rows        int64
	ContentHash string
	Indexes     int
	Constraints int
	Sequences   int
	SeqValues   map[string]int64
	RLSPolicies int
}

func u34CollectParity(ctx context.Context, pool *pgxpool.Pool, schema string) (schemaParityStats, error) {
	var st schemaParityStats
	st.SeqValues = make(map[string]int64)
	h := sha256.New()

	tables := []struct {
		name  string
		query string
	}{
		{"profiles", fmt.Sprintf("SELECT id::text, handle, display_name, coin_balance::text FROM %s.profiles ORDER BY id", schema)},
		{"feed_posts", fmt.Sprintf("SELECT id::text, author_id::text, caption, likes_count::text FROM %s.feed_posts ORDER BY id", schema)},
		{"direct_messages", fmt.Sprintf("SELECT id::text, sender_id::text, recipient_id::text, body FROM %s.direct_messages ORDER BY id", schema)},
		{"pop_coin_ledger", fmt.Sprintf("SELECT id::text, user_id::text, idempotency_key, delta_coins::text, reason FROM %s.pop_coin_ledger ORDER BY id", schema)},
	}
	for _, tbl := range tables {
		rows, err := pool.Query(ctx, tbl.query)
		if err != nil {
			return st, fmt.Errorf("query %s: %w", tbl.name, err)
		}
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				rows.Close()
				return st, err
			}
			st.Rows++
			for _, v := range vals {
				_, _ = fmt.Fprintf(h, "%v|", v)
			}
			_, _ = h.Write([]byte("\n"))
		}
		rows.Close()
	}
	st.ContentHash = hex.EncodeToString(h.Sum(nil))

	_ = pool.QueryRow(ctx, "SELECT count(*) FROM pg_indexes WHERE schemaname = $1", schema).Scan(&st.Indexes)
	_ = pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_constraint c
		JOIN pg_namespace n ON n.oid = c.connamespace
		WHERE n.nspname = $1
	`, schema).Scan(&st.Constraints)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM pg_policies WHERE schemaname = $1", schema).Scan(&st.RLSPolicies)

	seqRows, err := pool.Query(ctx, "SELECT sequencename, COALESCE(last_value, 0) FROM pg_sequences WHERE schemaname = $1 ORDER BY sequencename", schema)
	if err != nil {
		return st, fmt.Errorf("query pg_sequences: %w", err)
	}
	for seqRows.Next() {
		var name string
		var lv int64
		if err := seqRows.Scan(&name, &lv); err == nil {
			st.Sequences++
			st.SeqValues[name] = lv
		}
	}
	seqRows.Close()
	return st, nil
}

func TestUpgrade34_ScaledBackupRestoreAndReconciliation(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	pgDumpBin, err := exec.LookPath("pg_dump")
	if err != nil {
		t.Skip("pg_dump not found in PATH")
	}
	psqlBin, err := exec.LookPath("psql")
	if err != nil {
		t.Skip("psql not found in PATH")
	}

	ctx := context.Background()
	srcPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect source DB: %v", err)
	}
	defer srcPool.Close()

	suffix := time.Now().UnixNano()
	schema := fmt.Sprintf("u34_popapp_qual_%d", suffix)
	scratchDB := fmt.Sprintf("u34_restore_%d", suffix)

	_, err = srcPool.Exec(ctx, fmt.Sprintf(`
		CREATE SCHEMA %s;
		CREATE TABLE %s.profiles (
			id BIGSERIAL PRIMARY KEY,
			handle TEXT NOT NULL UNIQUE,
			display_name TEXT NOT NULL,
			coin_balance BIGINT NOT NULL DEFAULT 1000 CHECK (coin_balance >= 0),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE TABLE %s.feed_posts (
			id BIGSERIAL PRIMARY KEY,
			author_id BIGINT NOT NULL REFERENCES %s.profiles(id) ON DELETE CASCADE,
			caption TEXT NOT NULL,
			likes_count INT NOT NULL DEFAULT 0 CHECK (likes_count >= 0),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX idx_u34_posts_author ON %s.feed_posts(author_id, created_at DESC);

		CREATE TABLE %s.direct_messages (
			id BIGSERIAL PRIMARY KEY,
			sender_id BIGINT NOT NULL REFERENCES %s.profiles(id) ON DELETE CASCADE,
			recipient_id BIGINT NOT NULL REFERENCES %s.profiles(id) ON DELETE CASCADE,
			body TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX idx_u34_dm_pair ON %s.direct_messages(sender_id, recipient_id, created_at DESC);

		CREATE TABLE %s.pop_coin_ledger (
			id BIGSERIAL PRIMARY KEY,
			user_id BIGINT NOT NULL REFERENCES %s.profiles(id) ON DELETE CASCADE,
			idempotency_key TEXT NOT NULL UNIQUE,
			delta_coins BIGINT NOT NULL,
			reason TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX idx_u34_ledger_user ON %s.pop_coin_ledger(user_id, created_at DESC);

		ALTER TABLE %s.profiles ENABLE ROW LEVEL SECURITY;
		ALTER TABLE %s.feed_posts ENABLE ROW LEVEL SECURITY;
		ALTER TABLE %s.direct_messages ENABLE ROW LEVEL SECURITY;
		ALTER TABLE %s.pop_coin_ledger ENABLE ROW LEVEL SECURITY;

		CREATE POLICY u34_profiles_read ON %s.profiles FOR SELECT USING (true);
		CREATE POLICY u34_posts_read ON %s.feed_posts FOR SELECT USING (true);
		CREATE POLICY u34_dm_participants ON %s.direct_messages FOR SELECT USING (
			sender_id::text = current_setting('popdeploy.user_id', true)
			OR recipient_id::text = current_setting('popdeploy.user_id', true)
		);
		CREATE POLICY u34_ledger_owner ON %s.pop_coin_ledger FOR SELECT USING (
			user_id::text = current_setting('popdeploy.user_id', true)
		);
	`, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema, schema))
	if err != nil {
		t.Fatalf("create qualification schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = srcPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		_, _ = srcPool.Exec(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", scratchDB))
	})

	// Bulk-insert 10,500 rows via pgx.CopyFrom (500 profiles, 4,000 posts, 4,000 DMs, 2,000 ledger entries)
	profileRows := make([][]any, 500)
	for i := 0; i < 500; i++ {
		profileRows[i] = []any{fmt.Sprintf("popuser_%04d", i+1), fmt.Sprintf("PopApp User %04d", i+1), int64(1000 + (i % 500))}
	}
	if _, err := srcPool.CopyFrom(ctx, pgx.Identifier{schema, "profiles"}, []string{"handle", "display_name", "coin_balance"}, pgx.CopyFromRows(profileRows)); err != nil {
		t.Fatalf("copy profiles: %v", err)
	}

	postRows := make([][]any, 4000)
	for i := 0; i < 4000; i++ {
		postRows[i] = []any{int64((i % 500) + 1), fmt.Sprintf("Karibu Dar es Salaam post #%d — PopApp synthetic feed payload", i+1), i % 250}
	}
	if _, err := srcPool.CopyFrom(ctx, pgx.Identifier{schema, "feed_posts"}, []string{"author_id", "caption", "likes_count"}, pgx.CopyFromRows(postRows)); err != nil {
		t.Fatalf("copy feed_posts: %v", err)
	}

	dmRows := make([][]any, 4000)
	for i := 0; i < 4000; i++ {
		sID := int64((i % 500) + 1)
		rID := int64(((i + 7) % 500) + 1)
		dmRows[i] = []any{sID, rID, fmt.Sprintf("Private DM #%d between %d and %d", i+1, sID, rID)}
	}
	if _, err := srcPool.CopyFrom(ctx, pgx.Identifier{schema, "direct_messages"}, []string{"sender_id", "recipient_id", "body"}, pgx.CopyFromRows(dmRows)); err != nil {
		t.Fatalf("copy direct_messages: %v", err)
	}

	ledgerRows := make([][]any, 2000)
	for i := 0; i < 2000; i++ {
		ledgerRows[i] = []any{int64((i % 500) + 1), fmt.Sprintf("idem_seed_%05d", i+1), int64(50), "sandbox_topup"}
	}
	if _, err := srcPool.CopyFrom(ctx, pgx.Identifier{schema, "pop_coin_ledger"}, []string{"user_id", "idempotency_key", "delta_coins", "reason"}, pgx.CopyFromRows(ledgerRows)); err != nil {
		t.Fatalf("copy pop_coin_ledger: %v", err)
	}

	srcStats, err := u34CollectParity(ctx, srcPool, schema)
	if err != nil {
		t.Fatalf("collect source parity: %v", err)
	}
	if srcStats.Rows != 10500 {
		t.Fatalf("expected 10500 source rows, got %d", srcStats.Rows)
	}

	// Real timed pg_dump of the qualification schema
	dumpPath := filepath.Join(t.TempDir(), "u34_popapp_qual.sql")
	dumpStart := time.Now()
	dumpCmd := exec.CommandContext(ctx, pgDumpBin, "--dbname", dsn, "--schema", schema, "--no-owner", "--no-privileges", "-f", dumpPath)
	if out, err := dumpCmd.CombinedOutput(); err != nil {
		t.Fatalf("pg_dump failed: %v\n%s", err, string(out))
	}
	backupDurationMs := time.Since(dumpStart).Milliseconds()

	dumpBytes, err := os.ReadFile(dumpPath)
	if err != nil {
		t.Fatalf("read dump file: %v", err)
	}
	artifactHash := sha256.Sum256(dumpBytes)
	artifactSHA256 := hex.EncodeToString(artifactHash[:])

	// Create fresh scratch DB & timed psql restore
	if _, err := srcPool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", scratchDB)); err != nil {
		t.Fatalf("CREATE DATABASE %s: %v", scratchDB, err)
	}
	scratchDSN, err := u34ReplaceDBName(dsn, scratchDB)
	if err != nil {
		t.Fatalf("replace db name: %v", err)
	}

	restoreStart := time.Now()
	restoreCmd := exec.CommandContext(ctx, psqlBin, scratchDSN, "-v", "ON_ERROR_STOP=1", "-f", dumpPath)
	if out, err := restoreCmd.CombinedOutput(); err != nil {
		t.Fatalf("psql restore failed: %v\n%s", err, string(out))
	}
	restoreRTOMs := time.Since(restoreStart).Milliseconds()

	dstPool, err := pgxpool.New(ctx, scratchDSN)
	if err != nil {
		t.Fatalf("connect scratch DB: %v", err)
	}
	defer dstPool.Close()

	dstStats, err := u34CollectParity(ctx, dstPool, schema)
	if err != nil {
		t.Fatalf("collect scratch parity: %v", err)
	}

	// Verify 100% parity across rows, SHA-256 content digest, indexes, constraints, sequences, and RLS policies
	if dstStats.Rows != srcStats.Rows || dstStats.ContentHash != srcStats.ContentHash {
		t.Fatalf("row/hash mismatch: src=(%d,%s) dst=(%d,%s)", srcStats.Rows, srcStats.ContentHash, dstStats.Rows, dstStats.ContentHash)
	}
	if dstStats.Indexes != srcStats.Indexes || dstStats.Constraints != srcStats.Constraints || dstStats.RLSPolicies != srcStats.RLSPolicies || dstStats.Sequences != srcStats.Sequences {
		t.Fatalf("schema object mismatch: src=%+v dst=%+v", srcStats, dstStats)
	}
	for seqName, srcLV := range srcStats.SeqValues {
		if dstLV := dstStats.SeqValues[seqName]; dstLV != srcLV {
			t.Fatalf("sequence %s last_value mismatch: src=%d dst=%d", seqName, srcLV, dstLV)
		}
	}

	// Simulate 50 post-cutover writes on source (25 feed_posts + 25 pop_coin_ledger), then run deterministic delta reconciliation
	type deltaPost struct {
		id         int64
		authorID   int64
		caption    string
		likesCount int
	}
	type deltaLedger struct {
		id       int64
		userID   int64
		idemKey  string
		delta    int64
		reason   string
	}
	var postCutoverPosts []deltaPost
	var postCutoverLedger []deltaLedger
	for i := 0; i < 25; i++ {
		var pID int64
		authorID := int64((i % 500) + 1)
		caption := fmt.Sprintf("Post-cutover write #%d", i+1)
		if err := srcPool.QueryRow(ctx, fmt.Sprintf("INSERT INTO %s.feed_posts (author_id, caption, likes_count) VALUES ($1,$2,$3) RETURNING id", schema),
			authorID, caption, i).Scan(&pID); err != nil {
			t.Fatalf("post-cutover post insert: %v", err)
		}
		postCutoverPosts = append(postCutoverPosts, deltaPost{pID, authorID, caption, i})

		var lID int64
		idem := fmt.Sprintf("idem_post_cutover_%03d", i+1)
		if err := srcPool.QueryRow(ctx, fmt.Sprintf("INSERT INTO %s.pop_coin_ledger (user_id, idempotency_key, delta_coins, reason) VALUES ($1,$2,$3,$4) RETURNING id", schema),
			authorID, idem, int64(25), "post_cutover_purchase").Scan(&lID); err != nil {
			t.Fatalf("post-cutover ledger insert: %v", err)
		}
		postCutoverLedger = append(postCutoverLedger, deltaLedger{lID, authorID, idem, 25, "post_cutover_purchase"})
	}

	// Deterministic idempotent reconciliation replay onto restored scratch DB (replayed TWICE to prove 0 duplicates!)
	reconStart := time.Now()
	for pass := 0; pass < 2; pass++ {
		for _, p := range postCutoverPosts {
			if _, err := dstPool.Exec(ctx, fmt.Sprintf("INSERT INTO %s.feed_posts (id, author_id, caption, likes_count) VALUES ($1,$2,$3,$4) ON CONFLICT (id) DO NOTHING", schema),
				p.id, p.authorID, p.caption, p.likesCount); err != nil {
				t.Fatalf("reconcile post %d: %v", p.id, err)
			}
		}
		for _, l := range postCutoverLedger {
			if _, err := dstPool.Exec(ctx, fmt.Sprintf("INSERT INTO %s.pop_coin_ledger (id, user_id, idempotency_key, delta_coins, reason) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING", schema),
				l.id, l.userID, l.idemKey, l.delta, l.reason); err != nil {
				t.Fatalf("reconcile ledger %s: %v", l.idemKey, err)
			}
		}
	}
	_, _ = dstPool.Exec(ctx, fmt.Sprintf("SELECT setval('%s.feed_posts_id_seq', (SELECT MAX(id) FROM %s.feed_posts))", schema, schema))
	_, _ = dstPool.Exec(ctx, fmt.Sprintf("SELECT setval('%s.pop_coin_ledger_id_seq', (SELECT MAX(id) FROM %s.pop_coin_ledger))", schema, schema))
	reconMs := time.Since(reconStart).Milliseconds()

	srcAfter, err := u34CollectParity(ctx, srcPool, schema)
	if err != nil {
		t.Fatalf("srcAfter parity: %v", err)
	}
	dstAfter, err := u34CollectParity(ctx, dstPool, schema)
	if err != nil {
		t.Fatalf("dstAfter parity: %v", err)
	}
	if srcAfter.Rows != 10550 || dstAfter.Rows != 10550 || srcAfter.ContentHash != dstAfter.ContentHash {
		t.Fatalf("post-reconciliation parity mismatch: src=(%d,%s) dst=(%d,%s)", srcAfter.Rows, srcAfter.ContentHash, dstAfter.Rows, dstAfter.ContentHash)
	}

	t.Logf("[UPGRADE34_BACKUP_METRIC] rows=%d post_recon_rows=%d dataset_bytes=%d backup_ms=%d restore_rto_ms=%d recon_ms=%d indexes=%d constraints=%d sequences=%d rls_policies=%d artifact_sha256=%s parity_sha256=%s",
		srcStats.Rows, dstAfter.Rows, len(dumpBytes), backupDurationMs, restoreRTOMs, reconMs,
		dstStats.Indexes, dstStats.Constraints, dstStats.Sequences, dstStats.RLSPolicies,
		artifactSHA256, dstAfter.ContentHash)
}

func TestUpgrade34_PopAppLoadAndIdempotentSandboxLedger(t *testing.T) {
	srv, _, dsn := setupU29Server(t)
	ctx := context.Background()

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	poolCfg.MaxConns = 25
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("connect pool: %v", err)
	}
	defer pool.Close()

	schema := fmt.Sprintf("u34_load_%d", time.Now().UnixNano())
	_, err = pool.Exec(ctx, fmt.Sprintf(`
		CREATE SCHEMA %s;
		CREATE TABLE %s.wallets (
			user_id INT PRIMARY KEY,
			balance_coins BIGINT NOT NULL CHECK (balance_coins >= 0)
		);
		CREATE TABLE %s.ledger (
			id BIGSERIAL PRIMARY KEY,
			user_id INT NOT NULL REFERENCES %s.wallets(user_id),
			idempotency_key TEXT NOT NULL UNIQUE,
			delta_coins BIGINT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`, schema, schema, schema, schema))
	if err != nil {
		t.Fatalf("create load schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
	})

	// Seed 100 synthetic PopApp users with 1000 POP Coins each (and matching initial ledger entries)
	const totalUsers = 100
	const initialBalance int64 = 1000
	for u := 1; u <= totalUsers; u++ {
		_, err := pool.Exec(ctx, fmt.Sprintf("INSERT INTO %s.wallets (user_id, balance_coins) VALUES ($1, $2)", schema), u, initialBalance)
		if err != nil {
			t.Fatalf("seed wallet %d: %v", u, err)
		}
		_, err = pool.Exec(ctx, fmt.Sprintf("INSERT INTO %s.ledger (user_id, idempotency_key, delta_coins) VALUES ($1, $2, $3)", schema),
			u, fmt.Sprintf("init_user_%d", u), initialBalance)
		if err != nil {
			t.Fatalf("seed ledger %d: %v", u, err)
		}
	}

	httpClient := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        128,
			MaxIdleConnsPerHost: 128,
		},
	}

	var totalOps int64
	var total5xx atomic.Int64
	var allLatencies []int64
	var mu sync.Mutex

	tiers := []int{10, 50, 100}
	for _, concurrency := range tiers {
		tierStart := time.Now()
		var tierLatencies []int64
		var tierMu sync.Mutex
		var wg sync.WaitGroup

		for vu := 0; vu < concurrency; vu++ {
			wg.Add(1)
			go func(vuIdx int) {
				defer wg.Done()
				userID := (vuIdx % totalUsers) + 1
				var localLats []int64

				// 1. Live HTTP read against Go control plane (/api/v1/platform/evidence)
				hStart := time.Now()
				resp, err := httpClient.Get(srv.URL + "/api/v1/platform/evidence")
				if err != nil {
					total5xx.Add(1)
				} else {
					if resp.StatusCode >= 500 {
						total5xx.Add(1)
					}
					resp.Body.Close()
				}
				localLats = append(localLats, time.Since(hStart).Milliseconds())

				// 2. Atomic sandbox POP Coin purchase (-25 coins) with balance guard
				pStart := time.Now()
				tx, err := pool.Begin(ctx)
				if err == nil {
					purchaseKey := fmt.Sprintf("tier%d_purchase_vu%d", concurrency, vuIdx)
					tag, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s.ledger (user_id, idempotency_key, delta_coins) VALUES ($1,$2,$3) ON CONFLICT (idempotency_key) DO NOTHING", schema),
						userID, purchaseKey, int64(-25))
					if err == nil && tag.RowsAffected() == 1 {
						uTag, err := tx.Exec(ctx, fmt.Sprintf("UPDATE %s.wallets SET balance_coins = balance_coins - 25 WHERE user_id = $1 AND balance_coins >= 25", schema), userID)
						if err == nil && uTag.RowsAffected() == 1 {
							_ = tx.Commit(ctx)
						} else {
							_ = tx.Rollback(ctx)
						}
					} else {
						_ = tx.Rollback(ctx)
					}
				}
				localLats = append(localLats, time.Since(pStart).Milliseconds())

				// 3. Duplicate sandbox webhook redelivery (+50 coins delivered TWICE with same idempotency_key -> must credit ONCE)
				webhookKey := fmt.Sprintf("tier%d_webhook_vu%d", concurrency, vuIdx)
				for delivery := 0; delivery < 2; delivery++ {
					wStart := time.Now()
					tx, err := pool.Begin(ctx)
					if err == nil {
						tag, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s.ledger (user_id, idempotency_key, delta_coins) VALUES ($1,$2,$3) ON CONFLICT (idempotency_key) DO NOTHING", schema),
							userID, webhookKey, int64(50))
						if err == nil && tag.RowsAffected() == 1 {
							if _, err := tx.Exec(ctx, fmt.Sprintf("UPDATE %s.wallets SET balance_coins = balance_coins + 50 WHERE user_id = $1", schema), userID); err == nil {
								_ = tx.Commit(ctx)
							} else {
								_ = tx.Rollback(ctx)
							}
						} else {
							_ = tx.Rollback(ctx)
						}
					}
					localLats = append(localLats, time.Since(wStart).Milliseconds())
				}

				tierMu.Lock()
				tierLatencies = append(tierLatencies, localLats...)
				tierMu.Unlock()
			}(vu)
		}
		wg.Wait()
		tierMs := time.Since(tierStart).Milliseconds()
		if tierMs == 0 {
			tierMs = 1
		}
		sort.Slice(tierLatencies, func(i, j int) bool { return tierLatencies[i] < tierLatencies[j] })
		opsCount := int64(len(tierLatencies))
		totalOps += opsCount
		mu.Lock()
		allLatencies = append(allLatencies, tierLatencies...)
		mu.Unlock()

		t.Logf("[UPGRADE34_LOAD_TIER] concurrency=%d ops=%d wall_ms=%d ops_per_sec=%.1f p50_ms=%d p95_ms=%d p99_ms=%d",
			concurrency, opsCount, tierMs, float64(opsCount)*1000.0/float64(tierMs),
			u34Percentile(tierLatencies, 0.50), u34Percentile(tierLatencies, 0.95), u34Percentile(tierLatencies, 0.99))
	}

	if total5xx.Load() != 0 {
		t.Fatalf("expected 0 5xx errors across 10/50/100 concurrency tiers, got %d", total5xx.Load())
	}

	// Verify 0 negative balances, 0 duplicate webhook credits, and exact SUM(ledger) == SUM(wallets)
	var negBalances int
	_ = pool.QueryRow(ctx, fmt.Sprintf("SELECT count(*) FROM %s.wallets WHERE balance_coins < 0", schema)).Scan(&negBalances)
	if negBalances != 0 {
		t.Fatalf("detected %d negative wallet balances", negBalances)
	}

	var sumWallets, sumLedger int64
	_ = pool.QueryRow(ctx, fmt.Sprintf("SELECT COALESCE(SUM(balance_coins),0) FROM %s.wallets", schema)).Scan(&sumWallets)
	_ = pool.QueryRow(ctx, fmt.Sprintf("SELECT COALESCE(SUM(delta_coins),0) FROM %s.ledger", schema)).Scan(&sumLedger)
	if sumWallets != sumLedger {
		t.Fatalf("ledger/wallet reconciliation mismatch: wallets=%d ledger=%d", sumWallets, sumLedger)
	}

	// Exact expected total: 100*1000 init + (10+50+100)*(-25 + 50) = 100000 + 160*25 = 104000
	expectedTotal := int64(totalUsers)*initialBalance + int64(10+50+100)*25
	if sumWallets != expectedTotal {
		t.Fatalf("expected exact wallet total %d (proving 0 duplicate webhook credits), got %d", expectedTotal, sumWallets)
	}

	sort.Slice(allLatencies, func(i, j int) bool { return allLatencies[i] < allLatencies[j] })
	t.Logf("[UPGRADE34_LOAD_SUMMARY] total_ops=%d p50_ms=%d p95_ms=%d p99_ms=%d sum_wallets=%d sum_ledger=%d errors_5xx=%d",
		totalOps, u34Percentile(allLatencies, 0.50), u34Percentile(allLatencies, 0.95), u34Percentile(allLatencies, 0.99),
		sumWallets, sumLedger, total5xx.Load())
}
