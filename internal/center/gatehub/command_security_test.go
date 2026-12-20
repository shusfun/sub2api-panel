package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

type maintMemStore struct {
	*memStore
	seq        int
	idByCmd    map[string]int
	expireHits atomic.Int64
	purgeHits  atomic.Int64
}

func newMaintMemStore() *maintMemStore {
	return &maintMemStore{
		memStore: newMemStore(),
		idByCmd:  map[string]int{},
	}
}

func (m *maintMemStore) CreateCommand(ctx context.Context, cmd CommandRecord) (*CommandRecord, bool, error) {
	rec, created, err := m.memStore.CreateCommand(ctx, cmd)
	if err != nil {
		return nil, false, err
	}
	if created {
		m.mu.Lock()
		m.seq++
		m.idByCmd[rec.CommandID] = m.seq
		m.mu.Unlock()
	}
	return rec, created, nil
}

func (m *maintMemStore) UpdateCommand(_ context.Context, cmd CommandRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.commands[cmd.CommandID]; !ok {
		return ErrNotFound
	}
	if isTerminalCommandStatus(cmd.Status) {
		cmd.PayloadEnc = ""
	}
	m.commands[cmd.CommandID] = cmd
	return nil
}

func (m *maintMemStore) sortedIDs() []struct {
	id  int
	cmd string
} {
	out := make([]struct {
		id  int
		cmd string
	}, 0, len(m.idByCmd))
	for cmd, id := range m.idByCmd {
		out = append(out, struct {
			id  int
			cmd string
		}{id: id, cmd: cmd})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

func (m *maintMemStore) ExpireCommandsBatch(_ context.Context, nowUnix int64, afterID int, limit int) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	updated := 0
	lastID := afterID
	for _, entry := range m.sortedIDs() {
		if entry.id <= afterID {
			continue
		}
		c := m.commands[entry.cmd]
		if isTerminalCommandStatus(c.Status) || c.ExpiresAt > nowUnix {
			continue
		}
		c.Status = fleetproto.CommandStatusExpired
		c.PayloadEnc = ""
		c.LeaseTokenHash = ""
		c.LeaseUntil = 0
		c.ErrorCode = fleetproto.ErrCodeCommandExpired
		c.UpdatedAt = nowUnix
		c.CompletedAt = nowUnix
		m.commands[entry.cmd] = c
		m.expireHits.Add(1)
		updated++
		lastID = entry.id
		if updated >= limit {
			break
		}
	}
	return lastID, updated, nil
}

func (m *maintMemStore) PurgeTerminalPayloadsBatch(_ context.Context, afterID int, limit int) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	updated := 0
	lastID := afterID
	for _, entry := range m.sortedIDs() {
		if entry.id <= afterID {
			continue
		}
		c := m.commands[entry.cmd]
		if !isTerminalCommandStatus(c.Status) || c.PayloadEnc == "" {
			continue
		}
		c.PayloadEnc = ""
		m.commands[entry.cmd] = c
		m.purgeHits.Add(1)
		updated++
		lastID = entry.id
		if updated >= limit {
			break
		}
	}
	return lastID, updated, nil
}

