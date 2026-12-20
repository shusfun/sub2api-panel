package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func pairOnlineTestSite(t *testing.T, hub *Hub, store *memStore, clock *testClock, srvURL string) (int64, fleetproto.PairResult, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hub.CreatePairToken(context.Background(), "SiteCall", "sc.example.com", "us", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, srvURL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     token,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	siteRec, err := store.GetSite(context.Background(), pr.SiteKey)
	if err != nil {
		t.Fatal(err)
	}

	// Authenticate Gate and send a heartbeat so it is marked online.
	resp = postJSON(t, srvURL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	resp = postJSON(t, srvURL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	var authRes fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()

	hb := fleetproto.Heartbeat{
		Protocol:   fleetproto.HeartbeatProtocol,
		Full:       true,
		Version:    "1.0.0",
		Arch:       "amd64",
		DeployMode: "docker-compose",
		Health:     &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: clock.Now()},
	}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	resp = postJSON(t, srvURL+"/api/v1/gate/heartbeat", authRes.Token, hb)
	resp.Body.Close()

	return siteRec.ID, pr, authRes.Token
}

func TestCallSuccessAndIdempotentReplay(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)
	siteID, pr, bearer := pairOnlineTestSite(t, hub, store, clock, srv.URL)

	ctx := WithCallOpID(context.Background(), "op-sync-call-123456")
	done := make(chan struct {
		raw json.RawMessage
		err error
	}, 1)
	go func() {
		raw, err := hub.Call(ctx, siteID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
			EndpointID: "settings.get",
		}, 2*time.Second)
		done <- struct {
			raw json.RawMessage
			err error
		}{raw: raw, err: err}
	}()

	// Gate long-polls, receives signed command, and posts terminal result.
	resp := postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{
		Protocol:    fleetproto.ProtocolVersion,
		Concurrency: 2,
	})
	var pollResp fleetproto.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&pollResp); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(pollResp.Commands) != 1 {
		t.Fatalf("expected 1 leased command, got %d", len(pollResp.Commands))
	}
	cmd := pollResp.Commands[0]
	if cmd.DeviceID != pr.DeviceID || cmd.Kind != fleetproto.CommandSiteQuery || cmd.OpID != "op-sync-call-123456" {
		t.Fatalf("unexpected leased command: %+v", cmd)
	}

	resResp := postJSON(t, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", bearer, fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		OK:         true,
		Result:     json.RawMessage(`{"code":0,"data":{"site_name":"Demo"}}`),
		FinishedAt: clock.Now().Unix(),
	})
	resResp.Body.Close()
	if resResp.StatusCode != http.StatusOK {
		t.Fatalf("expected result HTTP 200, got %d", resResp.StatusCode)
	}

	got := <-done
	if got.err != nil {
		t.Fatalf("expected Call success, got %v", got.err)
	}
	if string(got.raw) != `{"code":0,"data":{"site_name":"Demo"}}` {
		t.Fatalf("unexpected Call result: %s", string(got.raw))
	}
	if hub.resultWaiters.len() != 0 {
		t.Fatalf("expected zero leaked waiters, got %d", hub.resultWaiters.len())
	}

	// Idempotent replay with same op_id returns cached terminal result immediately.
	replayRaw, replayErr := hub.Call(ctx, siteID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
		EndpointID: "settings.get",
	}, 200*time.Millisecond)
	if replayErr != nil || string(replayRaw) != `{"code":0,"data":{"site_name":"Demo"}}` {
		t.Fatalf("unexpected replay result: raw=%s err=%v", string(replayRaw), replayErr)
	}
}

