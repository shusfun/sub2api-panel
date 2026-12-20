package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
)

const (
	rateLimitKeyPrefix = "standalone:rl:"
	maxMemRateBuckets  = 8192
)

// counterKV is optionally implemented by Redis-backed platform.KV.
type counterKV interface {
	IncrWindow(ctx context.Context, key string, window time.Duration) (int64, error)
}

type rateRule struct {
	scope  string
	limit  int64
	window time.Duration
}

var (
	rlLoginIP      = rateRule{scope: "login:ip", limit: 30, window: time.Minute}
	rlLoginEmail   = rateRule{scope: "login:email", limit: 10, window: time.Minute}
	rl2FAIP        = rateRule{scope: "2fa:ip", limit: 20, window: time.Minute}
	rlSendCodeIP   = rateRule{scope: "sendcode:ip", limit: 10, window: time.Minute}
	rlSendCodeMail = rateRule{scope: "sendcode:email", limit: 3, window: time.Minute}
	rlForgotIP     = rateRule{scope: "forgot:ip", limit: 10, window: time.Minute}
	rlForgotMail   = rateRule{scope: "forgot:email", limit: 3, window: time.Minute}
)

type memRateBucket struct {
	count   int64
	expires time.Time
}

// rateLimiter enforces fixed-window limits using Redis atomic IncrWindow when
// available, falling back to a strictly bounded in-memory map otherwise.
type rateLimiter struct {
	kv    platform.KV
	nowFn func() time.Time

	mu      sync.Mutex
	buckets map[string]memRateBucket
}

func newRateLimiter(kv platform.KV, nowFn func() time.Time) *rateLimiter {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &rateLimiter{
		kv:      kv,
		nowFn:   nowFn,
		buckets: make(map[string]memRateBucket),
	}
}

func hashIdentifier(raw string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(raw))))
	return hex.EncodeToString(sum[:16])
}

func (l *rateLimiter) Allow(ctx context.Context, rule rateRule, identifier string) error {
	if strings.TrimSpace(identifier) == "" {
		return nil
	}
	key := rateLimitKeyPrefix + rule.scope + ":" + hashIdentifier(identifier)
	if ck, ok := l.kv.(counterKV); ok && l.kv != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		count, err := ck.IncrWindow(kvCtx, key, rule.window)
		if err != nil {
			// Fail closed on limiter backend outage to avoid brute-force bypass.
			return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		if count > rule.limit {
			return platform.Fail(http.StatusTooManyRequests, "rate_limited")
		}
		return nil
	}
	now := l.nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, exists := l.buckets[key]
	if !exists || !b.expires.After(now) {
		if !exists && len(l.buckets) >= maxMemRateBuckets {
			for k, v := range l.buckets {
				if !v.expires.After(now) {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= maxMemRateBuckets {
				return platform.Fail(http.StatusTooManyRequests, "rate_limited")
			}
		}
		l.buckets[key] = memRateBucket{count: 1, expires: now.Add(rule.window)}
		return nil
	}
	b.count++
	l.buckets[key] = b
	if b.count > rule.limit {
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	}
	return nil
}

func (l *rateLimiter) CheckIPEmail(ctx context.Context, ipRule, emailRule rateRule, ip, email string) error {
	if err := l.Allow(ctx, ipRule, ip); err != nil {
		return err
	}
	return l.Allow(ctx, emailRule, email)
}
