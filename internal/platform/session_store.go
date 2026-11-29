package platform

import (
	"context"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"
)

type persistedChallenge struct {
	Expires int64  `json:"exp"`
	Key     string `json:"key,omitempty"`
	OTP     string `json:"otp,omitempty"`
}

type persistedSession struct {
	Version int         `json:"v"`
	ID      int64       `json:"id"`
	Key     []byte      `json:"key"`
	CSRF    string      `json:"csrf"`
	Created int64       `json:"created"`
	Last    int64       `json:"last"`
	Creds   Credentials `json:"creds"`
}

func (s *Sessions) sealAAD(aad string, plain []byte) []byte {
	nonce := RandomBytes(s.vault.NonceSize())
	return s.vault.Seal(nonce, nonce, plain, []byte(aad))
}

func (s *Sessions) openAAD(aad string, data []byte) ([]byte, error) {
	size := s.vault.NonceSize()
	if len(data) < size {
		return nil, Fail(401, "sign_in_required")
	}
	return s.vault.Open(nil, data[:size], data[size:], []byte(aad))
}

func sessionRedisKey(hash [32]byte) string {
	return "sess:" + hex.EncodeToString(hash[:])
}

func sessionTTL(created, last, now time.Time) time.Duration {
	absRem := created.Add(12 * time.Hour).Sub(now)
	idleRem := last.Add(30 * time.Minute).Sub(now)
	if absRem < idleRem {
		return absRem
	}
	return idleRem
}

func (s *Sessions) saveSessionLocked(active *Session, creds Credentials, now time.Time) error {
	if s.kv == nil {
		return nil
	}
	ttl := sessionTTL(active.created, active.last, now)
	if ttl <= 0 {
		return Fail(401, "sign_in_required")
	}
	pub := elliptic.Marshal(elliptic.P256(), active.key.X, active.key.Y)
	rec := persistedSession{
		Version: 1,
		ID:      active.id,
		Key:     pub,
		CSRF:    active.CSRF,
		Created: active.created.UnixNano(),
		Last:    active.last.UnixNano(),
		Creds:   creds,
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	rk := sessionRedisKey(active.hash)
	encoded := base64.RawStdEncoding.EncodeToString(s.sealAAD(rk, raw))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.kv.Set(ctx, rk, encoded, ttl); err != nil {
		return Fail(503, "service_unavailable")
	}
	active.lastSaved = now
	return nil
}

func (s *Sessions) deleteSession(hash [32]byte) {
	if s.kv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.kv.Del(ctx, sessionRedisKey(hash))
}