func TestCallTimeoutOfflineAndWaiterBound(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)
	hub.callPollInterval = 20 * time.Millisecond
	siteID, pr, _ := pairOnlineTestSite(t, hub, store, clock, srv.URL)

	// Timeout returns explicit Chinese error and cleans up waiter.
	_, err := hub.Call(context.Background(), siteID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
		EndpointID: "health.get",
	}, 80*time.Millisecond)
	if !errors.Is(err, ErrGateTimeout) || !strings.Contains(err.Error(), "站点 Gate 未在时限内响应") {
		t.Fatalf("expected ErrGateTimeout, got %v", err)
	}
	if hub.resultWaiters.len() != 0 {
		t.Fatalf("expected waiter cleaned up on timeout, got %d", hub.resultWaiters.len())
	}

	// Multi-instance polling fallback: update DB directly WITHOUT calling notifyCommandResult.
	opID := "op-poll-fallback-123"
	ctx := WithCallOpID(context.Background(), opID)
	done := make(chan struct {
		raw json.RawMessage
		err error
	}, 1)
	go func() {
		raw, callErr := hub.Call(ctx, siteID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
			EndpointID: "health.get",
		}, time.Second)
		done <- struct {
			raw json.RawMessage
			err error
		}{raw: raw, err: callErr}
	}()
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		store.mu.Lock()
		cmdID, ok := store.opIndex[opID]
		if ok {
			rec := store.commands[cmdID]
			rec.Status = fleetproto.CommandStatusSucceeded
			rec.Result = json.RawMessage(`{"status":"ok"}`)
			store.commands[cmdID] = rec
			store.mu.Unlock()
			break
		}
		store.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	got := <-done
	if got.err != nil || string(got.raw) != `{"status":"ok"}` {
		t.Fatalf("expected polling fallback success, got raw=%s err=%v", string(got.raw), got.err)
	}

	// Arbitrary path payload rejected before enqueueing.
	_, err = hub.Call(context.Background(), siteID, fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"settings.get","path":"/evil"}`), time.Second)
	if err == nil {
		t.Fatal("expected arbitrary path rejected at center")
	}

	// Offline Gate fails immediately without waiting for timeout.
	clock.Advance(fleetproto.OfflineAfter + 5*time.Second)
	start := time.Now()
	_, err = hub.Call(context.Background(), siteID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
		EndpointID: "settings.get",
	}, 5*time.Second)
	if !errors.Is(err, ErrGateOffline) || !strings.Contains(err.Error(), "站点 Gate 离线") {
		t.Fatalf("expected ErrGateOffline, got %v", err)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("expected immediate offline error, took %v", time.Since(start))
	}

	// Revoked device also fails immediately with ErrGateOffline.
	if err := hub.RevokeDevice(context.Background(), pr.DeviceID); err != nil {
		t.Fatal(err)
	}
	_, err = hub.Call(context.Background(), siteID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
		EndpointID: "settings.get",
	}, 5*time.Second)
	if !errors.Is(err, ErrGateOffline) {
		t.Fatalf("expected ErrGateOffline for revoked device, got %v", err)
	}

	// Bounded waiter table refuses entries beyond max.
	ws := newResultWaitSet(1)
	_, unreg1, err := ws.register("cmd_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.register("cmd_2"); !errors.Is(err, ErrTooManyCalls) {
		t.Fatalf("expected ErrTooManyCalls, got %v", err)
	}
	unreg1()
	if ws.len() != 0 {
		t.Fatalf("expected waiter count 0 after unregister, got %d", ws.len())
	}

	// Unknown site ID fails cleanly.
	_, err = hub.Call(context.Background(), 999999, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
		EndpointID: "settings.get",
	}, time.Second)
	if !errors.Is(err, ErrSiteNotFound) {
		t.Fatalf("expected ErrSiteNotFound, got %v", err)
	}
}

func TestCallReturnsControlledGateError(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)
	siteID, _, bearer := pairOnlineTestSite(t, hub, store, clock, srv.URL)

	done := make(chan error, 1)
	go func() {
		_, err := hub.Call(context.Background(), siteID, fleetproto.CommandSiteMutate, fleetproto.SiteCallParams{
			EndpointID: "redeem.create",
			Body:       json.RawMessage(`{"count":1}`),
		}, 2*time.Second)
		done <- err
	}()

	resp := postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{
		Protocol:    fleetproto.ProtocolVersion,
		Concurrency: 2,
	})
	var pollResp fleetproto.PollResponse
	_ = json.NewDecoder(resp.Body).Decode(&pollResp)
	resp.Body.Close()
	if len(pollResp.Commands) != 1 {
		t.Fatalf("expected 1 command, got %d", len(pollResp.Commands))
	}
	cmd := pollResp.Commands[0]
	postJSON(t, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", bearer, fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		OK:         false,
		Error:      &fleetproto.CommandError{Code: "command_failed", Message: "upstream_forbidden"},
		FinishedAt: clock.Now().Unix(),
	}).Body.Close()

	err := <-done
	var ce *CallError
	if !errors.As(err, &ce) || ce.Message != "upstream_forbidden" || ce.OpID == "" || ce.CommandID != cmd.CommandID {
		t.Fatalf("expected CallError with op_id and controlled message, got %v", err)
	}
}
