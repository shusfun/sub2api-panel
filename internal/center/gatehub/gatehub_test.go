package gatehub

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

type memStore struct {
	mu            sync.Mutex
	nextSiteID    int64
	sites         map[string]SiteRecord
	siteByID      map[int64]string
	devices       map[string]DeviceRecord
	pubKeys       map[string]string
	commands      map[string]CommandRecord
	opIndex       map[string]string
	siteWrites    atomic.Int64
	deviceWrites  atomic.Int64
	lastSeenWrite atomic.Int64
}

func newMemStore() *memStore {
	return &memStore{
		sites:    map[string]SiteRecord{},
		siteByID: map[int64]string{},
		devices:  map[string]DeviceRecord{},
		pubKeys:  map[string]string{},
		commands: map[string]CommandRecord{},
		opIndex:  map[string]string{},
	}
}

func (m *memStore) CreateSiteAndDevice(_ context.Context, s SiteRecord, d DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sites[s.SiteKey]; ok {
		return ErrConflict
	}
	if _, ok := m.devices[d.DeviceID]; ok {
		return ErrConflict
	}
	if _, ok := m.pubKeys[d.PublicKey]; ok {
		return ErrConflict
	}
	if s.ID <= 0 {
		m.nextSiteID++
		s.ID = m.nextSiteID
	}
	m.sites[s.SiteKey] = s
	m.siteByID[s.ID] = s.SiteKey
	m.devices[d.DeviceID] = d
	m.pubKeys[d.PublicKey] = d.DeviceID
	return nil
}

