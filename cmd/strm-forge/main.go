package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/hkdf"

	"strm-forge/internal/api"
	"strm-forge/internal/config"
	"strm-forge/internal/db"
)

// Fix I66 + I71: función pura testeable para wildcards y bind con IP explícita.
func resolveHealthcheckURL(rawAddr string) (string, error) {
	addr := strings.TrimSpace(rawAddr)
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

func runHealthcheck(rawAddr string) int {
	target, err := resolveHealthcheckURL(rawAddr)
	if err != nil {
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func runSeedTestContent(backendID, uri string) int {
	return runSeedTestContentWithWriters(backendID, uri, os.Stdout, os.Stderr)
}

func runSeedTestContentWithWriters(backendID, uri string, stdout, stderr io.Writer) int {
	if _, err := db.SanitizeBackendID(backendID); err != nil {
		fmt.Fprintf(stderr, "invalid backend_id: %v\n", err)
		return 1
	}
	parsedURI, err := url.Parse(strings.TrimSpace(uri))
	if err != nil || (parsedURI.Scheme != "http" && parsedURI.Scheme != "https") || parsedURI.Host == "" {
		fmt.Fprintf(stderr, "invalid uri %q (se requiere http/https con host)\n", uri)
		return 1
	}
	cfg, err := config.LoadFromEnv()
	if err != nil {
		fmt.Fprintf(stderr, "config error: %v\n", err)
		return 1
	}
	conn, err := db.OpenWAL(cfg.DatabaseDSN())
	if err != nil {
		fmt.Fprintf(stderr, "sqlite error: %v\n", err)
		return 1
	}
	defer conn.Close() // Fix C9: cierra WAL antes de os.Exit

	contentID := "test_" + backendID
	if err := db.SeedTestContent(conn, contentID, backendID, uri, db.DefaultTestContentSizeBytes); err != nil {
		fmt.Fprintf(stderr, "seed error: %v\n", err)
		return 1
	}
	signer, err := api.NewHMACSigner(cfg.SigningKeys, cfg.ActiveKID)
	if err != nil {
		fmt.Fprintf(stderr, "hmac error: %v\n", err)
		return 1
	}
	exp := time.Now().Add(24 * time.Hour).Unix()
	kid, sig := signer.Sign(contentID, exp, 1)

	baseURL := strings.TrimRight(os.Getenv("STRM_SEED_INTERNAL_URL"), "/")
	if baseURL == "" {
		baseURL = cfg.PublicURL
	}
	fmt.Fprintf(stdout, "%s/resolve/%s?kid=%s&exp=%d&sig=%s\n", baseURL, contentID, kid, exp, sig)
	return 0
}

// validateByteRange valida rangos cerrados/abiertos bytes=N-M o bytes=N- (Fix I48).
func validateByteRange(r string) error {
	if !strings.HasPrefix(r, "bytes=") {
		return fmt.Errorf("formato --range inválido %q (esperado: bytes=N-M)", r)
	}
	parts := strings.Split(strings.TrimPrefix(r, "bytes="), "-")
	if len(parts) != 2 {
		return fmt.Errorf("formato --range inválido %q", r)
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 {
		return fmt.Errorf("inicio de rango inválido en %q (no se soportan suffix ranges bytes=-N)", r)
	}
	if parts[1] != "" {
		end, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return fmt.Errorf("fin de rango inválido en %q", r)
		}
	}
	return nil
}

const defaultMaxFetchBytes int64 = 10 * 1024 * 1024 // Fix I45: tope 10 MiB por defecto

func runFetch(args []string, stdout, stderr io.Writer) int {
	var rangeHdr, targetURL string
	method := http.MethodGet
	includeHeaders := false
	maxBytes := defaultMaxFetchBytes

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			fmt.Fprintln(stderr, "Uso: strm-forge --fetch [--head] [--include] [--range bytes=0-1023] [--max-bytes N] <url>")
			return 0
		case "--head":
			method = http.MethodHead
		case "--include":
			includeHeaders = true
		case "--range":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "--range requiere un valor (ej. bytes=0-1023)")
				return 1
			}
			i++
			if err := validateByteRange(args[i]); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			rangeHdr = args[i]
		case "--max-bytes":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "--max-bytes requiere un entero > 0")
				return 1
			}
			i++
			v, err := strconv.ParseInt(args[i], 10, 64)
			if err != nil || v <= 0 {
				fmt.Fprintf(stderr, "--max-bytes inválido %q (debe ser > 0)\n", args[i])
				return 1
			}
			maxBytes = v
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(stderr, "flag desconocido: %s\n", args[i])
				return 1
			}
			if targetURL != "" {
				fmt.Fprintln(stderr, "solo se acepta una URL destino")
				return 1
			}
			targetURL = args[i]
		}
	}
	if targetURL == "" {
		fmt.Fprintln(stderr, "falta la URL destino")
		return 1
	}

	req, err := http.NewRequest(method, targetURL, nil)
	if err != nil {
		fmt.Fprintf(stderr, "request inválido: %v\n", err)
		return 1
	}
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
	}

	// Fix C11: no seguir redirects automáticamente (reporta 302 literal si ocurre)
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "error ejecutando fetch: %v\n", err)
		return 1
	}
	defer resp.Body.Close()

	if method != http.MethodHead {
		if _, copyErr := io.CopyN(io.Discard, resp.Body, maxBytes); copyErr != nil && !errors.Is(copyErr, io.EOF) {
			fmt.Fprintf(stderr, "error leyendo cuerpo de respuesta: %v\n", copyErr)
			return 1
		}
	}

	fmt.Fprintf(stdout, "%d\n", resp.StatusCode)
	if includeHeaders {
		for k, vals := range resp.Header {
			for _, v := range vals {
				fmt.Fprintf(stdout, "%s: %s\n", k, v)
			}
		}
	}
	return 0
}

