package db

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// OpenWAL abre SQLite sin CGO con busy_timeout=30000, pool serializado y aplica migraciones embebidas.
func OpenWAL(dsn string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("abriendo sqlite: %w", err)
	}
	// Escritor único en SQLite WAL evita contención SQLITE_BUSY entre goroutines.
	// Deuda documentada MVP: serializa también lecturas (aceptable <100 req/s);
	// en Fase 2+ separar un pool ReadOnly concurrente si la carga del resolver lo requiere.
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	conn.SetConnMaxLifetime(0)
	conn.SetConnMaxIdleTime(5 * time.Minute)

	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := ApplyMigrations(conn); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("aplicando migraciones: %w", err)
	}
	return conn, nil
}
