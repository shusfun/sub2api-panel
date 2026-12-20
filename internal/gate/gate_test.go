package gate

import (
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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func testPairAndAgent(t *testing.T, centerSrv *httptest.Server, cmdPub ed25519.PublicKey, cmdKeyID string) *Agent {
	t.Helper()
	dir := t.TempDir()
	paths := DefaultPaths(dir)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Center:           centerSrv.URL,
		DeviceID:         "gate_0123456789ab",
		SiteKey:          "site_0123456789ab",
		PrivateKey:       base64.StdEncoding.EncodeToString(priv),
		CommandPublicKey: base64.StdEncoding.EncodeToString(cmdPub),
		CommandKeyID:     cmdKeyID,
	}
	if err := SaveConfig(paths.Config, cfg); err != nil {
		t.Fatal(err)
	}
	agent, err := NewAgent(paths, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return agent
}

func TestClientReauthOn401AndCenterSwitch(t *testing.T) {
	cmdPub, _, _ := ed25519.GenerateKey(rand.Reader)
	var authCount atomic.Int32
	var force401 atomic.Bool
	force401.Store(true)

	makeServer := func(label string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/gate/challenge":
				_ = json.NewEncoder(w).Encode(fleetproto.ChallengeResponse{Challenge: "chal-" + label, ExpiresIn: 60})
			case "/api/v1/gate/auth":
				authCount.Add(1)
				_ = json.NewEncoder(w).Encode(fleetproto.AuthResponse{Token: "tok-" + label, ExpiresIn: 900})
			case "/api/v1/gate/heartbeat":
				if force401.CompareAndSwap(true, false) {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				var hb fleetproto.Heartbeat
				_ = json.NewDecoder(r.Body).Decode(&hb)
				_ = json.NewEncoder(w).Encode(fleetproto.HeartbeatReply{Protocol: fleetproto.HeartbeatProtocol, Digest: hb.Digest})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
	}
	srv1 := makeServer("one")
	defer srv1.Close()
	srv2 := makeServer("two")
	defer srv2.Close()

	agent := testPairAndAgent(t, srv1, cmdPub, "cmd-test")
	if err := agent.HeartbeatOnce(context.Background()); err != nil {
		t.Fatalf("expected transparent 401 reauth retry to succeed: %v", err)
	}
	if authCount.Load() != 2 {
		t.Fatalf("expected 2 auth calls after 401, got %d", authCount.Load())
	}

	if err := agent.SwitchCenter(context.Background(), srv2.URL); err != nil {
		t.Fatalf("SwitchCenter failed: %v", err)
	}
	if agent.CenterOrigin() != srv2.URL {
		t.Fatalf("expected origin switched to %s, got %s", srv2.URL, agent.CenterOrigin())
	}
}

func TestCommandVerificationRejectionAndIdempotency(t *testing.T) {
	cmdPub, cmdPriv, _ := ed25519.GenerateKey(rand.Reader)
	_, wrongPriv, _ := ed25519.GenerateKey(rand.Reader)

	var mu sync.Mutex
	var results []fleetproto.CommandResultRequest
	var executed atomic.Int32
	var queued []fleetproto.CommandEnvelope

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/gate/challenge":
			_ = json.NewEncoder(w).Encode(fleetproto.ChallengeResponse{Challenge: "chal-cmd", ExpiresIn: 60})
		case "/api/v1/gate/auth":
			_ = json.NewEncoder(w).Encode(fleetproto.AuthResponse{Token: "tok-cmd", ExpiresIn: 900})
		case "/api/v1/gate/poll":
			mu.Lock()
			cmds := append([]fleetproto.CommandEnvelope(nil), queued...)
			queued = nil
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(fleetproto.PollResponse{
				Protocol:          fleetproto.ProtocolVersion,
				HeartbeatProtocol: fleetproto.HeartbeatProtocol,
				Commands:          cmds,
			})
		case "/api/v1/gate/commands/cmd_good_00000001/renew",
			"/api/v1/gate/commands/cmd_good_00000001/progress":
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			if r.Method == http.MethodPost && len(r.URL.Path) > 7 && r.URL.Path[len(r.URL.Path)-7:] == "/result" {
				var req fleetproto.CommandResultRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				mu.Lock()
				results = append(results, req)
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	agent := testPairAndAgent(t, srv, cmdPub, "cmd-test")
	agent.RegisterExecutor(fleetproto.CommandSiteHealthCheck, func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		executed.Add(1)
		return json.RawMessage(`{"status":"healthy"}`), nil
	})

	now := time.Now().UTC()
	makeEnv := func(id, opID string, expires time.Time, signer ed25519.PrivateKey) fleetproto.CommandEnvelope {
		env := fleetproto.CommandEnvelope{
			CommandID:  id,
			OpID:       opID,
			DeviceID:   agent.DeviceID(),
			SiteKey:    agent.SiteKey(),
			Kind:       fleetproto.CommandSiteHealthCheck,
			Version:    1,
			Payload:    json.RawMessage(`{}`),
			IssuedAt:   now.Add(-time.Minute).Unix(),
			ExpiresAt:  expires.Unix(),
			Attempt:    1,
			LeaseToken: "lease-token-0123456789abcdef",
			LeaseUntil: now.Add(time.Minute).Unix(),
		}
		_ = fleetproto.SignCommand(&env, signer, "cmd-test")
		return env
	}

	// 1. Expired command rejected.
	expired := makeEnv("cmd_expired_0001", "op-expired-0001", now.Add(-time.Second), cmdPriv)
	// 2. Wrong signature rejected.
	badSig := makeEnv("cmd_badsig_00001", "op-badsig-00001", now.Add(5*time.Minute), wrongPriv)
	// 3. Valid command executed once.
	good := makeEnv("cmd_good_00000001", "op-good-00000001", now.Add(5*time.Minute), cmdPriv)
	// 4. Duplicate op_id rejected even with fresh command_id.
	dup := makeEnv("cmd_dup_000000001", "op-good-00000001", now.Add(5*time.Minute), cmdPriv)

	w := newWorkerRunner(4)
	queued = []fleetproto.CommandEnvelope{expired, badSig, good}
	if err := agent.pollOnce(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	w.wg.Wait()

	// Replay duplicate op_id in a subsequent poll.
	queued = []fleetproto.CommandEnvelope{dup}
	if err := agent.pollOnce(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	w.wg.Wait()

	if executed.Load() != 1 {
		t.Fatalf("expected executor invoked exactly once, got %d", executed.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	codes := map[string]bool{}
	okCount := 0
	for _, res := range results {
		if res.OK {
			okCount++
		} else if res.Error != nil {
			codes[res.Error.Code] = true
		}
	}
	if okCount != 1 {
		t.Fatalf("expected 1 ok result, got %d (results=%+v)", okCount, results)
	}
	for _, want := range []string{fleetproto.ErrCodeCommandExpired, fleetproto.ErrCodeSignatureInvalid, fleetproto.ErrCodeDuplicateOperation} {
		if !codes[want] {
			t.Errorf("expected rejection code %q in %v", want, codes)
		}
	}
}

func TestHeartbeatStateCalibrationAndRevocationMarker(t *testing.T) {
	var hs HeartbeatState
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	snap := fleetproto.Heartbeat{Version: "1.0.0", Arch: "amd64", Host: &fleetproto.HostSample{ObservedAt: base}}

	w1, err := hs.Prepare(snap, base, 5*time.Minute, time.Minute)
	if err != nil || !w1.Full || w1.Host == nil {
		t.Fatalf("expected initial full heartbeat with host sample, got %+v err=%v", w1, err)
	}
	hs.Acknowledge(w1, fleetproto.HeartbeatReply{Protocol: fleetproto.HeartbeatProtocol, Digest: w1.Digest}, base)

	// Unchanged within fullEvery produces delta without host sample.
	w2, err := hs.Prepare(snap, base.Add(30*time.Second), 5*time.Minute, time.Minute)
	if err != nil || w2.Full || w2.Host != nil {
		t.Fatalf("expected delta heartbeat without host sample, got %+v err=%v", w2, err)
	}

	// After fullEvery elapses, forces periodic full calibration.
	w3, err := hs.Prepare(snap, base.Add(5*time.Minute), 5*time.Minute, time.Minute)
	if err != nil || !w3.Full || w3.Host == nil {
		t.Fatalf("expected periodic full calibration heartbeat, got %+v err=%v", w3, err)
	}

	// Durable revocation marker fails closed on startup.
	dir := t.TempDir()
	paths := DefaultPaths(dir)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	_ = SaveConfig(paths.Config, Config{
		Center:     "http://127.0.0.1:19999",
		DeviceID:   "gate_revoked_01",
		SiteKey:    "site_revoked_01",
		PrivateKey: base64.StdEncoding.EncodeToString(priv),
	})
	if err := writeRevokedMarker(paths.Revoked); err != nil {
		t.Fatal(err)
	}
	agent, err := NewAgent(paths, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Run(context.Background()); !errors.Is(err, ErrGateRevoked) {
		t.Fatalf("expected ErrGateRevoked, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json")); err != nil {
		t.Fatalf("expected persisted revoked state.json: %v", err)
	}
}
