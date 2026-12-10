package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	minHMACKeyBytes = 16
	maxSkewSeconds  = 300
	maxAttemptCap   = 5
)

type HMACSigner struct {
	keys      map[string][]byte
	activeKID string
}

// NewHMACSigner valida en construcción longitud >= 16 bytes y presencia de activeKID (Fix C4).
func NewHMACSigner(keys map[string][]byte, activeKID string) (*HMACSigner, error) {
	if len(keys) == 0 {
		return nil, errors.New("se requiere al menos una clave HMAC")
	}
	if activeKID == "" {
		return nil, errors.New("activeKID no puede estar vacío")
	}
	if _, ok := keys[activeKID]; !ok {
		return nil, fmt.Errorf("activeKID %q no existe en keys", activeKID)
	}
	cloned := make(map[string][]byte, len(keys))
	for kid, secret := range keys {
		if len(secret) < minHMACKeyBytes {
			return nil, fmt.Errorf("clave HMAC %q demasiado corta (%d bytes; mínimo %d)", kid, len(secret), minHMACKeyBytes)
		}
		buf := make([]byte, len(secret))
		copy(buf, secret)
		cloned[kid] = buf
	}
	return &HMACSigner{keys: cloned, activeKID: activeKID}, nil
}

func (s *HMACSigner) Sign(contentID string, expUnix int64, attempt int) (string, string) {
	payload := fmt.Sprintf("%s|%d|%d|%s", contentID, expUnix, attempt, s.activeKID)
	mac := hmac.New(sha256.New, s.keys[s.activeKID])
	_, _ = mac.Write([]byte(payload))
	return s.activeKID, base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *HMACSigner) Verify(kid, contentID, expStr, sigStr string, attempt int, now time.Time) (bool, string) {
	if attempt < 1 || attempt > maxAttemptCap {
		return false, "attempt fuera de rango [1..5]"
	}
	secret, ok := s.keys[kid]
	if !ok || len(secret) < minHMACKeyBytes {
		return false, "kid desconocido o clave inválida"
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return false, "exp inválido"
	}
	if now.Unix() > exp+maxSkewSeconds {
		return false, "firma expirada"
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sigStr)
	if err != nil {
		return false, "sig base64 inválido"
	}
	payload := fmt.Sprintf("%s|%d|%d|%s", contentID, exp, attempt, kid)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	if !hmac.Equal(gotSig, mac.Sum(nil)) {
		return false, "firma HMAC no coincide"
	}
	return true, "ok"
}
