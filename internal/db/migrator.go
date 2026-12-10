package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"strm-forge/migrations"
)

// ApplyMigrations aplica las migraciones embebidas con retry ante SQLITE_BUSY concurrente (Fix C12 + I68).
func ApplyMigrations(conn *sql.DB) error {
	return retrySQLiteBusy(func() error {
		if _, err := conn.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			name       TEXT NOT NULL,
			checksum   TEXT NOT NULL,
			applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`); err != nil {
			return err
		}

		entries, err := fs.ReadDir(migrations.FS, ".")
		if err != nil {
			return fmt.Errorf("leyendo migraciones embebidas: %w", err)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
				continue
			}
			parts := strings.SplitN(entry.Name(), "_", 2)
			ver, err := strconv.Atoi(parts[0])
			if err != nil {
				return fmt.Errorf("prefijo numérico inválido en migración %q: %w", entry.Name(), err)
			}

			rawSQL, err := fs.ReadFile(migrations.FS, entry.Name())
			if err != nil {
				return fmt.Errorf("leyendo %s: %w", entry.Name(), err)
			}
			sum := sha256.Sum256(rawSQL)
			checksum := hex.EncodeToString(sum[:])

			var appliedChecksum string
			err = conn.QueryRow("SELECT checksum FROM schema_migrations WHERE version = ?", ver).Scan(&appliedChecksum)
			if err == nil {
				if appliedChecksum != checksum {
					return fmt.Errorf("checksum modificado en migración aplicada %s", entry.Name())
				}
				continue
			}
			if err != sql.ErrNoRows {
				return err
			}

			tx, err := conn.Begin()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(string(rawSQL)); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("ejecutando %s: %w", entry.Name(), err)
			}
			// Fix I68: INSERT OR IGNORE protege frente a concurrencia entre procesos que arrancan a la vez
			if _, err := tx.Exec(
				"INSERT OR IGNORE INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
				ver, entry.Name(), checksum,
			); err != nil {
				_ = tx.Rollback()
				return err
			}
			if err := tx.Commit(); err != nil {
				return err
			}
		}
		return nil
	})
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") || strings.Contains(msg, "database is locked")
}

func retrySQLiteBusy(fn func() error) error {
	backoff := 100 * time.Millisecond
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if err := fn(); err != nil {
			if !isSQLiteBusy(err) || attempt == 3 {
				return err
			}
			lastErr = err
			time.Sleep(backoff)
			backoff *= 2
			continue
		}
		return nil
	}
	return lastErr
}
