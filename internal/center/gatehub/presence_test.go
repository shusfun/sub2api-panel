package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

type recordingPrefixedKV struct {
	mu      sync.Mutex
	inner   platform.KV
	keys    []string
	failGet bool
}

func (k *recordingPrefixedKV) Get(ctx context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	k.keys = append(k.keys, platform.RedisPrefix+key)
	fail := k.failGet
	k.mu.Unlock()
	if fail {
		return "", false, errors.New("kv down")
	}
	return k.inner.Get(ctx, key)
}

func (k *recordingPrefixedKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	k.mu.Lock()
	k.keys = append(k.keys, platform.RedisPrefix+key)
	k.mu.Unlock()
	return k.inner.Set(ctx, key, value, ttl)
}

func (k *recordingPrefixedKV) SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	k.mu.Lock()
	k.keys = append(k.keys, platform.RedisPrefix+key)
	k.mu.Unlock()
	return k.inner.SetNX(ctx, key, value, ttl)
}

func (k *recordingPrefixedKV) GetDel(ctx context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	k.keys = append(k.keys, platform.RedisPrefix+key)
	k.mu.Unlock()
	return k.inner.GetDel(ctx, key)
}

func (k *recordingPrefixedKV) Del(ctx context.Context, keys ...string) error {
	return k.inner.Del(ctx, keys...)
}

func (k *recordingPrefixedKV) Ping(ctx context.Context) error { return k.inner.Ping(ctx) }
func (k *recordingPrefixedKV) Close() error                  { return k.inner.Close() }

func newPresenceTestHub(t *testing.T, kv platform.KV) (*Hub, *memStore, *testClock, *httptest.Server) {
	t.Helper()
	store := newMemStore()
	clock := &testClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	hub, err := NewHub(Options{
		Store:   store,
		KV:      kv,
		DataDir: t.TempDir(),
		Version: "test",
		NowFn:   clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return hub, store, clock, srv
}

func pairAndHeartbeat(t *testing.T, hub *Hub, srvURL string, clock *testClock, siteName string) (fleetproto.PairResult, string, fleetproto.Heartbeat) {
	t.Helper()
	rawTok, err := hub.CreatePairToken(context.Background(), siteName, siteName+".example", "ap", nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, srvURL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     rawTok,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pair failed: %d", resp.StatusCode)
	}

	resp = postJSON(t, srvURL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	sig := ed25519.Sign(priv, []byte(ch.Challenge))
	resp = postJSON(t, srvURL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(sig),
	})
	var authRes fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auth failed: %d", resp.StatusCode)
	}

	full := fleetproto.Heartbeat{
		Protocol:       fleetproto.HeartbeatProtocol,
		Full:           true,
		Version:        "0.9.0",
		Arch:           "amd64",
		Hostname:       siteName,
		DeployMode:     "gate",
		Sub2APIVersion: "0.2.25",
		Health:         &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: clock.Now()},
	}
	full.Digest, _ = fleetproto.HeartbeatDigest(full)
	resp = postJSON(t, srvURL+"/api/v1/gate/heartbeat", authRes.Token, full)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("full heartbeat failed: %d", resp.StatusCode)
	}
	return pr, authRes.Token, full
}

