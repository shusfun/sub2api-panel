package platform

import (
	"context"
	"crypto/tls"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisPrefix namespaces every Redis key owned by sub2api-panel so shared
// Redis instances (e.g. 1Panel) can enforce strict ACL key-pattern isolation.
const RedisPrefix = "sub2api-panel:"

// KV is the minimal prefixed key-value interface used for TTL-bounded runtime
// state (encrypted sessions, single-use challenges, replay nonces, etc.).
// Implementations must never flush or touch keys outside RedisPrefix.
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	// SetXX overwrites key only if it still exists, reporting whether it did.
	SetXX(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	GetDel(ctx context.Context, key string) (string, bool, error)
	Del(ctx context.Context, keys ...string) error
	Ping(ctx context.Context) error
	Close() error
}

type redisKV struct {
	client *redis.Client
}

// OpenRedis connects to a Redis instance using a redis:// or rediss:// URL,
// enforces TLS >= 1.2 when TLS is enabled, and verifies reachability & ACL
// with Ping before returning.
func OpenRedis(ctx context.Context, rawURL string) (KV, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("redis url is empty")
	}
	opts, err := redis.ParseURL(trimmed)
	if err != nil {
		return nil, errors.New("invalid redis url")
	}
	if opts.TLSConfig != nil {
		opts.TLSConfig = opts.TLSConfig.Clone()
		opts.TLSConfig.MinVersion = tls.VersionTLS12
	}
	opts.DialTimeout = 3 * time.Second
	opts.ReadTimeout = 2 * time.Second
	opts.WriteTimeout = 2 * time.Second
	opts.PoolTimeout = 3 * time.Second

	client := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return &redisKV{client: client}, nil
}

func (r *redisKV) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := r.client.Get(ctx, RedisPrefix+key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (r *redisKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return r.client.Set(ctx, RedisPrefix+key, value, ttl).Err()
}

func (r *redisKV) SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	return r.client.SetNX(ctx, RedisPrefix+key, value, ttl).Result()
}

func (r *redisKV) SetXX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	return r.client.SetXX(ctx, RedisPrefix+key, value, ttl).Result()
}

func (r *redisKV) GetDel(ctx context.Context, key string) (string, bool, error) {
	v, err := r.client.GetDel(ctx, RedisPrefix+key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (r *redisKV) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = RedisPrefix + k
	}
	return r.client.Del(ctx, full...).Err()
}

func (r *redisKV) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

func (r *redisKV) Close() error {
	return r.client.Close()
}

var incrWindowScript = redis.NewScript(`
if redis.call("SET", KEYS[1], 0, "PX", ARGV[1], "NX") then
  return redis.call("INCR", KEYS[1])
end
if redis.call("PTTL", KEYS[1]) == -1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return redis.call("INCR", KEYS[1])
`)

// IncrWindow atomically increments a prefixed fixed-window counter and sets its
// TTL on first increment so idle keys expire automatically.
func (r *redisKV) IncrWindow(ctx context.Context, key string, window time.Duration) (int64, error) {
	if window <= 0 {
		window = time.Minute
	}
	ms := window.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return incrWindowScript.Run(ctx, r.client, []string{RedisPrefix + key}, ms).Int64()
}
