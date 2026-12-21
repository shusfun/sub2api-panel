package billing_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/balancesourceledger"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/issue"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/ingest"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/billing"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/users"
)

func openTestPG(t *testing.T) *ent.Client {
	t.Helper()
	url := pgtest.IsolatedURL(t, "balance_ledger")
	db, err := platform.OpenDatabase(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestBalanceSourceLedgerRulesAndUnregistered(t *testing.T) {
	// Concession calculation boundaries: 0 and equal to face value.
	rec, conc := fleetstore.ComputeCodeActivationAmounts(fleetstore.BatchTypeShopSale, 10_000_000, 10_000_000)
	if rec != 10_000_000 || conc != 0 {
		t.Fatalf("full received got (%d, %d)", rec, conc)
	}
	rec, conc = fleetstore.ComputeCodeActivationAmounts(fleetstore.BatchTypeDiscount, 10_000_000, 0)
	if rec != 0 || conc != 10_000_000 {
		t.Fatalf("zero received got (%d, %d)", rec, conc)
	}
	rec, conc = fleetstore.ComputeCodeActivationAmounts(fleetstore.BatchTypeGift, 10_000_000, 5_000_000)
	if rec != 0 || conc != 10_000_000 {
		t.Fatalf("gift must force received=0, got (%d, %d)", rec, conc)
	}
	rec, conc = fleetstore.ComputeCodeActivationAmounts(fleetstore.BatchTypeCompensation, 10_000_000, 5_000_000)
	if rec != 0 || conc != 10_000_000 {
		t.Fatalf("compensation must force received=0, got (%d, %d)", rec, conc)
	}

	// Negative or > face value rejected.
	neg := int64(-1)
	over := int64(10_000_001)
	nonzero := int64(100)
	if _, ok := fleetstore.ValidateBatchReceived(fleetstore.BatchTypeShopSale, &neg, 10_000_000); ok {
		t.Fatal("expected negative received rejected")
	}
	if _, ok := fleetstore.ValidateBatchReceived(fleetstore.BatchTypeShopSale, &over, 10_000_000); ok {
		t.Fatal("expected received > face rejected")
	}
	if _, ok := fleetstore.ValidateBatchReceived(fleetstore.BatchTypeGift, &nonzero, 10_000_000); ok {
		t.Fatal("expected non-zero received rejected for gift")
	}

	ctx := context.Background()
	db := openTestPG(t)
	now := time.Now().UTC().Truncate(time.Second)

	sRow, err := db.Site.Create().
		SetSiteKey("site-acc").
		SetName("ACC Site").
		SetDomain("acc.example.test").
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(sRow.ID)

	// Center-issued balance code (face $10, received $7 -> concession $3).
	if err := db.Issue.Create().
		SetOp("op_bal_01").
		SetActor(1).
		SetSiteID(siteID).
		SetKind("balance").
		SetAmount(1000).
		SetFaceValueMicros(10_000_000).
		SetBatchType(fleetstore.BatchTypeDiscount).
		SetUnitReceivedMicros(7_000_000).
		SetGrantEpoch(0).
		SetState("issued").
		SetCodeID(501).
		SetCreated(now.Unix()).
		SetTrace("trace-1").
		Exec(ctx); err != nil {
		t.Fatal(err)
	}

	bs := ingest.NewEntBalanceSourceStore(db)
	uid := int64(42)
	// Report: 501 (registered balance), 502 (unregistered balance), 503 (unregistered admin_balance), promo usage #1.
	pending, err := bs.ApplyRedeemActivations(ctx, siteID, "site-acc", []fleetproto.RedeemActivationSnapshot{
		{ID: 501, Type: "balance", ValueMicros: 10_000_000, Status: "used", UsedBy: &uid, UsedAt: now, CreatedAt: now.Add(-time.Hour)},
		{ID: 502, Type: "balance", ValueMicros: 20_000_000, Status: "used", UsedBy: &uid, UsedAt: now, CreatedAt: now.Add(-time.Hour)},
		{ID: 503, Type: "admin_balance", ValueMicros: 5_000_000, Status: "used", UsedBy: &uid, UsedAt: now, CreatedAt: now},
	}, now.Unix())
	if err != nil || len(pending) != 0 {
		t.Fatalf("ApplyRedeemActivations: pending=%v err=%v", pending, err)
	}
	if err := bs.ApplyPromoUsages(ctx, siteID, []fleetproto.PromoUsageSnapshot{
		{ID: 1, PromoCodeID: 10, UserID: 42, BonusAmountMicros: 3_000_000, UsedAt: now},
	}, now.Unix()); err != nil {
		t.Fatal(err)
	}

	// Re-applying same batch must be idempotent (zero duplicate rows).
	if _, err := bs.ApplyRedeemActivations(ctx, siteID, "site-acc", []fleetproto.RedeemActivationSnapshot{
		{ID: 501, Type: "balance", ValueMicros: 10_000_000, Status: "used", UsedBy: &uid, UsedAt: now, CreatedAt: now.Add(-time.Hour)},
	}, now.Unix()); err != nil {
		t.Fatal(err)
	}
	rows, err := db.BalanceSourceLedger.Query().Where(balancesourceledger.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("expected 4 ledger rows, got %d", len(rows))
	}
	byKey := map[string]*ent.BalanceSourceLedger{}
	for _, r := range rows {
		byKey[r.EventKey] = r
	}
	if r := byKey[fleetstore.RedeemEventKey(siteID, 501)]; r == nil || r.Unregistered || r.ReceivedMicros != 7_000_000 || r.ConcessionMicros != 3_000_000 {
		t.Fatalf("unexpected registered code row: %+v", r)
	}
	if r := byKey[fleetstore.RedeemEventKey(siteID, 502)]; r == nil || !r.Unregistered || r.EntryType != fleetstore.EntryTypeUnregistered {
		t.Fatalf("unexpected unregistered balance code row: %+v", r)
	}
	if r := byKey[fleetstore.RedeemEventKey(siteID, 503)]; r == nil || !r.Unregistered || r.EntryType != fleetstore.EntryTypeUnregistered {
		t.Fatalf("unexpected unregistered admin_balance row: %+v", r)
	}
	if r := byKey[fleetstore.PromoEventKey(siteID, 1)]; r == nil || r.Unregistered || r.EntryType != fleetstore.EntryTypePromo || r.ConcessionMicros != 3_000_000 {
		t.Fatalf("unexpected promo row: %+v", r)
	}
}

func TestInviteBonusIdempotentAndRetryable(t *testing.T) {
	ctx := context.Background()
	db := openTestPG(t)
	now := time.Now().UTC().Truncate(time.Second)

	sRow, err := db.Site.Create().
		SetSiteKey("site-inv").
		SetName("INV Site").
		SetDomain("inv.example.test").
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(sRow.ID)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.GateDevice.Create().
		SetDeviceID("dev-inv-01").
		SetName("INV Gate").
		SetSiteKey("site-inv").
		SetPublicKey(base64.StdEncoding.EncodeToString(pub)).
		SetStatus(gatedevice.StatusActive).
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Exec(ctx); err != nil {
		t.Fatal(err)
	}

	gateStore := gatehub.NewEntStore(db)
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:            gateStore,
		DataDir:          t.TempDir(),
		Version:          "test",
		PollWait:         150 * time.Millisecond,
		CallPollInterval: 10 * time.Millisecond,
		NowFn:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Authenticate Gate device
	postJSON := func(url, bearer string, body any, out any) {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
	}
	var ch fleetproto.ChallengeResponse
	postJSON(srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: "dev-inv-01"}, &ch)
	var ar fleetproto.AuthResponse
	postJSON(srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  "dev-inv-01",
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	}, &ar)
	hb := fleetproto.Heartbeat{Protocol: fleetproto.HeartbeatProtocol, Full: true, Version: "1.0.0", Arch: "amd64", Health: &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now}}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	postJSON(srv.URL+"/api/v1/gate/heartbeat", ar.Token, hb, nil)

	var shouldFail atomic.Bool
	shouldFail.Store(true)
	var calls atomic.Int64
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for {
			select {
			case <-stopCh:
				return
			default:
			}
			var poll fleetproto.PollResponse
			postJSON(srv.URL+"/api/v1/gate/poll", ar.Token, fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion, Concurrency: 2}, &poll)
			for _, cmd := range poll.Commands {
				calls.Add(1)
				ok := !shouldFail.Load()
				var cmdErr *fleetproto.CommandError
				if !ok {
					cmdErr = &fleetproto.CommandError{Code: "upstream_unavailable"}
				}
				postJSON(srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", ar.Token, fleetproto.CommandResultRequest{
					Attempt: cmd.Attempt, LeaseToken: cmd.LeaseToken, OK: ok, Result: json.RawMessage(`{"action":"adjust_balance","user_id":99}`), Error: cmdErr, FinishedAt: now.Unix(),
				}, nil)
			}
		}
	}()
	defer func() {
		close(stopCh)
		<-doneCh
	}()

	// Seed inactive invitation code with $5 bonus.
	if err := db.Issue.Create().
		SetOp("op_inv_01").
		SetActor(1).
		SetSiteID(siteID).
		SetKind("invitation").
		SetAmount(0).
		SetBonusMicros(5_000_000).
		SetBonusStatus(fleetstore.BonusStatusInactive).
		SetGrantEpoch(0).
		SetState("issued").
		SetCodeID(777).
		SetCreated(now.Unix()).
		SetTrace("trace-inv").
		Exec(ctx); err != nil {
		t.Fatal(err)
	}

	bs := ingest.NewEntBalanceSourceStore(db)
	uid := int64(99)
	pending, err := bs.ApplyRedeemActivations(ctx, siteID, "site-inv", []fleetproto.RedeemActivationSnapshot{
		{ID: 777, Type: "invitation", ValueMicros: 0, Status: "used", UsedBy: &uid, UsedAt: now, CreatedAt: now.Add(-time.Hour)},
	}, now.Unix())
	if err != nil || len(pending) != 1 || pending[0] != "op_inv_01" {
		t.Fatalf("expected pending op_inv_01, got %v err=%v", pending, err)
	}

	creditor := billing.NewInviteBonusCreditor(db, hub)
	// First attempt fails -> status must become failed.
	if err := creditor.Credit(ctx, siteID, "op_inv_01"); err == nil {
		t.Fatal("expected first credit attempt to fail")
	}
	iss, _ := db.Issue.Query().Where(issue.OpEQ("op_inv_01")).Only(ctx)
	if iss.BonusStatus != fleetstore.BonusStatusFailed {
		t.Fatalf("expected bonus_status=failed, got %q", iss.BonusStatus)
	}

	// Retry succeeds -> status becomes credited and ledger entry created.
	shouldFail.Store(false)
	if err := creditor.Credit(ctx, siteID, "op_inv_01"); err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	iss, _ = db.Issue.Query().Where(issue.OpEQ("op_inv_01")).Only(ctx)
	if iss.BonusStatus != fleetstore.BonusStatusCredited {
		t.Fatalf("expected bonus_status=credited, got %q", iss.BonusStatus)
	}

	// Third call must be a strict no-op (no extra Gate call, no duplicate ledger row).
	callsBefore := calls.Load()
	if err := creditor.Credit(ctx, siteID, "op_inv_01"); err != nil {
		t.Fatalf("expected idempotent credit to return nil, got %v", err)
	}
	if calls.Load() != callsBefore {
		t.Fatalf("expected zero extra Gate calls on idempotent replay, got %d -> %d", callsBefore, calls.Load())
	}
	count, _ := db.BalanceSourceLedger.Query().Where(balancesourceledger.EventKeyEQ("invite-bonus:site-inv:777")).Count(ctx)
	if count != 1 {
		t.Fatalf("expected exactly 1 invite bonus ledger row, got %d", count)
	}
}

