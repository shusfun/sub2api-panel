package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
)

const (
	challengeKeyPrefix   = "standalone:challenge:"
	challengeTTL         = 5 * time.Minute
	maxMemoryChallenges  = 4096
	challengeKind2FA     = "2fa"
	challengeKindPasskey = "passkey"
	challengeKindOAuth   = "oauth"
)

type storedCookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// challengePayload holds sealed, single-use server-side continuation state.
// None of its fields are ever exposed in HTTP responses or logs.
type challengePayload struct {
	Kind         string         `json:"kind"`
	TempToken    string         `json:"temp_token,omitempty"`
	SessionToken string         `json:"session_token,omitempty"`
	Provider     string         `json:"provider,omitempty"`
	Remember     bool           `json:"remember,omitempty"`
	Redirect     string         `json:"redirect,omitempty"`
	Cookies      []storedCookie `json:"cookies,omitempty"`
	ExpiresNano  int64          `json:"exp"`
}

type memChallengeEntry struct {
	sealed  string
	expires time.Time
}

// challengeStore stores single-use auth challenges in Redis under
// sub2api-panel:standalone:challenge:<id> (via platform.KV prefixing) with 5 min TTL
// and GetDel semantics. A bounded in-memory map is used only when kv == nil (unit tests).
type challengeStore struct {
	kv    platform.KV
	box   *platform.SecretBox
	nowFn func() time.Time

	mu     sync.Mutex
	memory map[string]memChallengeEntry
}

func newChallengeStore(kv platform.KV, box *platform.SecretBox, nowFn func() time.Time) *challengeStore {
	if box == nil {
		box = platform.NewSecretBox("")
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &challengeStore{
		kv:     kv,
		box:    box,
		nowFn:  nowFn,
		memory: make(map[string]memChallengeEntry),
	}
}

func (c *challengeStore) Save(ctx context.Context, payload challengePayload) (string, error) {
	now := c.nowFn()
	id := platform.RandomToken()
	key := challengeKeyPrefix + id
	payload.ExpiresNano = now.Add(challengeTTL).UnixNano()
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", platform.Fail(http.StatusInternalServerError, "official_unavailable")
	}
	sealed := base64.RawStdEncoding.EncodeToString([]byte(c.box.Seal(key, raw)))
	if c.kv != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := c.kv.Set(kvCtx, key, sealed, challengeTTL); err != nil {
			return "", platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		return id, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for cid, entry := range c.memory {
		if !entry.expires.After(now) {
			delete(c.memory, cid)
		}
	}
	if len(c.memory) >= maxMemoryChallenges {
		return "", platform.Fail(http.StatusTooManyRequests, "rate_limited")
	}
	c.memory[id] = memChallengeEntry{sealed: sealed, expires: now.Add(challengeTTL)}
	return id, nil
}

// Take atomically fetches and deletes the challenge identified by id.
// Missing, malformed, expired, or wrong-kind challenges return 401 challenge_expired.
func (c *challengeStore) Take(ctx context.Context, id, wantKind string) (challengePayload, error) {
	return c.load(ctx, id, wantKind, true)
}

// Peek fetches the challenge identified by id without deleting it.
// Missing, malformed, expired, or wrong-kind challenges return 401 challenge_expired.
func (c *challengeStore) Peek(ctx context.Context, id, wantKind string) (challengePayload, error) {
	return c.load(ctx, id, wantKind, false)
}

// Update replaces an existing unexpired challenge in place without extending its expiry.
// Returns 401 challenge_expired if the challenge no longer exists or has already expired.
func (c *challengeStore) Update(ctx context.Context, id string, payload challengePayload) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || len(trimmed) > 128 || strings.ContainsAny(trimmed, " \t\r\n/:") {
		return platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	now := c.nowFn()
	rem := time.Unix(0, payload.ExpiresNano).Sub(now)
	if rem <= 0 {
		return platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	key := challengeKeyPrefix + trimmed
	raw, err := json.Marshal(payload)
	if err != nil {
		return platform.Fail(http.StatusInternalServerError, "official_unavailable")
	}
	sealed := base64.RawStdEncoding.EncodeToString([]byte(c.box.Seal(key, raw)))
	if c.kv != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, ok, err := c.kv.Get(kvCtx, key)
		if err != nil {
			return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		if !ok {
			return platform.Fail(http.StatusUnauthorized, "challenge_expired")
		}
		if err := c.kv.Set(kvCtx, key, sealed, rem); err != nil {
			return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.memory[trimmed]
	if !ok || !entry.expires.After(now) {
		delete(c.memory, trimmed)
		return platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	c.memory[trimmed] = memChallengeEntry{sealed: sealed, expires: time.Unix(0, payload.ExpiresNano)}
	return nil
}

func (c *challengeStore) load(ctx context.Context, id, wantKind string, consume bool) (challengePayload, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || len(trimmed) > 128 || strings.ContainsAny(trimmed, " \t\r\n/:") {
		return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	now := c.nowFn()
	key := challengeKeyPrefix + trimmed
	var sealed string
	if c.kv != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var (
			val string
			ok  bool
			err error
		)
		if consume {
			val, ok, err = c.kv.GetDel(kvCtx, key)
		} else {
			val, ok, err = c.kv.Get(kvCtx, key)
		}
		if err != nil {
			return challengePayload{}, platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		if !ok {
			return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
		}
		sealed = val
	} else {
		c.mu.Lock()
		entry, ok := c.memory[trimmed]
		if consume || !ok || !entry.expires.After(now) {
			delete(c.memory, trimmed)
		}
		c.mu.Unlock()
		if !ok || !entry.expires.After(now) {
			return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
		}
		sealed = entry.sealed
	}
	decoded, err := base64.RawStdEncoding.DecodeString(sealed)
	if err != nil {
		return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	plain, err := c.box.Open(key, string(decoded))
	if err != nil {
		return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	var payload challengePayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	if !time.Unix(0, payload.ExpiresNano).After(now) {
		return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	if wantKind != "" && payload.Kind != wantKind {
		return challengePayload{}, platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	return payload, nil
}
