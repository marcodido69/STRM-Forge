package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestLoadFromEnv_ParsesSigningKeysAndLAN(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("secret-de-32-bytes-muy-seguro!!"))
	t.Setenv("STRM_MASTER_KEY", secret)
	t.Setenv("STRM_RESOLVE_SIGNING_KEYS", "v1:"+secret)
	t.Setenv("STRM_LAN_SUBNETS", "192.168.0.0/16,10.0.0.0/8")
	t.Setenv("STRM_PUBLIC_URL", "https://stream.midominio.dev/")
	t.Setenv("STRM_PROXY_MAX_BANDWIDTH", "150Mbps")
	t.Setenv("STRM_ENABLE_CADDY", "true")
	t.Setenv("STRM_INTERNAL_LISTEN", "0.0.0.0:8080")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Domain != "stream.midominio.dev" {
		t.Fatalf("esperaba derivar Domain de PublicURL, got %q", cfg.Domain)
	}
	if cfg.ResolveHTTPListenAddr() != "127.0.0.1:8080" {
		t.Fatalf("Fix I16: esperaba loopback 127.0.0.1:8080 con Caddy activo, got %s", cfg.ResolveHTTPListenAddr())
	}
	if len(cfg.SigningKeys) != 1 || len(cfg.SigningKeys["v1"]) < 16 {
		t.Fatalf("signing keys inválidas: %+v", cfg.SigningKeys)
	}
	if len(cfg.LANSubnets) != 2 {
		t.Fatalf("esperaba 2 LAN subnets, got %d", len(cfg.LANSubnets))
	}
	if cfg.PublicURL != "https://stream.midominio.dev" {
		t.Fatalf("PublicURL inesperado: %s", cfg.PublicURL)
	}
	if cfg.ProxyMaxBytesPerS != 18750000 {
		t.Fatalf("esperaba 18750000 B/s, got %v", cfg.ProxyMaxBytesPerS)
	}
}

func TestLoadFromEnv_MissingMasterKey(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("secret-de-32-bytes-muy-seguro!!"))
	t.Setenv("STRM_MASTER_KEY", "")
	t.Setenv("STRM_PUBLIC_URL", "https://stream.midominio.dev")
	t.Setenv("STRM_RESOLVE_SIGNING_KEYS", "v1:"+secret)
	_, err := LoadFromEnv()
	if err == nil || !strings.Contains(err.Error(), "STRM_MASTER_KEY") {
		t.Fatalf("esperaba error claro por falta de STRM_MASTER_KEY, got %v", err)
	}
}

func TestLoadFromEnv_MissingSigningKeys(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("secret-de-32-bytes-muy-seguro!!"))
	t.Setenv("STRM_MASTER_KEY", secret)
	t.Setenv("STRM_PUBLIC_URL", "https://stream.midominio.dev")
	t.Setenv("STRM_RESOLVE_SIGNING_KEYS", "")
	_, err := LoadFromEnv()
	if err == nil || !strings.Contains(err.Error(), "STRM_RESOLVE_SIGNING_KEYS") {
		t.Fatalf("esperaba error claro por falta de STRM_RESOLVE_SIGNING_KEYS, got %v", err)
	}
}

func TestLoadFromEnv_ActiveKIDNotFound(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("secret-de-32-bytes-muy-seguro!!"))
	t.Setenv("STRM_MASTER_KEY", secret)
	t.Setenv("STRM_PUBLIC_URL", "https://stream.midominio.dev")
	t.Setenv("STRM_RESOLVE_SIGNING_KEYS", "v1:"+secret)
	t.Setenv("STRM_RESOLVE_ACTIVE_KID", "v2")
	_, err := LoadFromEnv()
	if err == nil || !strings.Contains(err.Error(), "STRM_RESOLVE_ACTIVE_KID") {
		t.Fatalf("esperaba error por active_kid inexistente, got %v", err)
	}
}

func TestLoadFromEnv_MissingPublicURLAndDomain(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("secret-de-32-bytes-muy-seguro!!"))
	t.Setenv("STRM_MASTER_KEY", secret)
	t.Setenv("STRM_PUBLIC_URL", "")
	t.Setenv("STRM_DOMAIN", "")
	t.Setenv("STRM_RESOLVE_SIGNING_KEYS", "v1:"+secret)
	_, err := LoadFromEnv()
	if err == nil || !strings.Contains(err.Error(), "STRM_PUBLIC_URL") {
		t.Fatalf("esperaba error por falta de STRM_PUBLIC_URL/STRM_DOMAIN, got %v", err)
	}
}

func TestResolveHTTPListenAddr_NoCaddy(t *testing.T) {
	t.Parallel()
	cfg := &Config{
		EnableEmbeddedCaddy: false,
		InternalListenAddr:  "0.0.0.0:8080",
	}
	if got := cfg.ResolveHTTPListenAddr(); got != "0.0.0.0:8080" {
		t.Fatalf("Fix I19: esperaba 0.0.0.0:8080 sin Caddy, got %s", got)
	}
}