func resolveMasterKey(raw string) ([]byte, error) {
	if raw == "" {
		return nil, errors.New("STRM_MASTER_KEY es obligatoria")
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	r := hkdf.New(sha256.New, []byte(raw), []byte("strm-forge-v1-salt"), []byte("aes-256-gcm-master"))
	key := make([]byte, 32)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	return key, nil
}

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--help" || os.Args[1] == "-h") {
		fmt.Fprintln(os.Stdout, "Uso: strm-forge [--help | --healthcheck | --seed-test-content <backend> <uri> | --fetch <flags> <url>]")
		fmt.Fprintln(os.Stdout, "  --help              Muestra esta ayuda")
		fmt.Fprintln(os.Stdout, "  --healthcheck       Verifica /healthz del servidor en STRM_INTERNAL_LISTEN")
		fmt.Fprintln(os.Stdout, "  --seed-test-content Siembra contenido de prueba y emite URL firmada (requiere STRM_PUBLIC_URL, STRM_MASTER_KEY, STRM_RESOLVE_SIGNING_KEYS)")
		fmt.Fprintln(os.Stdout, "  --fetch             Cliente HTTP CI-only (no sigue redirects, --head, --range)")
		os.Exit(0)
	}

	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		os.Exit(runHealthcheck(os.Getenv("STRM_INTERNAL_LISTEN")))
	}

	if len(os.Args) > 1 && os.Args[1] == "--seed-test-content" {
		if len(os.Args) >= 3 && os.Args[2] == "--help" {
			fmt.Fprintln(os.Stderr, "Uso: STRM_SEED_INTERNAL_URL=http://127.0.0.1:8080 strm-forge --seed-test-content <backend_id> <uri>")
			os.Exit(0)
		}
		if len(os.Args) < 4 {
			fmt.Fprintln(os.Stderr, "Uso: STRM_SEED_INTERNAL_URL=http://127.0.0.1:8080 strm-forge --seed-test-content <backend_id> <uri>")
			os.Exit(1)
		}
		os.Exit(runSeedTestContent(os.Args[2], os.Args[3]))
	}

	if len(os.Args) > 1 && os.Args[1] == "--fetch" {
		os.Exit(runFetch(os.Args[2:], os.Stdout, os.Stderr))
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.LoadFromEnv()
	if err != nil {
		logger.Error("error cargando configuración", "err", err)
		os.Exit(1)
	}

	masterKey, err := resolveMasterKey(cfg.RawMasterKey)
	if err != nil {
		logger.Error("STRM_MASTER_KEY inválida", "err", err)
		os.Exit(1)
	}
	if len(masterKey) != 32 {
		logger.Error("STRM_MASTER_KEY debe derivar 32 bytes", "len", len(masterKey))
		os.Exit(1)
	}

	if _, err := api.NewHMACSigner(cfg.SigningKeys, cfg.ActiveKID); err != nil {
		logger.Error("error inicializando HMACSigner", "err", err)
		os.Exit(1)
	}

	conn, err := db.OpenWAL(cfg.DatabaseDSN())
	if err != nil {
		logger.Error("error abriendo SQLite WAL", "err", err)
		os.Exit(1)
	}
	defer conn.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		if err := conn.PingContext(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"degraded"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	listenAddr := cfg.ResolveHTTPListenAddr()
	if cfg.EnableEmbeddedCaddy {
		logger.Info("Caddy embebido se cableará en Prompt 3; sirviendo plano interno fail-closed", "upstream", cfg.InternalUpstreamAddr())
	}

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("strm-forge skeleton iniciado", "listen", listenAddr, "public_url", cfg.PublicURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("error en servidor HTTP", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("error apagando servidor HTTP", "err", err)
	}
}
