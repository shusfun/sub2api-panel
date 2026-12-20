package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

const (
	InitTokenTTL         = 30 * time.Minute
	initTokenKeyPrefix   = "init:bootstrap:"
	maxMemInitTokens     = 16
)

type initTokenRecord struct {
	Expires int64 `json:"exp"`
}

// InitTokens manages single-use, 30-minute bootstrap tokens used when no Operator
// exists yet to create the first owner account with mandatory TOTP binding.
// Tokens are stored keyed by their SHA-256 digest so wrong guesses cannot burn a valid token.
type InitTokens struct {
	mu     sync.Mutex
	tokens map[string]initTokenRecord
	kv     KV
}

func NewInitTokens(kv KV) *InitTokens {
	return &InitTokens{
		tokens: make(map[string]initTokenRecord),
		kv:     kv,
	}
}

func initTokenHash(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

// Issue generates and stores a fresh single-use initialization token valid for InitTokenTTL.
func (t *InitTokens) Issue(ctx context.Context, now time.Time) (string, time.Time, error) {
	raw := RandomToken()
	expiresAt := now.Add(InitTokenTTL)
	digest := initTokenHash(raw)
	if t.kv != nil {
		payload, err := json.Marshal(initTokenRecord{Expires: expiresAt.UnixNano()})
		if err != nil {
			return "", time.Time{}, err
		}
		kctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := t.kv.Set(kctx, initTokenKeyPrefix+digest, string(payload), InitTokenTTL); err != nil {
			return "", time.Time{}, Fail(503, "service_unavailable")
		}
		return raw, expiresAt, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, rec := range t.tokens {
		if !time.Unix(0, rec.Expires).After(now) {
			delete(t.tokens, k)
		}
	}
	if len(t.tokens) >= maxMemInitTokens {
		return "", time.Time{}, Fail(429, "rate_limited")
	}
	t.tokens[digest] = initTokenRecord{Expires: expiresAt.UnixNano()}
	return raw, expiresAt, nil
}

// Consume atomically verifies and invalidates a bootstrap initialization token.
// Invalid tokens fail with 403 init_token_invalid without consuming valid tokens.
func (t *InitTokens) Consume(ctx context.Context, raw string, now time.Time) error {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 16 || len(trimmed) > 256 {
		return Fail(403, "init_token_invalid")
	}
	digest := initTokenHash(trimmed)
	if t.kv != nil {
		kctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		val, ok, err := t.kv.GetDel(kctx, initTokenKeyPrefix+digest)
		if err != nil {
			return Fail(503, "service_unavailable")
		}
		if !ok {
			return Fail(403, "init_token_invalid")
		}
		var rec initTokenRecord
		if err := json.Unmarshal([]byte(val), &rec); err != nil {
			return Fail(403, "init_token_invalid")
		}
		if !time.Unix(0, rec.Expires).After(now) {
			return Fail(403, "init_token_expired")
		}
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	rec, ok := t.tokens[digest]
	if !ok {
		return Fail(403, "init_token_invalid")
	}
	delete(t.tokens, digest)
	if !time.Unix(0, rec.Expires).After(now) {
		return Fail(403, "init_token_expired")
	}
	return nil
}

// RevokeAll clears all in-memory tokens (used after bootstrap completes).
func (t *InitTokens) RevokeAll() {
	t.mu.Lock()
	clear(t.tokens)
	t.mu.Unlock()
}
