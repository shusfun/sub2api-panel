package gatehub

import (
	"context"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
)

const maxMemKVEntries = 16384

type memEntry struct {
	value   string
	expires time.Time
}

// memKV is a bounded in-memory TTL fallback used only when Redis is not configured
// (e.g. local standalone mode or unit tests). Production multi-instance deployments
// must pass the Redis-backed platform.KV.
type memKV struct {
	mu      sync.Mutex
	entries map[string]memEntry
	nowFn   func() time.Time
}

func newMemKV(nowFn func() time.Time) platform.KV {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &memKV{
		entries: map[string]memEntry{},
		nowFn:   nowFn,
	}
}

func (m *memKV) pruneLocked(now time.Time) {
	for k, e := range m.entries {
		if !e.expires.IsZero() && !now.Before(e.expires) {
			delete(m.entries, k)
		}
	}
}

func (m *memKV) Get(_ context.Context, key string) (string, bool, error) {
	now := m.nowFn()
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key]
	if !ok {
		return "", false, nil
	}
	if !e.expires.IsZero() && !now.Before(e.expires) {
		delete(m.entries, key)
		return "", false, nil
	}
	return e.value, true, nil
}

func (m *memKV) Set(_ context.Context, key, value string, ttl time.Duration) error {
	now := m.nowFn()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.entries) >= maxMemKVEntries {
		m.pruneLocked(now)
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	m.entries[key] = memEntry{value: value, expires: exp}
	return nil
}

func (m *memKV) SetNX(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	now := m.nowFn()
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[key]; ok && (e.expires.IsZero() || now.Before(e.expires)) {
		return false, nil
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	m.entries[key] = memEntry{value: value, expires: exp}
	return true, nil
}

func (m *memKV) SetXX(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	now := m.nowFn()
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[key]; !ok || (!e.expires.IsZero() && !now.Before(e.expires)) {
		return false, nil
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	m.entries[key] = memEntry{value: value, expires: exp}
	return true, nil
}

func (m *memKV) GetDel(_ context.Context, key string) (string, bool, error) {
	now := m.nowFn()
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key]
	if !ok {
		return "", false, nil
	}
	delete(m.entries, key)
	if !e.expires.IsZero() && !now.Before(e.expires) {
		return "", false, nil
	}
	return e.value, true, nil
}

func (m *memKV) Del(_ context.Context, keys ...string) error {
	m.mu.Lock()
	for _, k := range keys {
		delete(m.entries, k)
	}
	m.mu.Unlock()
	return nil
}

func (m *memKV) Ping(context.Context) error { return nil }
func (m *memKV) Close() error               { return nil }
