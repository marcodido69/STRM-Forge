<div align="center">
  <img src="assets/cover.svg" width="800" alt="STRM-Forge cover">
  <h3>Un <code>.strm</code> que sigue funcionando cuando los demás fallan.</h3>
  <p>
    <img src="https://img.shields.io/badge/version-1.0-blueviolet?style=flat-square" alt="Version 1.0">
    <img src="https://img.shields.io/badge/license-GPL--3.0-green?style=flat-square" alt="License GPL-3.0">
    <img src="https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go" alt="Go 1.22+">
    <img src="https://img.shields.io/badge/Docker-ghcr.io-blue?style=flat-square&logo=docker" alt="Docker ghcr.io">
  </p>
  <p>
    <a href="#what-is-strm-forge">What is it</a> ·
    <a href="#5-minute-installation">Installation</a> ·
    <a href="#how-it-works">How it works</a> ·
    <a href="#configuration">Configuration</a> ·
    <a href="#troubleshooting">Help</a>
  </p>
</div>

---

## What is STRM-Forge?

Imagine your home media player — **Jellyfin, Plex, Emby** *(apps that organize and play your movie and TV library)*, **Kodi**, **Infuse**, or **VLC** — asks to play a movie. With classic `.strm` *(a plain text file containing the web address of a video)* tools, you give it **one static link**. If that single link breaks because your **NAS** *(a hard drive connected to your home network)* goes offline, a **Debrid** *(paid services like Real-Debrid or Torbox that turn slow links into fast streams)* token expires, or a cloud host throttles your IP, playback stops immediately with a cryptic error.

**STRM-Forge** acts like a smart receptionist that knows all of your media sources. Instead of hardcoding a fragile upstream link, each `.strm` file holds an **HMAC** *(a digital signature ensuring the URL has not been tampered with)*-signed URL pointing to STRM-Forge. When playback starts, STRM-Forge checks which source (NAS, 115, Quark, Real-Debrid, Torbox, WebDAV) is healthy and sends an **HTTP 302** redirect to the best one—automatically falling back to the next healthy backend if one fails.

Built as a single self-hosted Go binary with embedded **Caddy** *(a web server that automatically obtains HTTPS certificates)*, SQLite WAL, and Distroless **Docker** *(a way to install apps without cluttering your host OS)* packaging, it is designed both for home NAS owners who want zero-hassle reliability and engineers who care about clean fail-closed architecture.

> [!NOTE]
> **What is a `.strm` file?** It is a tiny plain-text file (often under 200 bytes) that tells Jellyfin, Plex, Emby, Kodi, or Infuse which HTTP URL to stream instead of storing multi-gigabyte MKV files locally.

---

## Why STRM-Forge?