func TestPresenceLifecycleMemKVAndRedisPrefix(t *testing.T) {
	t.Run("memKV zero-write steady state and timeout", func(t *testing.T) {
		hub, store, clock, srv := newPresenceTestHub(t, nil)
		pr, token, full := pairAndHeartbeat(t, hub, srv.URL, clock, "mem-site")

		// Record DB write baseline after initial full snapshot.
		devWrites := store.deviceWrites.Load()
		siteWrites := store.siteWrites.Load()
		siteRec, err := store.GetSite(context.Background(), pr.SiteKey)
		if err != nil {
			t.Fatal(err)
		}

		// Force DB last_seen_at stale to prove online status comes strictly from KV presence.
		store.mu.Lock()
		dev := store.devices[pr.DeviceID]
		dev.LastSeenAt = clock.Now().Add(-5 * time.Hour).Unix()
		store.devices[pr.DeviceID] = dev
		store.mu.Unlock()

		// Delta heartbeat refreshes KV observation without any DB writes.
		clock.Advance(20 * time.Second)
		delta := fleetproto.Heartbeat{
			Protocol: fleetproto.HeartbeatProtocol,
			Digest:   full.Digest,
		}
		resp := postJSON(t, srv.URL+"/api/v1/gate/heartbeat", token, delta)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("delta heartbeat failed: %d", resp.StatusCode)
		}
		if store.deviceWrites.Load() != devWrites || store.siteWrites.Load() != siteWrites {
			t.Fatalf("expected zero DB writes on steady-state heartbeat")
		}

		pres := hub.Presence(context.Background(), []string{pr.DeviceID, "", pr.DeviceID, "unknown-dev"})
		if len(pres) != 2 {
			t.Fatalf("expected 2 deduplicated presence entries, got %+v", pres)
		}
		if !pres[pr.DeviceID].Online || pres[pr.DeviceID].LastSeenAt != clock.Now().Unix() {
			t.Fatalf("expected device online with live seen_at=%d, got %+v", clock.Now().Unix(), pres[pr.DeviceID])
		}
		if pres["unknown-dev"].Online || pres["unknown-dev"].LastSeenAt != 0 {
			t.Fatalf("expected unknown device offline with zero last_seen, got %+v", pres["unknown-dev"])
		}
		online, err := hub.IsSiteOnline(context.Background(), siteRec.ID)
		if err != nil || !online {
			t.Fatalf("expected IsSiteOnline=true, got online=%v err=%v", online, err)
		}

		// Advance past OfflineAfter: must flip offline even if DB last_seen_at were fresh.
		lastLive := clock.Now().Unix()
		clock.Advance(fleetproto.OfflineAfter + time.Second)
		store.mu.Lock()
		dev = store.devices[pr.DeviceID]
		dev.LastSeenAt = clock.Now().Unix()
		store.devices[pr.DeviceID] = dev
		store.mu.Unlock()

		pres = hub.Presence(context.Background(), []string{pr.DeviceID})
		if pres[pr.DeviceID].Online || pres[pr.DeviceID].LastSeenAt != lastLive {
			t.Fatalf("expected device offline after timeout with lastSeen=%d, got %+v", lastLive, pres[pr.DeviceID])
		}
		online, err = hub.IsSiteOnline(context.Background(), siteRec.ID)
		if err != nil || online {
			t.Fatalf("expected IsSiteOnline=false after timeout, got online=%v err=%v", online, err)
		}
	})

	t.Run("redis prefixed KV and fail-closed on read error", func(t *testing.T) {
		clock := &testClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
		kv := &recordingPrefixedKV{inner: newMemKV(clock.Now)}
		hub, _, clock2, srv := newPresenceTestHub(t, kv)
		clock2.mu.Lock()
		clock2.now = clock.Now()
		clock2.mu.Unlock()
		pr, _, _ := pairAndHeartbeat(t, hub, srv.URL, clock2, "redis-site")

		pres := hub.Presence(context.Background(), []string{pr.DeviceID})
		if !pres[pr.DeviceID].Online {
			t.Fatalf("expected redis-backed presence online, got %+v", pres[pr.DeviceID])
		}

		kv.mu.Lock()
		sawPrefixedObs := false
		for _, k := range kv.keys {
			if strings.HasPrefix(k, platform.RedisPrefix+"gate:obs:"+pr.DeviceID) {
				sawPrefixedObs = true
			}
		}
		kv.failGet = true
		kv.mu.Unlock()
		if !sawPrefixedObs {
			t.Fatalf("expected prefixed observation key %sgate:obs:%s, keys=%v", platform.RedisPrefix, pr.DeviceID, kv.keys)
		}

		// Fail closed on KV read error.
		pres = hub.Presence(context.Background(), []string{pr.DeviceID})
		if pres[pr.DeviceID].Online {
			t.Fatalf("expected presence fail-closed offline on KV error, got %+v", pres[pr.DeviceID])
		}
	})

	t.Run("batch size strictly bounded", func(t *testing.T) {
		hub, _, _, _ := newPresenceTestHub(t, nil)
		ids := make([]string, MaxPresenceBatch+25)
		for i := range ids {
			ids[i] = fmt.Sprintf("dev-%04d", i)
		}
		pres := hub.Presence(context.Background(), ids)
		if len(pres) != MaxPresenceBatch {
			t.Fatalf("expected batch capped at %d, got %d", MaxPresenceBatch, len(pres))
		}
	})
}