func TestBalanceAdjustValidationAndCrossSite403(t *testing.T) {
	ctx := context.Background()
	db := openTestPG(t)
	now := time.Now().UTC().Unix()

	s1, _ := db.Site.Create().SetSiteKey("site-a").SetName("A").SetDomain("a.test").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	_, _ = db.Site.Create().SetSiteKey("site-b").SetName("B").SetDomain("b.test").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)

	app := &core.Server{Database: db, SiteCalls: sitecall.DefaultRegistry()}
	mux := http.NewServeMux()
	users.RegisterRoutes(mux, app)

	// Missing source -> 400 (tested directly via handler via authenticated server wrapper).
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
	singleSiteOps := platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: int64(s1.ID)}},
	}

	// Test helper that injects operator session in memory via core.Server.Sessions isn't needed if we create real session or test through Sessions.
	sessMgr := platform.NewSessionsWithStores(db, nil, platform.RandomToken())
	app.Sessions = sessMgr
	app.Origin = "http://example.com"

	// Create operators for session cookies.
	op1, _ := db.Operator.Create().SetEmail("owner@t.test").SetDisplayName("O").SetPasswordHash("x").SetRoleCode("owner").SetStatus("active").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	op2, _ := db.Operator.Create().SetEmail("ops1@t.test").SetDisplayName("OP").SetPasswordHash("x").SetRoleCode("operator").SetStatus("active").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	_, _ = db.OperatorSiteGrant.Create().SetOperatorID(int64(op2.ID)).SetSiteID(int64(s1.ID)).SetRoleCode("operator").SetCreatedAt(now).Save(ctx)
	_ = owner
	_ = singleSiteOps

	nowTime := time.Now().UTC()
	ownerTok, ownerSess, err := sessMgr.Create(ctx, nowTime, int64(op1.ID), platform.SessionMeta{IP: "127.0.0.1", UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	opsTok, opsSess, err := sessMgr.Create(ctx, nowTime, int64(op2.ID), platform.SessionMeta{IP: "127.0.0.1", UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}

	doPost := func(path, body, tok, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://example.com")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: "sub2api_panel_session", Value: tok})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Owner adjusting balance without source -> 400.
	rec := doPost("/api/admin/users/2/balance?site_key=site-a", `{"operation":"add","balance_micros":5000000}`, ownerTok, ownerSess.CSRFToken())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when source missing, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Single-site operator adjusting balance on unauthorized site-b -> exact 403 (not csrf_rejected)!
	rec2 := doPost("/api/admin/users/2/balance?site_key=site-b", `{"operation":"add","balance_micros":5000000,"source":"gift","received_micros":0}`, opsTok, opsSess.CSRFToken())
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected exact 403 for cross-site balance adjust, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	if strings.Contains(rec2.Body.String(), "csrf_rejected") {
		t.Fatalf("expected authorization 403, got csrf_rejected: %s", rec2.Body.String())
	}
}
