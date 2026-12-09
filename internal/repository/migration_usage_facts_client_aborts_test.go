package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

var clientAbortFactTables = []string{usageFactsFineTable, usageFactsDailyTable, usageFactsLocalTable}

func columnPresent(t *testing.T, db *DB, table, column string) bool {
	t.Helper()
	var n int
	if err := db.SQL.QueryRow(`SELECT COUNT(1) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func maxMigrationVersion(t *testing.T, db *DB) int {
	t.Helper()
	var v int
	if err := db.SQL.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func schemaFingerprint(t *testing.T, db *DB) string {
	t.Helper()
	rows, err := db.SQL.Query(`SELECT type, name, sql FROM sqlite_master ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var typ, name string
		var ddl sql.NullString
		if err := rows.Scan(&typ, &name, &ddl); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s|%s|%s\n", typ, name, ddl.String)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// openForkProductionState builds the fork's v0.4.18 production schema: migrations 1-71, then the
// fork's own migration 072 (client_aborts) recorded as version 72, with a few rows.
func openForkProductionState(t *testing.T, name string) *DB {
	t.Helper()
	ctx := context.Background()
	db, err := Open(ctx, "file:"+name+"?mode=memory&cache=shared", withMigrationsUntil(71))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, table := range clientAbortFactTables {
		if _, err := db.SQL.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN client_aborts INTEGER NOT NULL DEFAULT 0`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.SQL.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES (72, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.ExecContext(ctx, `INSERT INTO cpa_instances
		(id, name, base_url, usage_addr, management_key_ciphertext, management_key_nonce, status, created_at, updated_at)
		VALUES ('default', 'Default', 'http://127.0.0.1:8317', '', x'00', x'00', 'unknown', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	bucket := int64(1700006400000)
	if _, err := db.SQL.ExecContext(ctx, `
		INSERT INTO usage_events (
			instance_id, event_key, api_group_key, provider, auth_type, endpoint, model, model_alias, auth_index,
			generate, failed, fail_status_code, latency_ms, input_tokens, output_tokens, total_tokens,
			client_agent, client_prefix, timestamp_ms, created_at_ms, pricing_status
		) VALUES
			('default', 'p1', 'hmac:k1', 'codex', 'oauth', 'POST /v1/responses', 'gpt-5', '', 'a1', 1, 1, 499, 1000, 10, 0, 10, 'codex-cli', 'codex/1.0', ?, 0, 'unpriced'),
			('default', 'p2', 'hmac:k1', 'codex', 'oauth', 'POST /v1/responses', 'gpt-5', '', 'a1', 1, 0, 0, 2000, 100, 600, 700, 'codex-cli', 'codex/1.0', ?, 0, 'unpriced')`,
		bucket+1000, bucket+2000); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{usageFactsFineTable, usageFactsDailyTable} {
		if _, err := db.SQL.ExecContext(ctx, `
			INSERT INTO `+table+` (instance_id, bucket_start_ms, api_group_key, model, model_alias, auth_index, provider, auth_type,
				requests, failures, client_aborts)
			VALUES ('default', ?, 'hmac:k1', 'gpt-5', '', 'a1', 'codex', 'oauth', 2, 1, 1)`, bucket); err != nil {
			t.Fatalf("seed %s: %v", table, err)
		}
	}
	if _, err := db.SQL.ExecContext(ctx, `
		INSERT INTO `+usageFactsLocalTable+` (instance_id, zone, day_wall_ms, api_group_key, model, model_alias, auth_index, provider, auth_type,
			requests, failures, client_aborts)
		VALUES ('default', 'UTC', ?, 'hmac:k1', 'gpt-5', '', 'a1', 'codex', 'oauth', 2, 1, 1)`, bucket); err != nil {
		t.Fatalf("seed %s: %v", usageFactsLocalTable, err)
	}
	return db
}

func TestMigration082AddsClientAbortsOnFreshDatabase(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "file:mig082_fresh?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range clientAbortFactTables {
		if !columnPresent(t, db, table, "client_aborts") {
			t.Fatalf("%s lacks client_aborts on a fresh database", table)
		}
	}
	var n int
	if err := db.SQL.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = 82`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("version 82 recorded = %d err=%v", n, err)
	}
}

func TestMigration082KeepsClientAbortsOnProductionStateAfterPreStep(t *testing.T) {
	ctx := context.Background()
	db := openForkProductionState(t, "mig082_prod_prestep")
	if _, err := db.SQL.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = 72`); err != nil {
		t.Fatal(err)
	}
	db.migrateUntil = 0
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate to head from production state failed: %v", err)
	}
	if got := maxMigrationVersion(t, db); got != 82 {
		t.Fatalf("max migration version = %d, want 82", got)
	}
	for _, table := range clientAbortFactTables {
		if !columnPresent(t, db, table, "client_aborts") || !columnPresent(t, db, table, "peak_tps_milli") {
			t.Fatalf("%s lacks client_aborts or peak_tps_milli", table)
		}
		var aborts int64
		if err := db.SQL.QueryRow(`SELECT client_aborts FROM ` + table).Scan(&aborts); err != nil || aborts != 1 {
			t.Fatalf("%s client_aborts = %d err=%v, want preserved 1", table, aborts, err)
		}
	}
	var applied int
	if err := db.SQL.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version BETWEEN 72 AND 82`).Scan(&applied); err != nil || applied != 11 {
		t.Fatalf("applied 72..82 = %d err=%v, want 11", applied, err)
	}
}

func TestMigration082WithoutPreStepFailsAtomically(t *testing.T) {
	ctx := context.Background()
	db := openForkProductionState(t, "mig082_prod_nopre")
	before := schemaFingerprint(t, db)
	db.migrateUntil = 0
	err := db.Migrate(ctx)
	if err == nil {
		t.Fatal("Migrate succeeded without the pre-step; upstream 072 would have been skipped silently")
	}
	if !strings.Contains(err.Error(), "073") {
		t.Fatalf("Migrate error = %v, want a failure at migration 073", err)
	}
	if got := maxMigrationVersion(t, db); got != 72 {
		t.Fatalf("max migration version after failure = %d, want 72", got)
	}
	if after := schemaFingerprint(t, db); after != before {
		t.Fatal("schema changed after the failed migration")
	}
}
