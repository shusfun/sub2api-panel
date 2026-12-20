package standalone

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

// RateRule defines a fixed-window rate limit rule scoped by key prefix.
type RateRule struct {
	Scope  string
	Limit  int64
	Window time.Duration
}

type memRateBucket struct {
	count   int64
	expires time.Time
}

// RateLimiter enforces fixed-window limits using Redis atomic IncrWindow when
// available, falling back to a strictly bounded in-memory map otherwise.
type RateLimiter struct {
	kv    platform.KV
	nowFn func() time.Time

	mu      sync.Mutex
	buckets map[string]memRateBucket
}

// NewRateLimiter constructs a shared standalone rate limiter.
func NewRateLimiter(kv platform.KV, nowFn func() time.Time) *RateLimiter {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &RateLimiter{
		kv:      kv,
		nowFn:   nowFn,
		buckets: make(map[string]memRateBucket),
	}
}

func hashRateIdentifier(raw string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(raw))))
	return hex.EncodeToString(sum[:16])
}

// Allow checks and increments the bucket for rule and identifier.
func (l *RateLimiter) Allow(ctx context.Context, rule RateRule, identifier string) error {
	if l == nil || strings.TrimSpace(identifier) == "" {
		return nil
	}
	key := rateLimitKeyPrefix + rule.Scope + ":" + hashRateIdentifier(identifier)
	if ck, ok := l.kv.(counterKV); ok && l.kv != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		count, err := ck.IncrWindow(kvCtx, key, rule.Window)
		if err != nil {
			// Fail closed on limiter backend outage to avoid brute-force bypass.
			return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		if count > rule.Limit {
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
		l.buckets[key] = memRateBucket{count: 1, expires: now.Add(rule.Window)}
		return nil
	}
	b.count++
	l.buckets[key] = b
	if b.count > rule.Limit {
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	}
	return nil
}

// CheckIPEmail enforces both IP-scoped and email-scoped rate limits.
func (l *RateLimiter) CheckIPEmail(ctx context.Context, ipRule, emailRule RateRule, ip, email string) error {
	if err := l.Allow(ctx, ipRule, ip); err != nil {
		return err
	}
	return l.Allow(ctx, emailRule, email)
}