func (m *memStore) GetSite(_ context.Context, siteKey string) (*SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sites[siteKey]
	if !ok {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (m *memStore) GetSiteByID(_ context.Context, siteID int64) (*SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, ok := m.siteByID[siteID]
	if !ok {
		return nil, ErrNotFound
	}
	s, ok := m.sites[key]
	if !ok {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (m *memStore) GetActiveDeviceBySiteKey(_ context.Context, siteKey string) (*DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *DeviceRecord
	for _, d := range m.devices {
		if d.SiteKey != siteKey || d.Status != "active" {
			continue
		}
		if best == nil || d.LastSeenAt > best.LastSeenAt {
			cp := d
			best = &cp
		}
	}
	if best == nil {
		return nil, ErrNotFound
	}
	return best, nil
}

func (m *memStore) ListActiveDevicesBySiteKey(_ context.Context, siteKey string) ([]DeviceRecord, error) {
	if siteKey == "" {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []DeviceRecord
	for _, d := range m.devices {
		if d.SiteKey != siteKey || d.Status != "active" {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastSeenAt != out[j].LastSeenAt {
			return out[i].LastSeenAt > out[j].LastSeenAt
		}
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	if len(out) > MaxPresenceBatch {
		out = out[:MaxPresenceBatch]
	}
	return out, nil
}

func (m *memStore) UpdateSiteSnapshot(_ context.Context, s SiteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sites[s.SiteKey]; !ok {
		return ErrNotFound
	}
	m.sites[s.SiteKey] = s
	m.siteWrites.Add(1)
	return nil
}

func (m *memStore) GetDevice(_ context.Context, deviceID string) (*DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return nil, ErrNotFound
	}
	return &d, nil
}

func (m *memStore) ListActiveDevices(context.Context) ([]DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []DeviceRecord
	for _, d := range m.devices {
		if d.Status == "active" {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memStore) UpdateDeviceSnapshot(_ context.Context, d DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.devices[d.DeviceID]; !ok {
		return ErrNotFound
	}
	m.devices[d.DeviceID] = d
	m.deviceWrites.Add(1)
	return nil
}

func (m *memStore) UpdateDeviceLastSeenIfOlder(_ context.Context, deviceID string, seenAt int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok || d.LastSeenAt >= seenAt {
		return false, nil
	}
	d.LastSeenAt = seenAt
	m.devices[deviceID] = d
	m.lastSeenWrite.Add(1)
	return true, nil
}

func (m *memStore) RevokeDevice(_ context.Context, deviceID string, revokedAt int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return ErrNotFound
	}
	d.Status = "revoked"
	d.RevokedAt = revokedAt
	m.devices[deviceID] = d
	return nil
}

func (m *memStore) CreateCommand(_ context.Context, cmd CommandRecord) (*CommandRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.opIndex[cmd.OpID]; ok {
		existing := m.commands[id]
		return &existing, false, nil
	}
	m.commands[cmd.CommandID] = cmd
	m.opIndex[cmd.OpID] = cmd.CommandID
	cp := cmd
	return &cp, true, nil
}

func (m *memStore) GetCommand(_ context.Context, commandID string) (*CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.commands[commandID]
	if !ok {
		return nil, ErrNotFound
	}
	return &c, nil
}

func (m *memStore) ListLeaseableCommands(_ context.Context, deviceID string, nowUnix int64, limit int) ([]CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []CommandRecord
	for _, c := range m.commands {
		if c.DeviceID != deviceID || c.ExpiresAt <= nowUnix {
			continue
		}
		if c.Status == fleetproto.CommandStatusPending || ((c.Status == fleetproto.CommandStatusLeased || c.Status == fleetproto.CommandStatusRunning) && c.LeaseUntil <= nowUnix) {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *memStore) UpdateCommand(_ context.Context, cmd CommandRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.commands[cmd.CommandID]; !ok {
		return ErrNotFound
	}
	m.commands[cmd.CommandID] = cmd
	return nil
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newTestHub(t *testing.T) (*Hub, *memStore, *testClock, *httptest.Server) {
	t.Helper()
	clock := &testClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	store := newMemStore()
	localPair := filepath.Join(t.TempDir(), "local-pair.sha256")
	hub, err := NewHub(Options{
		Store:         store,
		KV:            newMemKV(clock.Now),
		LocalPairFile: localPair,
		Version:       "1.0.0",
		PollWait:      200 * time.Millisecond,
		NowFn:         clock.Now,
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

func postJSON(t *testing.T, url, bearer string, body any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestPairTokenExpiryAndOneTimeUse(t *testing.T) {
	hub, _, clock, srv := newTestHub(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	// 1. Expired token must be rejected with 403.
	expiredToken, err := hub.CreatePairToken(context.Background(), "SiteA", "a.example.com", "us", []string{"prod"})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(fleetproto.PairTokenTTL + time.Second)
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{Token: expiredToken, PublicKey: pubB64})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for expired token, got %d", resp.StatusCode)
	}

	// 2. Valid token succeeds once, replay fails with 403.
	token, err := hub.CreatePairToken(context.Background(), "SiteB", "b.example.com", "eu", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp = postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{Token: token, PublicKey: pubB64})
	var pairRes fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pairRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || pairRes.DeviceID == "" || pairRes.SiteKey == "" {
		t.Fatalf("expected 201 pair result, got status=%d res=%+v", resp.StatusCode, pairRes)
	}
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	resp = postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     token,
		PublicKey: base64.StdEncoding.EncodeToString(pub2),
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on replayed pair token, got %d", resp.StatusCode)
	}
}

func TestChallengeAuthTamperReplayAndRevocation(t *testing.T) {
	hub, _, clock, srv := newTestHub(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	token, err := hub.CreatePairToken(context.Background(), "SiteAuth", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     token,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()

	// Challenge + tampered signature fails with 401.
	resp = postJSON(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	badSig := ed25519.Sign(priv, []byte("wrong-challenge"))
	resp = postJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(badSig),
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered signature, got %d", resp.StatusCode)
	}

	// Replaying consumed challenge fails with 401 even with valid signature.
	goodSig := ed25519.Sign(priv, []byte(ch.Challenge))
	resp = postJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(goodSig),
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for replayed challenge, got %d", resp.StatusCode)
	}

	// Fresh challenge + valid signature returns 15m bearer token.
	resp = postJSON(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	goodSig = ed25519.Sign(priv, []byte(ch.Challenge))
	resp = postJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(goodSig),
	})
	var authRes fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || authRes.Token == "" || authRes.ExpiresIn != 900 {
		t.Fatalf("unexpected auth response: status=%d res=%+v", resp.StatusCode, authRes)
	}

	// Token expiry produces 401.
	clock.Advance(fleetproto.AccessTokenTTL + time.Second)
	resp = postJSON(t, srv.URL+"/api/v1/gate/poll", authRes.Token, fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired token, got %d", resp.StatusCode)
	}

	// Revocation immediately rejects fresh challenge and active token with 403.
	resp = postJSON(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	resp = postJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()
	if err := hub.RevokeDevice(context.Background(), pr.DeviceID); err != nil {
		t.Fatal(err)
	}
	resp = postJSON(t, srv.URL+"/api/v1/gate/poll", authRes.Token, fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 after revocation, got %d", resp.StatusCode)
	}
}

func TestHeartbeatDeltaZeroWriteGzipAndCheckpoint(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	token, _ := hub.CreatePairToken(context.Background(), "SiteHB", "", "", nil)
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     token,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()

	// Authenticate.
	resp = postJSON(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	resp = postJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	var authRes fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()

	full := fleetproto.Heartbeat{
		Protocol:       fleetproto.HeartbeatProtocol,
		Full:           true,
		Version:        "1.0.0",
		Arch:           "amd64",
		DeployMode:     "docker-compose",
		Sub2APIVersion: "0.2.25",
		Health:         &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: clock.Now()},
	}
	digest, _ := fleetproto.HeartbeatDigest(full)
	full.Digest = digest

	// Delta before center has snapshot triggers NeedFull=true.
	delta := fleetproto.Heartbeat{Protocol: fleetproto.HeartbeatProtocol, Digest: digest, Full: false}
	resp = postJSON(t, srv.URL+"/api/v1/gate/heartbeat", authRes.Token, delta)
	var reply fleetproto.HeartbeatReply
	_ = json.NewDecoder(resp.Body).Decode(&reply)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !reply.NeedFull {
		t.Fatalf("expected NeedFull=true, got status=%d reply=%+v", resp.StatusCode, reply)
	}

	// Send full heartbeat compressed with gzip.
	raw, _ := json.Marshal(full)
	gz, _ := fleetproto.GzipEncode(raw)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/gate/heartbeat", bytes.NewReader(gz))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Authorization", "Bearer "+authRes.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	reply = fleetproto.HeartbeatReply{}
	_ = json.NewDecoder(resp.Body).Decode(&reply)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || reply.NeedFull || reply.Digest != digest {
		t.Fatalf("unexpected full hb reply: status=%d reply=%+v", resp.StatusCode, reply)
	}
	devWritesAfterFull := store.deviceWrites.Load()
	siteWritesAfterFull := store.siteWrites.Load()
	if devWritesAfterFull != 1 || siteWritesAfterFull != 1 {
		t.Fatalf("expected 1 device/site write after full hb, got dev=%d site=%d", devWritesAfterFull, siteWritesAfterFull)
	}

	// Repeated delta heartbeats MUST cause zero DB writes.
	for i := 0; i < 3; i++ {
		clock.Advance(30 * time.Second)
		resp = postJSON(t, srv.URL+"/api/v1/gate/heartbeat", authRes.Token, delta)
		reply = fleetproto.HeartbeatReply{}
		_ = json.NewDecoder(resp.Body).Decode(&reply)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || reply.NeedFull {
			t.Fatalf("delta hb failed: status=%d reply=%+v", resp.StatusCode, reply)
		}
	}
	if store.deviceWrites.Load() != devWritesAfterFull || store.siteWrites.Load() != siteWritesAfterFull {
		t.Fatal("unchanged delta heartbeats must not write to database")
	}

	// Offline checkpoint persists final last_seen_at once after 90s offline.
	clock.Advance(fleetproto.OfflineAfter + 5*time.Second)
	if err := hub.CheckpointOfflineGates(context.Background(), clock.Now()); err != nil {
		t.Fatal(err)
	}
	if store.lastSeenWrite.Load() != 1 {
		t.Fatalf("expected 1 offline checkpoint write, got %d", store.lastSeenWrite.Load())
	}
	// Second checkpoint with no new heartbeat causes zero writes.
	if err := hub.CheckpointOfflineGates(context.Background(), clock.Now()); err != nil {
		t.Fatal(err)
	}
	if store.lastSeenWrite.Load() != 1 {
		t.Fatalf("expected idle checkpoint zero writes, got %d", store.lastSeenWrite.Load())
	}
}

func TestCommandIdempotencyExpiryAndLocalPair(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)

	// Standalone local pairing token file.
	tokenFile := filepath.Join(t.TempDir(), "local-pair.token")
	rawTok, err := hub.EnsureLocalPairToken(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     rawTok,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("local pair failed: %d", resp.StatusCode)
	}
	if _, err := os.Stat(hub.localPairFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected local pair hash file deleted after single use")
	}

	// Enqueue command with op_id; duplicate op_id must return same command.
	c1, created1, err := hub.EnqueueCommand(context.Background(), pr.DeviceID, "op-unique-123456", fleetproto.CommandSiteHealthCheck, map[string]bool{"deep": true}, 5*time.Minute)
	if err != nil || !created1 {
		t.Fatalf("enqueue failed: created=%v err=%v", created1, err)
	}
	c2, created2, err := hub.EnqueueCommand(context.Background(), pr.DeviceID, "op-unique-123456", fleetproto.CommandSiteHealthCheck, map[string]bool{"deep": false}, 5*time.Minute)
	if err != nil || created2 || c2.CommandID != c1.CommandID {
		t.Fatalf("expected idempotent duplicate op_id, got created=%v c1=%s c2=%s err=%v", created2, c1.CommandID, c2.CommandID, err)
	}

	// Lease skips expired commands.
	clock.Advance(6 * time.Minute)
	leased, err := hub.leaseCommands(context.Background(), pr.DeviceID, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(leased) != 0 {
		t.Fatalf("expected expired command not leased, got %d", len(leased))
	}
	_ = store
}
