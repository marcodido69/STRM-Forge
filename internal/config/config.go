package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Domain              string
	PublicURL           string // Fix I17: obligatoria para .strm accesibles fuera de Docker
	ACMEEmail           string
	EnableEmbeddedCaddy bool
	InternalListenAddr  string
	DBPath              string
	RawMasterKey        string
	ActiveKID           string
	SigningKeys         map[string][]byte
	TrustedProxies      []netip.Prefix
	LANSubnets          []netip.Prefix
	ProxyMaxBytesPerS   float64
	MediaWatchDir       string
	OutputDir           string
	ProberInterval      time.Duration
	DecisionCacheTTL    time.Duration
}

// Fix I40: busy_timeout=30000 evita database is locked bajo concurrencia prober/seed/webhooks.
func (c *Config) DatabaseDSN() string {
	return "file:" + c.DBPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_pragma=foreign_keys(ON)"
}

func (c *Config) InternalUpstreamAddr() string {
	host, port, err := net.SplitHostPort(c.InternalListenAddr)
	if err != nil {
		return "127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// ResolveHTTPListenAddr garantiza fail-closed en loopback cuando Caddy está activo (Fix I16).
func (c *Config) ResolveHTTPListenAddr() string {
	if c.EnableEmbeddedCaddy {
		return c.InternalUpstreamAddr()
	}
	return c.InternalListenAddr
}

func ParseBandwidth(raw string) (float64, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "0" {
		return 0, nil
	}
	units := []struct {
		suffix string
		mult   float64
	}{
		{"gbps", 1000 * 1000 * 1000 / 8.0},
		{"mbps", 1000 * 1000 / 8.0},
		{"kbps", 1000 / 8.0},
		{"mb/s", 1024 * 1024},
		{"kb/s", 1024},
		{"b/s", 1},
	}
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			numStr := strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			val, err := strconv.ParseFloat(numStr, 64)
			if err != nil || val < 0 {
				return 0, fmt.Errorf("ancho de banda inválido %q", raw)
			}
			return val * u.mult, nil
		}
	}
	val, err := strconv.ParseFloat(s, 64)
	if err != nil || val < 0 {
		return 0, fmt.Errorf("unidad de ancho de banda desconocida %q", raw)
	}
	return val, nil
}

func LoadFromEnv() (*Config, error) {
	listen := envOr("STRM_INTERNAL_LISTEN", "127.0.0.1:8080")
	domain := strings.TrimSpace(os.Getenv("STRM_DOMAIN"))
	publicURL := strings.TrimRight(strings.TrimSpace(os.Getenv("STRM_PUBLIC_URL")), "/")
	if publicURL == "" && domain != "" {
		publicURL = "https://" + domain
	}
	// Fix I17: nunca emitir .strm con fallback interno inaccesible para clientes externos
	if publicURL == "" {
		return nil, fmt.Errorf("STRM_PUBLIC_URL o STRM_DOMAIN son obligatorias (URL accesible por clientes externos)")
	}
	if domain == "" {
		if parsed, err := url.Parse(publicURL); err == nil && parsed.Hostname() != "" {
			domain = parsed.Hostname()
		}
	}

	rawMasterKey := strings.TrimSpace(os.Getenv("STRM_MASTER_KEY"))
	if rawMasterKey == "" {
		return nil, fmt.Errorf("STRM_MASTER_KEY es obligatoria (32 bytes base64 o passphrase)")
	}

	bw, err := ParseBandwidth(os.Getenv("STRM_PROXY_MAX_BANDWIDTH"))
	if err != nil {
		return nil, err
	}

	// Fix C7 + I15: parsear STRM_RESOLVE_SIGNING_KEYS y fallar explícitamente si falta
	signingKeys := make(map[string][]byte)
	if raw := os.Getenv("STRM_RESOLVE_SIGNING_KEYS"); raw != "" {
		for _, pair := range strings.Split(raw, ",") {
			kv := strings.SplitN(strings.TrimSpace(pair), ":", 2)
			if len(kv) != 2 {
				return nil, fmt.Errorf("STRM_RESOLVE_SIGNING_KEYS entrada inválida: %q", pair)
			}
			kid, secretB64 := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
			secret, decErr := base64.StdEncoding.DecodeString(secretB64)
			if decErr != nil {
				return nil, fmt.Errorf("kid %q: secret no es base64 válido: %w", kid, decErr)
			}
			signingKeys[kid] = secret
		}
	}
	if len(signingKeys) == 0 {
		return nil, fmt.Errorf("STRM_RESOLVE_SIGNING_KEYS es obligatoria (formato: kid:secret_base64)")
	}

	activeKID := envOr("STRM_RESOLVE_ACTIVE_KID", "v1")
	if _, ok := signingKeys[activeKID]; !ok {
		return nil, fmt.Errorf("STRM_RESOLVE_ACTIVE_KID=%q no existe en STRM_RESOLVE_SIGNING_KEYS", activeKID)
	}

	lanSubnets := []netip.Prefix{
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
	}
	if raw := os.Getenv("STRM_LAN_SUBNETS"); raw != "" {
		lanSubnets = nil
		for _, item := range strings.Split(raw, ",") {
			p, pErr := netip.ParsePrefix(strings.TrimSpace(item))
			if pErr != nil {
				return nil, fmt.Errorf("STRM_LAN_SUBNETS inválido %q: %w", item, pErr)
			}
			lanSubnets = append(lanSubnets, p)
		}
	}

	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	if raw := os.Getenv("STRM_TRUSTED_PROXIES"); raw != "" {
		trusted = nil
		for _, item := range strings.Split(raw, ",") {
			p, pErr := netip.ParsePrefix(strings.TrimSpace(item))
			if pErr != nil {
				return nil, fmt.Errorf("STRM_TRUSTED_PROXIES inválido %q: %w", item, pErr)
			}
			trusted = append(trusted, p)
		}
	}

	proberInt, err := parseDurationOr("STRM_PROBER_INTERVAL", 20*time.Second)
	if err != nil {
		return nil, err
	}
	cacheTTL, err := parseDurationOr("STRM_DECISION_CACHE_TTL", 30*time.Second)
	if err != nil {
		return nil, err
	}

	return &Config{
		Domain:              domain,
		PublicURL:           publicURL,
		ACMEEmail:           os.Getenv("STRM_ACME_EMAIL"),
		EnableEmbeddedCaddy: os.Getenv("STRM_ENABLE_CADDY") == "true",
		InternalListenAddr:  listen,
		DBPath:              envOr("STRM_DB_PATH", "/data/strm-forge.db"),
		RawMasterKey:        rawMasterKey,
		ActiveKID:           activeKID,
		SigningKeys:         signingKeys,
		TrustedProxies:      trusted,
		LANSubnets:          lanSubnets,
		ProxyMaxBytesPerS:   bw,
		MediaWatchDir:       envOr("STRM_MEDIA_WATCH_DIR", "/media"),
		OutputDir:           envOr("STRM_OUTPUT_DIR", "/strm-output"),
		ProberInterval:      proberInt,
		DecisionCacheTTL:    cacheTTL,
	}, nil
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func parseDurationOr(k string, fallback time.Duration) (time.Duration, error) {
	if v := os.Getenv(k); v != "" {
		return time.ParseDuration(v)
	}
	return fallback, nil
}
