package billing_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/ent/balancesourceledger"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/issue"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/ingest"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	gateexec "sub2api-panel/internal/gate/exec"
	"sub2api-panel/internal/server/billing"
)

type testReportSink struct {
	fn func(ctx context.Context, siteKey, deviceID string, report fleetproto.Report) error
}

func (s testReportSink) HandleReport(ctx context.Context, siteKey, deviceID string, report fleetproto.Report) error {
	return s.fn(ctx, siteKey, deviceID, report)
}

type oneShotCollector struct {
	report atomic.Pointer[fleetproto.Report]
	done   atomic.Bool
}

func (c *oneShotCollector) Prepare(context.Context) (fleetproto.Report, uint64, error) {
	if c.done.Load() {
		return fleetproto.Report{}, 0, nil
	}
	rep := c.report.Load()
	if rep == nil {
		return fleetproto.Report{}, 0, nil
	}
	return *rep, 1, nil
}

func (c *oneShotCollector) Commit(token uint64) error {
	if token == 1 {
		c.done.Store(true)
	}
	return nil
}

func (c *oneShotCollector) Abort(uint64) {}

func TestInviteBonusAndCursorEndToEndWithAttachLocalServices(t *testing.T) {
	ctx := context.Background()
	db := openTestPG(t)
	now := time.Now().UTC().Truncate(time.Second)

	sRow, err := db.Site.Create().
		SetSiteKey("site-e2e").
		SetName("E2E Site").
		SetDomain("e2e.example.test").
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
		SetDeviceID("dev-e2e-01").
		SetName("E2E Gate").
		SetSiteKey("site-e2e").
		SetPublicKey(base64.StdEncoding.EncodeToString(pub)).
		SetStatus(gatedevice.StatusActive).
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Exec(ctx); err != nil {
		t.Fatal(err)
	}

	var officialCalls atomic.Int64
	var lastAmount json.Number
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/admin/users/99/balance" && r.Method == http.MethodPost {
			if r.Header.Get("X-API-Key") != "e2e-local-admin-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body struct {
				Balance   json.Number `json:"balance"`
				Operation string      `json:"operation"`
			}
			dec := json.NewDecoder(r.Body)
			dec.UseNumber()
			_ = dec.Decode(&body)
			lastAmount = body.Balance
			officialCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":99,"status":"active","balance":15.0}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer officialSrv.Close()

	// Wire center ingestor with invite bonus creditor.
	var hub *gatehub.Hub
	var creditor *billing.InviteBonusCreditor
	bonusDone := make(chan error, 1)
	fStore := fleetstore.NewEntStore(db)
	ingestor := ingest.New(
		fStore,
		ingest.NewEntSiteStore(db),
		ingest.WithBalanceSources(ingest.NewEntBalanceSourceStore(db)),
		ingest.WithInviteBonusHandler(func(bgCtx context.Context, sID int64, issueOp string) {
			err := creditor.Credit(bgCtx, sID, issueOp)
			select {
			case bonusDone <- err:
			default:
			}
		}),
		ingest.WithNow(func() time.Time { return now }),
	)
	sink := testReportSink{
		fn: func(rctx context.Context, siteKey, _ string, report fleetproto.Report) error {
			if siteKey != "site-e2e" {
				return nil
			}
			return ingestor.HandleReport(rctx, siteID, report)
		},
	}
	gateStore := gatehub.NewEntStore(db)
	hub, err = gatehub.NewHub(gatehub.Options{
		Store:            gateStore,
		ReportSink:       sink,
		DataDir:          t.TempDir(),
		Version:          "test",
		PollWait:         120 * time.Millisecond,
		CallPollInterval: 10 * time.Millisecond,
		NowFn:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	creditor = billing.NewInviteBonusCreditor(db, hub)

	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	centerSrv := httptest.NewServer(mux)
	defer centerSrv.Close()

	cmdPub, cmdKeyID := hub.CommandPublicKey()
	paths := gate.DefaultPaths(t.TempDir())
	cfg := gate.Config{
		Center:           centerSrv.URL,
		DeviceID:         "dev-e2e-01",
		SiteKey:          "site-e2e",
		PrivateKey:       base64.StdEncoding.EncodeToString(priv),
		CommandPublicKey: cmdPub,
		CommandKeyID:     cmdKeyID,
		SiteOfficialURL:  officialSrv.URL,
	}
	if err := gate.SaveConfig(paths.Config, cfg); err != nil {
		t.Fatal(err)
	}
	agent, err := gate.NewAgent(paths, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	agent.HeartbeatEvery = 10 * time.Second

	// Use the SINGLE production wiring entry point (no hand-rolled test registry).
	svcRes := gateexec.AttachLocalServices(ctx, agent, paths, gate.LocalConfig{
		SiteOfficialURL: officialSrv.URL,
		AdminKey:        gate.NewSecretString("e2e-local-admin-key"),
	}, gateexec.LocalServiceOptions{
		DeployMode:         "gate",
		OfficialHTTPClient: officialSrv.Client(),
		DisableOpsSampler:  true,
		Now:                func() time.Time { return now },
	})
	defer svcRes.Cleanup()

	collector := &oneShotCollector{}
	agent.Collector = collector

	runCtx, cancel := context.WithCancel(ctx)
	agentDone := make(chan struct{})
	go func() {
		defer close(agentDone)
		_ = agent.Run(runCtx)
	}()
	defer func() {
		cancel()
		<-agentDone
	}()

	// Initial heartbeat must authenticate and register presence before dispatching.
	if err := agent.HeartbeatOnce(ctx); err != nil {
		t.Fatalf("initial heartbeat failed: %v", err)
	}

	// Seed inactive invitation code with $5 bonus.
	if err := db.Issue.Create().
		SetOp("op_e2e_inv_01").
		SetActor(1).
		SetSiteID(siteID).
		SetKind("invitation").
		SetAmount(0).
		SetBonusMicros(5_000_000).
		SetBonusStatus(fleetstore.BonusStatusInactive).
		SetGrantEpoch(0).
		SetState("issued").
		SetCodeID(997).
		SetCreated(now.Unix()).
		SetTrace("trace-e2e").
		Exec(ctx); err != nil {
		t.Fatal(err)
	}

	// Send real Gate heartbeat report containing both cursor progress and invitation activation.
	uid := int64(99)
	rep := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   now,
		Status: &fleetproto.SiteStatus{
			OfficialVersion: "0.2.30",
			Compatible:      true,
			CollectorState:  fleetproto.CollectorStateActive,
			Health:          "healthy",
			ObservedAt:      now,
		},
		Cursor: &fleetproto.ReportCursor{UsageLogID: 2225733},
		RedeemActivations: []fleetproto.RedeemActivationSnapshot{
			{ID: 997, Type: "invitation", ValueMicros: 0, Status: "used", UsedBy: &uid, UsedAt: now, CreatedAt: now.Add(-time.Hour)},
		},
	}
	collector.report.Store(&rep)
	if err := agent.HeartbeatOnce(ctx); err != nil {
		t.Fatalf("report heartbeat failed: %v", err)
	}

	select {
	case err := <-bonusDone:
		if err != nil {
			t.Fatalf("invite bonus credit failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for invite bonus credit via Gate")
	}

	// Verify cursor persisted on sites row.
	gotSite, err := db.Site.Get(ctx, int(siteID))
	if err != nil {
		t.Fatal(err)
	}
	if gotSite.UsageCursor != 2225733 || gotSite.DbCursorAt != now.Unix() {
		t.Fatalf("expected persisted cursor (2225733, %d), got (%d, %d)", now.Unix(), gotSite.UsageCursor, gotSite.DbCursorAt)
	}

	// Verify issue credited, ledger written once, official API called once with exact decimal "5".
	iss, err := db.Issue.Query().Where(issue.OpEQ("op_e2e_inv_01")).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if iss.BonusStatus != fleetstore.BonusStatusCredited {
		t.Fatalf("expected bonus_status=credited, got %q", iss.BonusStatus)
	}
	if officialCalls.Load() != 1 || lastAmount.String() != "5" {
		t.Fatalf("expected 1 official balance call with amount=5, got calls=%d amount=%s", officialCalls.Load(), lastAmount.String())
	}
	ledgerCount, err := db.BalanceSourceLedger.Query().Where(balancesourceledger.EventKeyEQ("invite-bonus:site-e2e:997")).Count(ctx)
	if err != nil || ledgerCount != 1 {
		t.Fatalf("expected 1 ledger row, got count=%d err=%v", ledgerCount, err)
	}

	// Duplicate collection + duplicate credit MUST NOT double-charge.
	if err := ingestor.HandleReport(ctx, siteID, rep); err != nil {
		t.Fatalf("duplicate ingest report failed: %v", err)
	}
	if err := creditor.Credit(ctx, siteID, "op_e2e_inv_01"); err != nil {
		t.Fatalf("duplicate credit call failed: %v", err)
	}
	if officialCalls.Load() != 1 {
		t.Fatalf("duplicate collection caused duplicate official charge: calls=%d", officialCalls.Load())
	}
	ledgerCount, _ = db.BalanceSourceLedger.Query().Where(balancesourceledger.EventKeyEQ("invite-bonus:site-e2e:997")).Count(ctx)
	if ledgerCount != 1 {
		t.Fatalf("expected 1 ledger row after duplicate report, got %d", ledgerCount)
	}
}