func TestCommandPayloadEncryptionTerminalClearAndIdempotency(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	store := newMaintMemStore()
	box := platform.NewSecretBox("unit-test-secret-key-for-gate-payload-encryption-32b")
	hub, err := NewHub(Options{
		Store:         store,
		KV:            newMemKV(clock.Now),
		SecretBox:     box,
		LocalPairFile: filepath.Join(t.TempDir(), "local-pair.sha256"),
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
	defer srv.Close()

	_, pr, bearer := pairOnlineTestSite(t, hub, store.memStore, clock, srv.URL)
	cmdPubB64, _ := hub.CommandPublicKey()
	cmdPubRaw, _ := base64.StdEncoding.DecodeString(cmdPubB64)
	cmdPub := ed25519.PublicKey(cmdPubRaw)

	const (
		secretSession = "sk-ant-sid01-CANARY-SESSION-SECRET"
		secretAPIKey  = "sk-proj-CANARY-API-KEY-SECRET"
	)
	params := fleetproto.SiteCallParams{
		EndpointID: "pool.oauth.cookie_auth.anthropic",
		Body:       json.RawMessage(`{"session_key":"` + secretSession + `","name":"acct-1","api_key":"` + secretAPIKey + `"}`),
	}
	rawParams, _ := json.Marshal(params)
	wantSHA, err := fleetproto.PayloadSHA256(rawParams)
	if err != nil {
		t.Fatal(err)
	}

	// Enqueue stores AES-GCM ciphertext, never plaintext.
	rec, created, err := hub.EnqueueCommand(context.Background(), pr.DeviceID, "op-encrypt-test-0001", fleetproto.CommandSiteMutate, params, 5*time.Minute)
	if err != nil || !created {
		t.Fatalf("EnqueueCommand failed: created=%v err=%v", created, err)
	}
	if rec.PayloadEnc == "" {
		t.Fatal("expected non-empty encrypted payload at rest")
	}
	if strings.Contains(rec.PayloadEnc, secretSession) || strings.Contains(rec.PayloadEnc, secretAPIKey) {
		t.Fatalf("plaintext secret leaked into stored payload: %s", rec.PayloadEnc)
	}
	if rec.PayloadSHA256 != wantSHA {
		t.Fatalf("payload_sha256 mismatch: got %q want %q", rec.PayloadSHA256, wantSHA)
	}

	// Duplicate op_id preserves idempotency.
	dup, createdDup, err := hub.EnqueueCommand(context.Background(), pr.DeviceID, "op-encrypt-test-0001", fleetproto.CommandSiteMutate, params, 5*time.Minute)
	if err != nil || createdDup || dup.CommandID != rec.CommandID || dup.PayloadSHA256 != wantSHA {
		t.Fatalf("unexpected duplicate result: created=%v dup=%+v err=%v", createdDup, dup, err)
	}

	// Poll returns plaintext to Gate with a valid center Ed25519 signature.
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
		t.Fatalf("expected 1 command, got %d", len(pollResp.Commands))
	}
	cmd := pollResp.Commands[0]
	if !strings.Contains(string(cmd.Payload), secretSession) || !strings.Contains(string(cmd.Payload), secretAPIKey) {
		t.Fatalf("expected Gate to receive decrypted payload, got %s", string(cmd.Payload))
	}
	if err := fleetproto.VerifyCommandSignature(cmd, cmdPub); err != nil {
		t.Fatalf("Gate signature verification failed: %v", err)
	}

	// Completing the command clears payload ciphertext while preserving metadata & hash,
	// and strips raw upstream credentials from persisted gate_commands.result.
	const upstreamLeak = "sk-UPSTREAM-CRED-LEAK-77777"
	resResp := postJSON(t, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", bearer, fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		OK:         true,
		Result:     json.RawMessage(`{"code":0,"data":{"id":9,"name":"acct-1","platform":"anthropic","type":"oauth","credentials":{"api_key":"` + upstreamLeak + `","access_token":"tok-LEAK"}}}`),
		FinishedAt: clock.Now().Unix(),
	})
	resResp.Body.Close()
	if resResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on result, got %d", resResp.StatusCode)
	}
	after, err := hub.GetCommand(context.Background(), rec.CommandID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != fleetproto.CommandStatusSucceeded || after.PayloadEnc != "" || after.PayloadSHA256 != wantSHA {
		t.Fatalf("expected cleared payload & retained hash after succeeded, got %+v", after)
	}
	if strings.Contains(string(after.Result), upstreamLeak) || strings.Contains(string(after.Result), "tok-LEAK") {
		t.Fatalf("upstream credentials leaked into persisted gate_commands.result: %s", string(after.Result))
	}

	// Expired command cleanup clears payload and performs zero writes when idle.
	expRec, _, err := hub.EnqueueCommand(context.Background(), pr.DeviceID, "op-expire-test-0002", fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{EndpointID: "settings.get"}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(15 * time.Second)
	expired, err := hub.ExpireCommands(context.Background(), clock.Now())
	if err != nil || expired != 1 {
		t.Fatalf("expected 1 expired command, got %d err=%v", expired, err)
	}
	afterExp, _ := hub.GetCommand(context.Background(), expRec.CommandID)
	if afterExp.Status != fleetproto.CommandStatusExpired || afterExp.PayloadEnc != "" || afterExp.PayloadSHA256 == "" {
		t.Fatalf("expected expired command cleared, got %+v", afterExp)
	}
	hitsBefore := store.expireHits.Load()
	if idleExpired, err := hub.ExpireCommands(context.Background(), clock.Now()); err != nil || idleExpired != 0 || store.expireHits.Load() != hitsBefore {
		t.Fatalf("expected zero writes on idle expiry sweep, got count=%d err=%v", idleExpired, err)
	}

	// Legacy terminal payload purge clears non-empty terminal payloads once and is idle zero-write.
	store.mu.Lock()
	dirty := store.commands[after.CommandID]
	dirty.PayloadEnc = `{"legacy_secret":"should-be-cleared"}`
	store.commands[after.CommandID] = dirty
	store.mu.Unlock()
	purged, err := hub.PurgeTerminalPayloads(context.Background())
	if err != nil || purged != 1 {
		t.Fatalf("expected 1 purged legacy terminal row, got %d err=%v", purged, err)
	}
	if got, _ := hub.GetCommand(context.Background(), after.CommandID); got.PayloadEnc != "" {
		t.Fatalf("expected purged payload empty, got %q", got.PayloadEnc)
	}
	purgeBefore := store.purgeHits.Load()
	if idlePurged, err := hub.PurgeTerminalPayloads(context.Background()); err != nil || idlePurged != 0 || store.purgeHits.Load() != purgeBefore {
		t.Fatalf("expected zero writes on idle purge, got count=%d err=%v", idlePurged, err)
	}

	// Redeem issue strips plaintext code from persisted DB result while delivering once to caller.
	siteRec, _ := store.GetSite(context.Background(), pr.SiteKey)
	callCtx := WithCallOpID(context.Background(), "op-redeem-once-0003")
	doneCh := make(chan struct {
		raw json.RawMessage
		err error
	}, 1)
	go func() {
		raw, callErr := hub.Call(callCtx, siteRec.ID, fleetproto.CommandRedeemIssue, map[string]any{"kind": "balance", "amount_cents": 500}, 2*time.Second)
		doneCh <- struct {
			raw json.RawMessage
			err error
		}{raw: raw, err: callErr}
	}()
	resp = postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion, Concurrency: 2})
	var redeemPoll fleetproto.PollResponse
	_ = json.NewDecoder(resp.Body).Decode(&redeemPoll)
	resp.Body.Close()
	if len(redeemPoll.Commands) != 1 {
		t.Fatalf("expected 1 redeem command, got %d", len(redeemPoll.Commands))
	}
	rc := redeemPoll.Commands[0]
	const redeemPlain = "RDM-ONE-TIME-PLAIN-12345"
	resResp = postJSON(t, srv.URL+"/api/v1/gate/commands/"+rc.CommandID+"/result", bearer, fleetproto.CommandResultRequest{
		Attempt:    rc.Attempt,
		LeaseToken: rc.LeaseToken,
		OK:         true,
		Result:     json.RawMessage(`{"code_id":101,"kind":"balance","amount_cents":500,"code":"` + redeemPlain + `"}`),
		FinishedAt: clock.Now().Unix(),
	})
	resResp.Body.Close()
	firstRes := <-doneCh
	if firstRes.err != nil || !strings.Contains(string(firstRes.raw), redeemPlain) {
		t.Fatalf("expected first redeem Call to receive plaintext once, got raw=%s err=%v", string(firstRes.raw), firstRes.err)
	}
	persistedRedeem, _ := hub.GetCommand(context.Background(), rc.CommandID)
	if strings.Contains(string(persistedRedeem.Result), redeemPlain) || persistedRedeem.PayloadEnc != "" {
		t.Fatalf("redeem plaintext or payload persisted in DB: %+v", persistedRedeem)
	}
	replayRes, replayErr := hub.Call(callCtx, siteRec.ID, fleetproto.CommandRedeemIssue, map[string]any{"kind": "balance", "amount_cents": 500}, 200*time.Millisecond)
	if replayErr != nil || strings.Contains(string(replayRes), redeemPlain) || !strings.Contains(string(replayRes), `"replayed":true`) {
		t.Fatalf("expected replayed redeem call without plaintext, got raw=%s err=%v", string(replayRes), replayErr)
	}
}

