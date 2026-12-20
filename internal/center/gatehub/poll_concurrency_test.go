package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

func TestHandlePollRespectsInFlightCapacity(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)
	siteID, pr, bearer := pairOnlineTestSite(t, hub, store, clock, srv.URL)

	if _, _, err := hub.EnqueueCommand(
		context.Background(),
		pr.DeviceID,
		"op-inflight-cap-0001",
		fleetproto.CommandSiteQuery,
		fleetproto.SiteCallParams{EndpointID: "settings.get"},
		20*time.Second,
	); err != nil {
		t.Fatalf("enqueue cmd1: %v", err)
	}
	if _, _, err := hub.EnqueueCommand(
		context.Background(),
		pr.DeviceID,
		"op-inflight-cap-0002",
		fleetproto.CommandSiteQuery,
		fleetproto.SiteCallParams{EndpointID: "settings.get"},
		20*time.Second,
	); err != nil {
		t.Fatalf("enqueue cmd2: %v", err)
	}

	// When Gate reports all slots occupied (including duplicates / blank IDs),
	// center must not lease any additional commands.
	hub.pollWait = 80 * time.Millisecond
	resp := postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{
		Protocol:    fleetproto.ProtocolVersion,
		Concurrency: 4,
		InFlight:    []string{"cmd-a", "cmd-b", "cmd-c", "cmd-d"},
	})
	var fullResp fleetproto.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&fullResp); err != nil {
		resp.Body.Close()
		t.Fatalf("decode full poll response: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on full poll, got %d", resp.StatusCode)
	}
	if len(fullResp.Commands) != 0 {
		t.Fatalf("expected 0 leased commands when in_flight==concurrency, got %d", len(fullResp.Commands))
	}

	// Deduplicating repeated/empty entries yields 3 unique in-flight -> 1 free slot.
	resp = postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{
		Protocol:    fleetproto.ProtocolVersion,
		Concurrency: 4,
		InFlight:    []string{"cmd-a", "cmd-a", "", "cmd-b", "cmd-c"},
	})
	var oneSlotResp fleetproto.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&oneSlotResp); err != nil {
		resp.Body.Close()
		t.Fatalf("decode one-slot poll response: %v", err)
	}
	resp.Body.Close()
	if len(oneSlotResp.Commands) != 1 {
		t.Fatalf("expected exactly 1 leased command for 1 free slot, got %d", len(oneSlotResp.Commands))
	}

	// Remaining command must still be pending and leaseable on next poll with free slot.
	resp = postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{
		Protocol:    fleetproto.ProtocolVersion,
		Concurrency: 4,
		InFlight:    []string{oneSlotResp.Commands[0].CommandID, "cmd-b", "cmd-c"},
	})
	var secondResp fleetproto.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&secondResp); err != nil {
		resp.Body.Close()
		t.Fatalf("decode second poll response: %v", err)
	}
	resp.Body.Close()
	if len(secondResp.Commands) != 1 {
		t.Fatalf("expected second pending command leased once slot frees, got %d", len(secondResp.Commands))
	}
	_ = siteID
}

func TestConcurrentCallsBeyondGateConcurrency(t *testing.T) {
	hub, store, clock, srv := newTestHub(t)
	hub.nowFn = time.Now
	clock.mu.Lock()
	clock.now = time.Now().UTC()
	clock.mu.Unlock()
	hub.pollWait = 5 * time.Second
	hub.callPollInterval = 20 * time.Millisecond

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hub.CreatePairToken(context.Background(), "BurstSite", "burst.example.com", "us", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     token,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()

	siteRec, err := store.GetSite(context.Background(), pr.SiteKey)
	if err != nil {
		t.Fatal(err)
	}

	cmdPub, cmdKeyID := hub.CommandPublicKey()
	paths := gate.DefaultPaths(filepath.Join(t.TempDir(), pr.DeviceID))
	cfg := gate.Config{
		Center:           srv.URL,
		DeviceID:         pr.DeviceID,
		SiteKey:          pr.SiteKey,
		PrivateKey:       base64.StdEncoding.EncodeToString(priv),
		CommandPublicKey: cmdPub,
		CommandKeyID:     cmdKeyID,
	}
	if err := gate.SaveConfig(paths.Config, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := gate.LoadConfig(paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := srv.Client()
	cc, err := gate.NewCenterClientWithHTTP(loaded, httpClient, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	agent := gate.NewAgentWithClient(paths, loaded, "1.0.0", cc)
	agent.Concurrency = 2
	agent.HeartbeatEvery = 10 * time.Second
	agent.HeartbeatFullEvery = 60 * time.Second
	agent.SnapshotFn = func(context.Context) fleetproto.Heartbeat {
		return fleetproto.Heartbeat{
			Version:    "1.0.0",
			Arch:       "amd64",
			DeployMode: "gate",
			Health:     &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: clock.Now()},
		}
	}

	var maxInFlight atomic.Int32
	var curInFlight atomic.Int32
	agent.RegisterExecutor(fleetproto.CommandSiteQuery, func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		n := curInFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if n <= prev || maxInFlight.CompareAndSwap(prev, n) {
				break
			}
		}
		defer curInFlight.Add(-1)
		select {
		case <-time.After(35 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return json.RawMessage(fmt.Sprintf(`{"ok":true,"op":%q}`, cmd.OpID)), nil
	})

	runCtx, cancel := context.WithCancel(context.Background())
	if err := agent.HeartbeatOnce(runCtx); err != nil {
		t.Fatalf("initial heartbeat: %v", err)
	}
	agentDone := make(chan struct{})
	go func() {
		defer close(agentDone)
		_ = agent.Run(runCtx)
	}()
	t.Cleanup(func() {
		cancel()
		<-agentDone
	})

	// Fire 7 concurrent calls (> 3x agent.Concurrency=2), mirroring the burst
	// of GET /redeem-codes + GET /redeem-codes/stats (1 + 4 = 5 > 4).
	const totalCalls = 7
	errs := make([]error, totalCalls)
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < totalCalls; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := WithCallOpID(context.Background(), fmt.Sprintf("op-burst-call-%04d", idx))
			_, errs[idx] = hub.Call(ctx, siteRec.ID, fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{
				EndpointID: "redeem.list",
			}, 2*time.Second)
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)

	for i, callErr := range errs {
		if callErr != nil {
			t.Errorf("call %d failed after %v: %v", i, elapsed, callErr)
		}
	}
	if got := maxInFlight.Load(); got > int32(agent.Concurrency) {
		t.Fatalf("agent concurrency exceeded: max=%d limit=%d", got, agent.Concurrency)
	}
	if hub.resultWaiters.len() != 0 {
		t.Fatalf("expected zero leaked waiters, got %d", hub.resultWaiters.len())
	}
}
