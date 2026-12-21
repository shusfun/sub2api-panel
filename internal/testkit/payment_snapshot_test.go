package testkit

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/ent/paymentday"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/ingest"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
)

// TestSnapshotPaymentCollectorMatchesSQL is opt-in (PANEL_SNAPSHOT_CHECK=1) and
// skipped by default in CI. It points the shared gate.AttachCollector wiring at
// the local sanitized snapshot DB (28745) using the read-only role and asserts
// center payment_days credited sum equals SQL SUM(amount), not SUM(pay_amount).
func TestSnapshotPaymentCollectorMatchesSQL(t *testing.T) {
	if os.Getenv("PANEL_SNAPSHOT_CHECK") != "1" {
		t.Skip("set PANEL_SNAPSHOT_CHECK=1 to run against local snapshot DB 28745")
	}
	envPath := os.Getenv("SNAPSHOT_ENV_FILE")
	if envPath == "" {
		envPath = filepath.Join(`C:\develop\sub2api-panel`, "deploy", "dev-snapshot", ".runtime", "snapshot.env")
	}
	kv, err := parseSnapshotEnvFile(envPath)
	if err != nil {
		t.Fatalf("parse snapshot env: %v", err)
	}
	roRole := strings.TrimSpace(kv["SNAPSHOT_RO_ROLE"])
	if roRole == "" {
		roRole = previewSnapshotRORole
	}
	roPass := strings.TrimSpace(kv["SNAPSHOT_RO_PASSWORD"])
	pgDB := strings.TrimSpace(kv["SNAPSHOT_PG_DB"])
	if pgDB == "" {
		pgDB = previewSnapshotPGDB
	}
	dsnURL := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(roRole, roPass),
		Host:     previewSnapshotPGHost + ":" + previewSnapshotPGPort,
		Path:     pgDB,
		RawQuery: "sslmode=disable",
	}

	roSQL, err := sql.Open("pgx", dsnURL.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = roSQL.Close() })

	ctx := context.Background()
	var sumAmtF, sumPayF float64
	err = roSQL.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0)::double precision, COALESCE(SUM(pay_amount), 0)::double precision
		FROM public.payment_orders
		WHERE LOWER(status) IN ('completed', 'paid', 'recharging')
	`).Scan(&sumAmtF, &sumPayF)
	if err != nil {
		t.Fatalf("query snapshot payment_orders sum: %v", err)
	}
	wantAmountMicros := fleetproto.FloatToMicrosOrZero(sumAmtF)
	wantPayMicros := fleetproto.FloatToMicrosOrZero(sumPayF)

	// Center DB (isolated test PG)
	centerURL := pgtest.IsolatedURL(t, "snapshot_pay_check")
	centerDB, err := platform.OpenDatabase(ctx, centerURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = centerDB.Close() })
	if err := centerDB.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	nowUnix := time.Now().UTC().Unix()
	sRow, err := centerDB.Site.Create().
		SetSiteKey("site-snap-check").SetName("Snap").SetDomain("127.0.0.1:28747").
		SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	paths := gate.DefaultPaths(t.TempDir())
	loaded := gate.Config{
		Center:     "http://127.0.0.1:19999",
		DeviceID:   "gate_snap_chk",
		SiteKey:    "site-snap-check",
		PrivateKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA==",
	}
	cc, err := gate.NewCenterClientWithHTTP(loaded, &http.Client{}, &http.Client{})
	if err != nil {
		t.Fatal(err)
	}
	agent := gate.NewAgentWithClient(paths, loaded, "0.9.0", cc)
	status, cleanup, err := gate.AttachCollector(ctx, agent, gate.CollectorAttachOptions{
		OfficialDatabaseURL:  gate.NewSecretString(dsnURL.String()),
		OfficialURL:          previewSnapshotOfficialURL,
		DataDir:              paths.DataDir,
		DeployMode:           "gate",
		BatchSize:            500,
		MaxBatchesPerCollect: 2,
	})
	defer cleanup()
	if err != nil {
		t.Fatalf("AttachCollector failed (state=%s): %v", status.State, err)
	}

	ing := ingest.New(
		fleetstore.NewEntStore(centerDB),
		ingest.NewEntSiteStore(centerDB),
		ingest.WithPaymentDays(ingest.NewEntPaymentDayStore(centerDB)),
	)
	// Bound rounds and ingest only PaymentHours + Status so this payment check
	// stays fast even when the snapshot has a large usage_logs history.
	for round := 0; round < 3; round++ {
		rep, tok, err := agent.Collector.Prepare(ctx)
		if err != nil {
			t.Fatalf("Prepare round %d: %v", round, err)
		}
		if tok == 0 {
			break
		}
		payOnly := fleetproto.Report{
			SchemaVersion: rep.SchemaVersion,
			GeneratedAt:   rep.GeneratedAt,
			Status:        rep.Status,
			PaymentHours:  rep.PaymentHours,
		}
		if err := ing.HandleReport(ctx, int64(sRow.ID), payOnly); err != nil {
			t.Fatalf("HandleReport round %d: %v", round, err)
		}
		if err := agent.Collector.Commit(tok); err != nil {
			t.Fatalf("Commit round %d: %v", round, err)
		}
		if len(rep.PaymentHours) == 0 && round > 0 {
			break
		}
	}

	days, err := centerDB.PaymentDay.Query().Where(paymentday.SiteIDEQ(int64(sRow.ID))).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var gotAmt, gotPay int64
	for _, d := range days {
		gotAmt += d.AmountMicros
		gotPay += d.PayAmountMicros
	}
	if gotAmt != wantAmountMicros {
		t.Fatalf("center amount_micros=%d != SQL SUM(amount)=%d (SUM(pay_amount)=%d)", gotAmt, wantAmountMicros, wantPayMicros)
	}
	if gotPay != wantPayMicros {
		t.Fatalf("center pay_amount_micros=%d != SQL SUM(pay_amount)=%d", gotPay, wantPayMicros)
	}
	t.Logf("snapshot payment check OK: days=%d amount_micros=%d pay_amount_micros=%d", len(days), gotAmt, gotPay)
}