func TestGateCommandPayloadEncryptionPostgres(t *testing.T) {
	baseURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL gate_commands encryption tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatal(err)
	}
	schemaName := "gate_cmd_enc_" + hex.EncodeToString(randBytes[:])
	quotedSchema := pgx.Identifier{schemaName}.Sanitize()
	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		_, _ = adminDB.ExecContext(cleanCtx, "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE")
	})

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	scopedURL := u.String()

	if err := platform.MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("MigrateDatabase failed: %v", err)
	}
	rawDB, err := sql.Open("pgx", scopedURL)
	if err != nil {
		t.Fatal(err)
	}
	defer rawDB.Close()
	entDB, err := platform.OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatal(err)
	}
	defer entDB.Close()

	clock := &testClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	store := NewEntStore(entDB)
	hub, err := NewHub(Options{
		Store:     store,
		KV:        newMemKV(clock.Now),
		SecretBox: platform.NewSecretBox("pg-test-gate-command-secret-32-bytes!"),
		Version:   "1.0.0",
		PollWait:  200 * time.Millisecond,
		NowFn:     clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pairToken, err := hub.CreatePairToken(ctx, "SitePG", "pg.example.com", "us", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     pairToken,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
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
	bearer := authRes.Token
	cmdPubB64, _ := hub.CommandPublicKey()
	cmdPubRaw, _ := base64.StdEncoding.DecodeString(cmdPubB64)
	cmdPub := ed25519.PublicKey(cmdPubRaw)

	const (
		pgSessionKey = "sess-PG-CANARY-COOKIE-999111"
		pgAPIKey     = "sk-PG-CANARY-APIKEY-888222"
		pgResultKey  = "sk-PG-CANARY-RESULT-777333"
	)
	params := fleetproto.SiteCallParams{
		EndpointID: "pool.account.create",
		Body:       json.RawMessage(`{"name":"pg-acct","platform":"anthropic","type":"oauth","credentials":{"api_key":"` + pgAPIKey + `","session_key":"` + pgSessionKey + `"}}`),
	}
	rawParams, _ := json.Marshal(params)
	wantSHA, _ := fleetproto.PayloadSHA256(rawParams)

	rec, created, err := hub.EnqueueCommand(ctx, pr.DeviceID, "op-pg-enc-000001", fleetproto.CommandSiteMutate, params, 5*time.Minute)
	if err != nil || !created {
		t.Fatalf("EnqueueCommand failed: created=%v err=%v", created, err)
	}

	// Directly inspect raw PostgreSQL column bytes: no plaintext allowed.
	var dbPayload, dbSHA string
	if err := rawDB.QueryRowContext(ctx, `SELECT payload, payload_sha256 FROM gate_commands WHERE command_id = $1`, rec.CommandID).Scan(&dbPayload, &dbSHA); err != nil {
		t.Fatalf("raw select failed: %v", err)
	}
	if dbPayload == "" || strings.Contains(dbPayload, pgSessionKey) || strings.Contains(dbPayload, pgAPIKey) {
		t.Fatalf("raw DB payload empty or contains plaintext secret: len=%d", len(dbPayload))
	}
	if dbSHA != wantSHA {
		t.Fatalf("raw DB payload_sha256 mismatch: got %q want %q", dbSHA, wantSHA)
	}

	// Poll decrypts for Gate and preserves signature verification.
	resp = postJSON(t, srv.URL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion, Concurrency: 2})
	var pollResp fleetproto.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&pollResp); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(pollResp.Commands) != 1 {
		t.Fatalf("expected 1 leased command, got %d", len(pollResp.Commands))
	}
	cmd := pollResp.Commands[0]
	if !strings.Contains(string(cmd.Payload), pgSessionKey) || !strings.Contains(string(cmd.Payload), pgAPIKey) {
		t.Fatalf("decrypted payload missing expected fields: %s", string(cmd.Payload))
	}
	if err := fleetproto.VerifyCommandSignature(cmd, cmdPub); err != nil {
		t.Fatalf("Ed25519 signature failed: %v", err)
	}

	// Terminal result clears payload column and strips credentials from result column.
	resResp := postJSON(t, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", bearer, fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		OK:         true,
		Result:     json.RawMessage(`{"code":0,"data":{"id":7,"name":"pg-acct","platform":"anthropic","type":"oauth","credentials":{"api_key":"` + pgResultKey + `"}}}`),
		FinishedAt: clock.Now().Unix(),
	})
	resResp.Body.Close()
	if resResp.StatusCode != http.StatusOK {
		t.Fatalf("expected result 200, got %d", resResp.StatusCode)
	}
	var afterPayload, afterSHA, afterStatus, afterResult string
	if err := rawDB.QueryRowContext(ctx, `SELECT payload, payload_sha256, status, COALESCE(result::text, '') FROM gate_commands WHERE command_id = $1`, rec.CommandID).Scan(&afterPayload, &afterSHA, &afterStatus, &afterResult); err != nil {
		t.Fatalf("post-result raw select failed: %v", err)
	}
	if afterStatus != "succeeded" || afterPayload != "" || afterSHA != wantSHA {
		t.Fatalf("unexpected post-result row: status=%q payload=%q sha=%q", afterStatus, afterPayload, afterSHA)
	}
	if strings.Contains(afterResult, pgResultKey) {
		t.Fatalf("raw credential leaked into PG result column: %s", afterResult)
	}

	// Duplicate op_id stays idempotent.
	dup, createdDup, err := hub.EnqueueCommand(ctx, pr.DeviceID, "op-pg-enc-000001", fleetproto.CommandSiteMutate, params, 5*time.Minute)
	if err != nil || createdDup || dup.CommandID != rec.CommandID || dup.PayloadSHA256 != wantSHA {
		t.Fatalf("duplicate op_id failed idempotency: created=%v dup=%+v err=%v", createdDup, dup, err)
	}

	// Expiry sweep clears expired non-terminal command payload; idle second run does 0 updates.
	expRec, _, err := hub.EnqueueCommand(ctx, pr.DeviceID, "op-pg-exp-000002", fleetproto.CommandSiteQuery, fleetproto.SiteCallParams{EndpointID: "settings.get"}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(20 * time.Second)
	nExp, err := hub.ExpireCommands(ctx, clock.Now())
	if err != nil || nExp != 1 {
		t.Fatalf("expected 1 expired command in PG, got %d err=%v", nExp, err)
	}
	var expPayload, expStatus string
	if err := rawDB.QueryRowContext(ctx, `SELECT payload, status FROM gate_commands WHERE command_id = $1`, expRec.CommandID).Scan(&expPayload, &expStatus); err != nil {
		t.Fatal(err)
	}
	if expStatus != "expired" || expPayload != "" {
		t.Fatalf("expected expired row cleared in PG, got status=%q payload=%q", expStatus, expPayload)
	}
	if idleExp, err := hub.ExpireCommands(ctx, clock.Now()); err != nil || idleExp != 0 {
		t.Fatalf("expected 0 expired on idle sweep, got %d err=%v", idleExp, err)
	}

	// One-time historical terminal payload purge clears injected dirty row; idle second run does 0 updates.
	if _, err := rawDB.ExecContext(ctx, `UPDATE gate_commands SET payload = $1 WHERE command_id = $2`, `{"legacy":"`+pgSessionKey+`"}`, rec.CommandID); err != nil {
		t.Fatal(err)
	}
	nPurged, err := hub.PurgeTerminalPayloads(ctx)
	if err != nil || nPurged != 1 {
		t.Fatalf("expected 1 purged row in PG, got %d err=%v", nPurged, err)
	}
	if err := rawDB.QueryRowContext(ctx, `SELECT payload FROM gate_commands WHERE command_id = $1`, rec.CommandID).Scan(&afterPayload); err != nil {
		t.Fatal(err)
	}
	if afterPayload != "" {
		t.Fatalf("expected purged PG payload empty, got %q", afterPayload)
	}
	if idlePurged, err := hub.PurgeTerminalPayloads(ctx); err != nil || idlePurged != 0 {
		t.Fatalf("expected 0 purged on idle sweep, got %d err=%v", idlePurged, err)
	}
}
