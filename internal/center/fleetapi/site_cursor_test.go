package fleetapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func TestSiteDetailReturnsCursorFields(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	cursorAt := now.Add(-2 * time.Minute).Unix()
	repo := &fakeRepo{
		sites: []SiteRow{
			{
				ID:               1,
				SiteKey:          "site-cur",
				Name:             "Cursor Site",
				HealthStatus:     "healthy",
				CollectorState:   fleetproto.CollectorStateActive,
				UsageCursor:      2225733,
				DBCursorAt:       cursorAt,
				Sub2APIVersion:   "0.2.30",
				ConfigDriftCount: 0,
			},
		},
		devices: []GateDeviceRow{
			{DeviceID: "d-cur", SiteKey: "site-cur", Status: "active", Version: "0.9.0", LastSeenAt: now.Unix()},
		},
	}
	env := newTestEnv(repo)
	env.now = now
	env.presence.states["d-cur"] = GatePresence{Online: true, LastSeenAt: now.Unix()}

	rec := env.do(http.MethodGet, "/api/fleet/sites/site-cur", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var detail SiteDetailView
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	if detail.Gate.UsageCursor != 2225733 {
		t.Fatalf("expected usage_cursor=2225733, got %d", detail.Gate.UsageCursor)
	}
	wantAt := time.Unix(cursorAt, 0).UTC().Format(time.RFC3339)
	if detail.Gate.DBCursorAt == nil || *detail.Gate.DBCursorAt != wantAt {
		t.Fatalf("expected db_cursor_at=%q, got %v", wantAt, detail.Gate.DBCursorAt)
	}
}