| Feature | STRM-Forge | SmartStrm | StrmBridge |
| :--- | :---: | :---: | :---: |
| Multi-source per title (NAS + Cloud + Debrid) | ✅ | ❌ | ❌ |
| Automatic playback fallback | ✅ | ❌ | ❌ |
| Built-in HTTPS server (Caddy + Let's Encrypt) | ✅ | ❌ | ❌ |
| HMAC-signed `.strm` URLs | ✅ | ❌ | ❌ |

*Footnotes: **SmartStrm** generates static single-target `.strm` files from cloud storage; **StrmBridge** exposes a basic bridge for single-origin links without multi-backend health probing or automatic failover.*

---

## 5-Minute Installation

### Step 1 — Prerequisites

Verify you have **Docker** *(a way to install apps cleanly)* and **Docker Compose** *(a file that describes how to install and configure services together)* installed:

- Docker Engine installed: `docker --version`
- Docker Compose v2 installed: `docker compose version`
- *(Optional)* A local **NAS** *(a hard drive connected to your home network)* or a **Debrid** *(paid services like Real-Debrid or Torbox)* account

### Step 2 — Download the project

```bash
git clone https://github.com/marcodido69/STRM-Forge.git
cd STRM-Forge
```

### Step 3 — Configure your secrets

```bash
cp .env.example .env
```

Generate two random 32-byte secrets with OpenSSL and paste them into `.env` as `STRM_MASTER_KEY` and `STRM_SIG_V1`:

```bash
openssl rand -base64 32
```

Set `STRM_PUBLIC_URL` to the HTTPS address your players will reach—for example: `https://stream.midominio.dev`.

### Step 4 — Start STRM-Forge

```bash
docker compose up -d
```

> [!TIP]
> The very first startup can take up to **4 minutes** while **Caddy** *(a web server that gets HTTPS certificates automatically)* negotiates your Let's Encrypt certificate. Do not cancel—wait for `start_period: 90s` and DNS propagation to finish.

### Step 5 — Verify health

```bash
docker compose ps
# Expected: strm-forge   Up (healthy)

curl http://localhost:8080/healthz
# Or, with embedded Caddy enabled (loopback-only :8080):
docker exec strm-forge /usr/local/bin/strm-forge --healthcheck
```

| Output | Meaning | Action |
| :--- | :--- | :--- |
| `Up (health: starting)` | Container is still booting or waiting for TLS | Wait up to 90s–4m and run `docker compose ps` again. |
| `Up (unhealthy)` | Config validation or health probe failed | Run `docker logs strm-forge` and check `.env` values. |
| `Connection refused` / bind error | Port `80` or `443` already in use, or Caddy loopback active | Free ports `80`/`443` or use `--healthcheck` inside the container. |

### Step 6 — Add your first media source

Once `strm-forge` reports `healthy`, register your **NAS** or **Real-Debrid** backend and generate your first `.strm` library folder using `STRM_PUBLIC_URL`. See [Configuration](#configuration) below for environment options and NAS routing modes.

---

## How It Works

```text
  Media Player (Jellyfin / Plex / Emby / Kodi / Infuse / VLC)
         │
         │  1. Reads .strm  ──►  GET /resolve/{id}?kid=v1&exp=...&sig=...
         ▼
  ┌────────────────────────────────────────────────────────┐
  │  STRM-Forge (Go 1.22+ · Caddy v2 HTTPS · SQLite WAL)   │
  │  2. Verifies HMAC + checks health_checks & circuit     │
  └──────────────────────────┬─────────────────────────────┘
                             │  3. HTTP 302 Found (or automatic fallback)
         ┌───────────────────┼───────────────────┐
         ▼                   ▼                   ▼
     NAS (LAN/DDNS)     Cloud (115/Quark)   Debrid (RD/Torbox)
```

> Video bytes stream directly from your NAS, Cloud, or Debrid provider to the player. STRM-Forge only decides where to redirect (unless you explicitly opt into NAS `proxy_mode`).

---

## Configuration

<details>
<summary>Environment variables (click to expand)</summary>

| Variable | Required | Description |
| :--- | :---: | :--- |
| `STRM_PUBLIC_URL` | Yes | Public HTTPS URL embedded into generated `.strm` files (e.g. `https://stream.midominio.dev`). |
| `STRM_MASTER_KEY` | Yes | 32-byte key (or passphrase derived via HKDF) encrypting stored backend credentials. |
| `STRM_SIG_V1` | Yes | Base64 secret (>= 16 decoded bytes) backing `STRM_RESOLVE_SIGNING_KEYS`. |
| `STRM_RESOLVE_SIGNING_KEYS` | Yes | Versioned `kid:base64` signing keys enabling zero-downtime key rotation. |
| `STRM_DB_PATH` | No | Path to the SQLite WAL database file inside the container (default `/data/strm-forge.db`). |
| `STRM_INTERNAL_LISTEN` | No | Internal HTTP bind address (forced to `127.0.0.1:8080` when Caddy is active). |
| `STRM_TRUSTED_PROXIES` | No | Trusted CIDR subnets allowed to forward `X-Forwarded-For` client IPs (default `127.0.0.1/32`). |
| `STRM_PROXY_MAX_BANDWIDTH` | No | Aggregate bandwidth cap for NAS `proxy_mode` streams (default `150Mbps`; `25Mbps` min for 4K). |
| `STRM_PROBER_INTERVAL` | No | Background health check interval across backends (default `20s`). |
| `STRM_DECISION_CACHE_TTL` | No | LRU decision cache lifetime for `/resolve/{id}` responses (default `30s`). |
| `RD_API_TOKEN` | No | Optional Real-Debrid API token for Debrid backend resolution. |

</details>

<details>
<summary>NAS / WAN Policy: Redirect vs Proxy (click to expand)</summary>

- **Policy A — Redirect-only (Default):** Remote clients resolve to your NAS via DDNS + HTTPS directly (`302 Found`). Zero server bandwidth overhead and fastest startup.
- **Policy B — Opt-in Proxy (`proxy_mode: true`):** STRM-Forge proxies byte ranges strictly via HTTP `206 Partial Content` with bandwidth limiting, letting external players stream without exposing your NAS directly.
- **Policy C — Explicit 503:** LAN-only mode; WAN requests fail fast with HTTP `503` and structured backend diagnostics so misconfigurations never fail silently.

</details>

---

## Compatibility

| Player | Status |
| :--- | :---: |
| Jellyfin | ✅ |
| Plex | ✅ |
| Emby | ✅ |
| Kodi | ✅ |
| Infuse | ✅ |
| VLC | ✅ |

*Tested with HTTP `Range` requests (`206 Partial Content`) for instant 4K HDR seeking.*

---

## Troubleshooting

| Symptom | Likely Cause | Solution |
| :--- | :--- | :--- |
| Caddy fails to issue TLS certificate | Domain in `STRM_PUBLIC_URL` does not point to your public IP, or ports `80`/`443` are closed | Verify DNS A/AAAA records and router port-forwarding for `80`/`443`. |
| `503 all_sources_unavailable` | All backends are down or circuit breakers are `OPEN` | Inspect `docker compose logs strm-forge` and verify backend tokens/connectivity. |
| `database is locked` | Concurrent SQLite writes without sufficient busy timeout | Ensure default DSN configuration with `busy_timeout=30000` and WAL mode. |
| Player cannot seek forward/back | Upstream NAS rejects or ignores HTTP `Range` requests | Check `ProbeRange` probe errors in logs and ensure server returns `206`. |
| `STRM_PUBLIC_URL not set` | Missing required variable in `.env` | Add `STRM_PUBLIC_URL=https://...` to `.env` and run `docker compose up -d`. |

---

## Updating

```bash
docker compose pull
docker compose up -d
```

SQLite migrations run automatically on startup from embedded `.sql` files.

> [!WARNING]
> If you previously ran an early pre-release (`Sprint 0.7–0.13`), recreate your volume once (`docker compose down && docker volume rm strm-forge_strm_data && docker compose up -d`) so the stable 9-table schema initializes cleanly.

---

## Uninstalling

```bash
docker compose down
docker volume rm strm-forge_strm_data   # ⚠️ deletes all stored database data
```

---

## Contributing

Bug reports, feature ideas, and pull requests are welcome via GitHub Issues and PRs. A dedicated `CONTRIBUTING.md` guide is coming soon.

---

## License

Licensed under [GPL-3.0](LICENSE).

---

## Legal Disclaimer

STRM-Forge does not host, index, or distribute any media files. It is a neutral self-hosted orchestration tool intended strictly for content and sources you legally own or control.

---

<details>
<summary>🇪🇸 Versión en español (clic para expandir)</summary>

### ¿Qué es STRM-Forge?

**STRM-Forge** es un orquestador de fuentes de medios autoalojado en un único binario Go con Caddy v2 y SQLite WAL embebidos. En lugar de guardar una única URL frágil en cada archivo `.strm` *(archivo de texto con la dirección de un video)*, cada enlace apunta firmado con **HMAC** a STRM-Forge, que evalúa en tiempo real qué origen (**NAS**, nubes como **115/Quark** o **Debrid** como **Real-Debrid/Torbox**) está sano y redirige al reproductor con HTTP `302` y fallback automático.

### Instalación rápida (5 minutos)

```bash
git clone https://github.com/marcodido69/STRM-Forge.git
cd STRM-Forge
cp .env.example .env
# Genera dos claves con: openssl rand -base64 32 -> STRM_MASTER_KEY y STRM_SIG_V1
# Configura STRM_PUBLIC_URL=https://stream.midominio.dev
docker compose up -d
docker compose ps
```

### Compatibilidad y licencia

Probado con **Jellyfin, Plex, Emby, Kodi, Infuse y VLC** mediante peticiones `Range` (`206 Partial Content`). Publicado bajo licencia [GPL-3.0](LICENSE).

</details>
