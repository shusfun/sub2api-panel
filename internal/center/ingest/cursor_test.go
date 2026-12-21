package ingest

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func TestHandleReportCursorMonotonicAndIdleZeroWrites(t *testing.T) {
	ctx := context.Background()
	fleet := newMemFleetStore()
	sites := newMemSiteStore()
	sites.state[1] = SiteState{
		ID:             1,
		SiteKey:        "site-cursor",
		CollectorState: fleetproto.CollectorStateActive,
	}
	t1 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	ing := New(fleet, sites, WithNow(func() time.Time { return t1 }))

	rep1 := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   t1,
		Cursor:        &fleetproto.ReportCursor{UsageLogID: 2225733},
	}
	if !rep1.HasChanges() {
		t.Fatal("expected cursor-only report to count as HasChanges")
	}
	if err := ing.HandleReport(ctx, 1, rep1); err != nil {
		t.Fatalf("first cursor report failed: %v", err)
	}
	if got := sites.state[1]; got.UsageCursor != 2225733 || got.DBCursorAt != t1.Unix() || sites.writes != 1 {
		t.Fatalf("unexpected site state after cursor report: %+v writes=%d", got, sites.writes)
	}

	// Replaying identical cursor report must produce zero DB writes.
	if err := ing.HandleReport(ctx, 1, rep1); err != nil {
		t.Fatalf("duplicate cursor report failed: %v", err)
	}
	if sites.writes != 1 {
		t.Fatalf("expected zero extra writes on duplicate cursor report, got writes=%d", sites.writes)
	}

	// Older cursor at newer timestamp must not regress usage_cursor.
	t2 := t1.Add(time.Minute)
	repOlder := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   t2,
		Cursor:        &fleetproto.ReportCursor{UsageLogID: 100},
	}
	if err := ing.HandleReport(ctx, 1, repOlder); err != nil {
		t.Fatalf("older cursor report failed: %v", err)
	}
	if got := sites.state[1]; got.UsageCursor != 2225733 {
		t.Fatalf("usage_cursor regressed: got %d want 2225733", got.UsageCursor)
	}

	// Advancing cursor updates both usage_cursor and db_cursor_at.
	t3 := t2.Add(time.Minute)
	repNext := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   t3,
		Cursor:        &fleetproto.ReportCursor{UsageLogID: 2225800},
	}
	if err := ing.HandleReport(ctx, 1, repNext); err != nil {
		t.Fatalf("advancing cursor report failed: %v", err)
	}
	if got := sites.state[1]; got.UsageCursor != 2225800 || got.DBCursorAt != t3.Unix() {
		t.Fatalf("unexpected state after advance: %+v", got)
	}
}
