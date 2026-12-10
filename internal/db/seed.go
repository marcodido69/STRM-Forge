package db

import (
	"database/sql"
	"fmt"
	"regexp"
)

const DefaultTestContentSizeBytes int64 = 4 * 1024 * 1024

var validBackendIDRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

// SanitizeBackendID impide caracteres fuera de [a-zA-Z0-9._-] (Fix I22).
func SanitizeBackendID(raw string) (string, error) {
	if !validBackendIDRe.MatchString(raw) {
		return "", fmt.Errorf("backend_id inválido %q (solo [a-zA-Z0-9._-]{1,64})", raw)
	}
	return raw, nil
}

// SeedTestContent registra de forma idempotente un backend NAS de prueba y su contenido (Fix C6 + I21 + I40).
func SeedTestContent(conn *sql.DB, contentID, backendID, uri string, sizeBytes int64) error {
	if _, err := SanitizeBackendID(backendID); err != nil {
		return err
	}
	if sizeBytes <= 0 {
		sizeBytes = DefaultTestContentSizeBytes
	}
	return retrySQLiteBusy(func() error {
		tx, err := conn.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()

		if _, err := tx.Exec(`
			INSERT INTO plugins (id, name, type, version, enabled)
			VALUES ('nas', 'Local / LAN NAS', 'builtin', '1.0.0', 1)
			ON CONFLICT(id) DO NOTHING
		`); err != nil {
			return fmt.Errorf("upsert plugin nas: %w", err)
		}

		if _, err := tx.Exec(`
			INSERT INTO backends (id, plugin_id, name, priority, is_lan, proxy_mode, lan_cidr, credentials_enc, enabled)
			VALUES (?, 'nas', ?, 1, 1, 1, '127.0.0.1/32', X'', 1)
			ON CONFLICT(id) DO UPDATE SET
				proxy_mode = 1,
				enabled    = 1,
				updated_at = CURRENT_TIMESTAMP
		`, backendID, "CI Test "+backendID); err != nil {
			return fmt.Errorf("upsert backend %s: %w", backendID, err)
		}

		if _, err := tx.Exec(`
			INSERT INTO contents (id, title, media_type)
			VALUES (?, ?, 'movie')
			ON CONFLICT(id) DO UPDATE SET updated_at = CURRENT_TIMESTAMP
		`, contentID, "CI Test "+contentID); err != nil {
			return fmt.Errorf("upsert content %s: %w", contentID, err)
		}

		srcID := "src_" + backendID
		if _, err := tx.Exec(`
			INSERT INTO sources (id, content_id, backend_id, uri, priority, quality_tag, size_bytes, enabled)
			VALUES (?, ?, ?, ?, 1, '1080p', ?, 1)
			ON CONFLICT(content_id, backend_id, uri) DO UPDATE SET
				size_bytes = excluded.size_bytes,
				enabled    = 1
		`, srcID, contentID, backendID, uri, sizeBytes); err != nil {
			return fmt.Errorf("upsert source %s: %w", srcID, err)
		}

		return tx.Commit()
	})
}
