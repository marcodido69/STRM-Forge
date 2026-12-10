CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'admin',
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS plugins (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    type         TEXT NOT NULL CHECK (type IN ('builtin', 'wasm')),
    version      TEXT NOT NULL,
    wasm_sha256  TEXT DEFAULT '',
    enabled      INTEGER NOT NULL DEFAULT 1,
    installed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO plugins (id, name, type, version, enabled) VALUES
    ('nas', 'Local / LAN NAS', 'builtin', '1.0.0', 1),
    ('realdebrid', 'Real-Debrid', 'builtin', '1.0.0', 1),
    ('torbox', 'Torbox', 'builtin', '1.0.0', 1),
    ('cloud115', '115 Cloud', 'builtin', '1.0.0', 1),
    ('quark', 'Quark Drive', 'builtin', '1.0.0', 1),
    ('webdav', 'WebDAV / S3', 'builtin', '1.0.0', 1);

CREATE TABLE IF NOT EXISTS backends (
    id              TEXT PRIMARY KEY,
    plugin_id       TEXT NOT NULL REFERENCES plugins(id),
    name            TEXT NOT NULL,
    priority        INTEGER NOT NULL DEFAULT 10,
    is_lan          INTEGER NOT NULL DEFAULT 0,
    proxy_mode      INTEGER NOT NULL DEFAULT 0,
    lan_cidr        TEXT DEFAULT '',
    credentials_enc BLOB NOT NULL,
    enabled         INTEGER NOT NULL DEFAULT 1,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS contents (
    id            TEXT PRIMARY KEY,
    title         TEXT NOT NULL,
    media_type    TEXT NOT NULL CHECK (media_type IN ('movie', 'episode')),
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sources (
    id          TEXT PRIMARY KEY,
    content_id  TEXT NOT NULL REFERENCES contents(id) ON DELETE CASCADE,
    backend_id  TEXT NOT NULL REFERENCES backends(id) ON DELETE CASCADE,
    uri         TEXT NOT NULL,
    priority    INTEGER NOT NULL DEFAULT 10,
    quality_tag TEXT DEFAULT '',
    size_bytes  INTEGER NOT NULL DEFAULT 0,
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(content_id, backend_id, uri)
);

CREATE TABLE IF NOT EXISTS health_checks (
    backend_id        TEXT PRIMARY KEY REFERENCES backends(id) ON DELETE CASCADE,
    status            TEXT NOT NULL CHECK (status IN ('healthy', 'degraded', 'down')),
    circuit_state     TEXT NOT NULL CHECK (circuit_state IN ('CLOSED', 'OPEN', 'HALF_OPEN')),
    ewma_latency_ms   REAL NOT NULL DEFAULT 0,
    consecutive_fails INTEGER NOT NULL DEFAULT 0,
    token_valid       INTEGER NOT NULL DEFAULT 1,
    last_error        TEXT DEFAULT '',
    next_retry_at     DATETIME,
    checked_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS resolution_metrics (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    content_id   TEXT NOT NULL,
    source_id    TEXT,
    backend_id   TEXT,
    client_ip    TEXT NOT NULL,
    client_zone  TEXT NOT NULL CHECK (client_zone IN ('LAN', 'WAN')),
    cache_status TEXT NOT NULL CHECK (cache_status IN ('HIT', 'MISS', 'BYPASS', 'STALE', 'ERROR')),
    decision_ms  REAL NOT NULL,
    http_status  INTEGER NOT NULL,
    reason       TEXT NOT NULL,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS ddns_configs (
    id              TEXT PRIMARY KEY,
    provider        TEXT NOT NULL CHECK (provider IN ('duckdns', 'cloudflare', 'namecheap', 'noip')),
    hostname        TEXT NOT NULL,
    credentials_enc BLOB NOT NULL,
    interval_sec    INTEGER NOT NULL DEFAULT 300,
    last_ip         TEXT DEFAULT '',
    last_status     TEXT DEFAULT 'pending',
    last_sync_at    DATETIME,
    enabled         INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_sources_content_priority
    ON sources(content_id, enabled, priority ASC);

CREATE INDEX IF NOT EXISTS idx_metrics_created_backend
    ON resolution_metrics(created_at DESC, backend_id);
