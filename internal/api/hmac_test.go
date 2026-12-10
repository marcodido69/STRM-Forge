package api

import (
	"strconv"
	"testing"
	"time"
)

func TestNewHMACSigner_RejectsEmptyAndShortKeys(t *testing.T) {
	t.Parallel()
	if _, err := NewHMACSigner(nil, "v1"); err == nil {
		t.Fatal("esperaba error con mapa de claves vacío")
	}
	if _, err := NewHMACSigner(map[string][]byte{"v1": []byte("corto")}, "v1"); err == nil {
		t.Fatal("esperaba error con clave menor a 16 bytes")
	}
	if _, err := NewHMACSigner(map[string][]byte{"v1": []byte("1234567890abcdef")}, ""); err == nil {
		t.Fatal("esperaba error con activeKID vacío")
	}
}

func TestHMACSigner_SignAndVerifyRoundTrip(t *testing.T) {
	t.Parallel()
	signer, err := NewHMACSigner(map[string][]byte{"v1": []byte("secret-de-32-bytes-muy-seguro!!")}, "v1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	exp := now.Add(time.Hour).Unix()
	kid, sig := signer.Sign("movie_42", exp, 1)

	if ok, reason := signer.Verify(kid, "movie_42", "9999999999", sig, 1, now); ok {
		t.Fatalf("exp manipulado no debería verificar: %s", reason)
	}
	if ok, reason := signer.Verify(kid, "movie_42", strconv.FormatInt(exp, 10), sig, 6, now); ok {
		t.Fatalf("attempt > 5 debería fallar: %s", reason)
	}
	if ok, reason := signer.Verify(kid, "movie_42", strconv.FormatInt(exp, 10), sig, 1, now); !ok {
		t.Fatalf("firma válida falló: %s", reason)
	}
}
