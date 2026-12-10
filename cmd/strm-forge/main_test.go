package main

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"strm-forge/internal/api"
)

func TestRunFetch_DoesNotFollowRedirect(t *testing.T) {
	t.Parallel()
	mockTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
	}))
	defer mockTarget.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, mockTarget.URL, http.StatusFound)
	}))
	defer redirector.Close()

	var out, errBuf bytes.Buffer
	code := runFetch([]string{"--range", "bytes=0-1023", redirector.URL}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("runFetch falló: %s", errBuf.String())
	}
	if got := strings.TrimSpace(out.String()); got != "302" {
		t.Fatalf("esperaba 302 (sin seguir redirects), got %q", got)
	}
}

func TestRunFetch_HeadAndIncludeHeaders(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("esperaba HEAD, got %s", r.Method)
			http.Error(w, "wrong method", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", "bytes 0-1023/4194304")
		w.Header().Set("Content-Length", "4194304")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var out, errBuf bytes.Buffer
	code := runFetch([]string{"--head", "--include", srv.URL}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("runFetch --head --include falló: %s", errBuf.String())
	}
	lower := strings.ToLower(out.String())
	if !strings.HasPrefix(lower, "200\n") ||
		!strings.Contains(lower, "content-range: bytes 0-1023/4194304") ||
		!strings.Contains(lower, "content-length: 4194304") {
		t.Fatalf("salida inesperada de --head --include:\n%s", out.String())
	}
}

func TestRunFetch_HeadWithRange(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.Header.Get("Range") != "bytes=0-1023" {
			t.Errorf("esperaba HEAD con Range=bytes=0-1023, got %s range=%q", r.Method, r.Header.Get("Range"))
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Length", "4194304")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var out, errBuf bytes.Buffer
	if code := runFetch([]string{"--head", "--include", "--range", "bytes=0-1023", srv.URL}, &out, &errBuf); code != 0 {
		t.Fatalf("runFetch --head --range falló: %s", errBuf.String())
	}
	if !strings.Contains(strings.ToLower(out.String()), "content-length: 4194304") {
		t.Fatalf("esperaba Content-Length en HEAD+Range, got:\n%s", out.String())
	}
}

func TestRunFetch_MaxBytesCap(t *testing.T) {
	t.Parallel()
	chunk := bytes.Repeat([]byte("A"), 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "65536")
		w.WriteHeader(http.StatusOK)
		for i := 0; i < 64 && r.Context().Err() == nil; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	var out, errBuf bytes.Buffer
	if code := runFetch([]string{"--max-bytes", "1024", srv.URL}, &out, &errBuf); code != 0 {
		t.Fatalf("runFetch --max-bytes falló: %s", errBuf.String())
	}
	if got := strings.TrimSpace(out.String()); got != "200" {
		t.Fatalf("esperaba status 200 bajo --max-bytes, got %q", got)
	}
	if code := runFetch([]string{"--max-bytes", "0", srv.URL}, &out, &errBuf); code == 0 {
		t.Fatal("Fix I45: esperaba error con --max-bytes 0")
	}
	if code := runFetch([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("Fix I57: --help debe retornar exit 0, got %d", code)
	}
}

func TestRunSeedTestContent_Unit(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runSeedTestContentWithWriters("nas/bad", "http://nas-mock/test.mkv", &out, &errBuf); code == 0 {
		t.Fatal("esperaba rechazo para backend_id inválido")
	}

	secret := base64.StdEncoding.EncodeToString([]byte("secret-de-32-bytes-muy-seguro!!"))
	t.Setenv("STRM_MASTER_KEY", secret)
	t.Setenv("STRM_DB_PATH", filepath.Join(t.TempDir(), "ci-seed.db"))
	t.Setenv("STRM_PUBLIC_URL", "https://stream.midominio.dev")
	t.Setenv("STRM_RESOLVE_SIGNING_KEYS", "v1:"+secret)
	t.Setenv("STRM_RESOLVE_ACTIVE_KID", "v1")
	t.Setenv("STRM_SEED_INTERNAL_URL", "http://127.0.0.1:8080")

	if code := runSeedTestContentWithWriters("nas-x", "not-a-url", &out, &errBuf); code == 0 {
		t.Fatal("Fix I62: esperaba rechazo para URI sin esquema/host")
	}

	out.Reset()
	errBuf.Reset()
	if code := runSeedTestContentWithWriters("nas-206", "http://nas-mock-206/test.mkv", &out, &errBuf); code != 0 {
		t.Fatalf("runSeedTestContentWithWriters falló: %s", errBuf.String())
	}
	urlOut := strings.TrimSpace(out.String())
	parsed, err := url.Parse(urlOut)
	if err != nil || !strings.HasPrefix(urlOut, "http://127.0.0.1:8080/resolve/test_nas-206?") {
		t.Fatalf("URL seed inesperada: %q (err=%v)", urlOut, err)
	}
	rawSecret, _ := base64.StdEncoding.DecodeString(secret)
	verifier, err := api.NewHMACSigner(map[string][]byte{"v1": rawSecret}, "v1")
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	if ok, reason := verifier.Verify(q.Get("kid"), "test_nas-206", q.Get("exp"), q.Get("sig"), 1, time.Now()); !ok {
		t.Fatalf("Fix I65: firma emitida por --seed-test-content no verifica: %s", reason)
	}
}

func TestResolveHealthcheckURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "vacio", raw: "", want: "http://127.0.0.1:8080/healthz"},
		{name: "wildcard_v4", raw: "0.0.0.0:8080", want: "http://127.0.0.1:8080/healthz"},
		{name: "wildcard_v6", raw: "[::]:8080", want: "http://127.0.0.1:8080/healthz"},
		{name: "ip_explicita", raw: "192.168.1.10:8080", want: "http://192.168.1.10:8080/healthz"},
		{name: "sin_puerto", raw: "127.0.0.1", wantErr: true},
	}
	for _, tc := range cases {
		got, err := resolveHealthcheckURL(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%s: err=%v wantErr=%v", tc.name, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}
