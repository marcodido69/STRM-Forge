package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func openRealMigrationSeedDB(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	dsn := "file:" + dbPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_pragma=foreign_keys(ON)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if err := ApplyMigrations(conn); err != nil {
		t.Fatalf("aplicando migraciones embebidas: %v", err)
	}
	return conn
}

func TestApplyMigrations_AllNineTablesExist(t *testing.T) {
	t.Parallel()
	conn := openRealMigrationSeedDB(t)

	expectedTables := []string{
		"users", "plugins", "backends", "contents", "sources",
		"health_checks", "resolution_metrics", "ddns_configs", "settings",
	}
	for _, tbl := range expectedTables {
		var count int
		if err := conn.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", tbl).Scan(&count); err != nil {
			t.Fatalf("consultando tabla %s: %v", tbl, err)
		}
		if count != 1 {
			t.Fatalf("Fix C13: falta tabla %s en migrations/0001_init.sql", tbl)
		}
	}

	expectedIndexes := []string{
		"idx_sources_content_priority",
		"idx_metrics_created_backend",
	}
	for _, idx := range expectedIndexes {
		var idxCount int
		if err := conn.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?", idx).Scan(&idxCount); err != nil {
			t.Fatalf("consultando índice %s: %v", idx, err)
		}
		if idxCount != 1 {
			t.Fatalf("Fix I73: falta índice %s en migrations/0001_init.sql", idx)
		}
	}

	if err := SeedTestContent(conn, "test_c13", "nas-c13", "http://nas-c13/test.mkv", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("INSERT INTO health_checks (backend_id, status, circuit_state) VALUES ('nas-c13', 'healthy', 'CLOSED')"); err != nil {
		t.Fatalf("Fix C13: fallo insertando en health_checks: %v", err)
	}
	if _, err := conn.Exec("INSERT INTO resolution_metrics (content_id, backend_id, client_ip, client_zone, cache_status, decision_ms, http_status, reason) VALUES ('test_c13', 'nas-c13', '127.0.0.1', 'LAN', 'MISS', 1.2, 206, 'ok')"); err != nil {
		t.Fatalf("Fix C13: fallo insertando en resolution_metrics: %v", err)
	}

	if _, err := conn.Exec("INSERT INTO health_checks (backend_id, status, circuit_state) VALUES ('nas-c13', 'invalid_status', 'CLOSED')"); err == nil {
		t.Fatal("Fix I72: CHECK constraint en health_checks.status no rechazó 'invalid_status'")
	}
	if _, err := conn.Exec("INSERT INTO health_checks (backend_id, status, circuit_state) VALUES ('nas-c13', 'healthy', 'BROKEN')"); err == nil {
		t.Fatal("Fix I72: CHECK constraint en health_checks.circuit_state no rechazó 'BROKEN'")
	}
	if _, err := conn.Exec("INSERT INTO resolution_metrics (content_id, backend_id, client_ip, client_zone, cache_status, decision_ms, http_status, reason) VALUES ('test_c13', 'nas-c13', '127.0.0.1', 'LAN', 'INVALID_CACHE', 1.0, 200, 'test')"); err == nil {
		t.Fatal("Fix I72: CHECK constraint en resolution_metrics.cache_status no rechazó 'INVALID_CACHE'")
	}

	const sampleMeta = `{"tmdb_id":550,"year":1999}`
	if _, err := conn.Exec("UPDATE contents SET metadata_json = ? WHERE id = 'test_c13'", sampleMeta); err != nil {
		t.Fatalf("Fix I74: fallo actualizando contents.metadata_json: %v", err)
	}
	var gotMeta string
	if err := conn.QueryRow("SELECT metadata_json FROM contents WHERE id = 'test_c13'").Scan(&gotMeta); err != nil {
		t.Fatalf("Fix I74: fallo leyendo contents.metadata_json: %v", err)
	}
	if gotMeta != sampleMeta {
		t.Fatalf("Fix I74: metadata_json inesperado: got %q want %q", gotMeta, sampleMeta)
	}
}

func TestSeedTestContent_WithRealMigrationsAndIdempotent(t *testing.T) {
	t.Parallel()
	conn := openRealMigrationSeedDB(t)

	for i := 0; i < 2; i++ {
		if err := SeedTestContent(conn, "test_nas-x", "nas-x", "http://nas-x/test.mkv", 0); err != nil {
			t.Fatalf("llamada %d falló: %v", i+1, err)
		}
	}

	var count int
	if err := conn.QueryRow("SELECT count(*) FROM sources WHERE id = 'src_nas-x'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("Fix I21: esperaba 1 fila idempotente en sources, got %d", count)
	}
}

func TestSeedTestContent_InvalidBackendID(t *testing.T) {
	t.Parallel()
	conn := openRealMigrationSeedDB(t)
	if err := SeedTestContent(conn, "test_nas_bad", "nas/206", "http://nas-206/test.mkv", 0); err == nil {
		t.Fatal("Fix I22: esperaba rechazo para backendID con '/'")
	}
}
