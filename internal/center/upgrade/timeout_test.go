package upgrade

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
)

func TestUpgradeCommandTTLMatchesMaxDBRollback(t *testing.T) {
	cases := []struct {
		name       string
		maxDB      time.Duration
		wantCapSec int
		wantUpg    time.Duration
		wantRB     time.Duration
		minCover   time.Duration
	}{
		{
			name:       "default_60m",
			maxDB:      0,
			wantCapSec: 3600,
			wantUpg:    105 * time.Minute,
			wantRB:     76 * time.Minute,
			minCover:   60*time.Minute + 10*time.Minute,
		},
		{
			name:       "custom_120m",
			maxDB:      120 * time.Minute,
			wantCapSec: 7200,
			wantUpg:    165 * time.Minute,
			wantRB:     136 * time.Minute,
			minCover:   120*time.Minute + 10*time.Minute,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemUpgradeStore()
			store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", SiteName: "Canary", Version: "0.2.29", DeviceID: "d1", GateOnline: true, HealthStatus: "healthy"}
			rel := fakeReleases{releases: []ghrelease.Release{{
				Tag:       "v0.2.30",
				Published: time.Unix(1_760_000_000, 0),
				Assets: []ghrelease.Asset{{
					Name:   "sub2api-linux-amd64.tar.gz",
					URL:    "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.30/app.tar.gz",
					Digest: "sha256:" + strings.Repeat("d", 64),
				}},
			}}}
			disp := &fakeCmdDisp{cmds: map[string]*gatehub.CommandRecord{}}
			svc, err := NewService(Options{
				Store:                store,
				Releases:             rel,
				Dispatcher:           disp,
				MaxDBRollbackTimeout: tc.maxDB,
				VerifyTOTP:           func(context.Context, int64, string, time.Time) error { return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := svc.upgradeCommandTTL(); got != tc.wantUpg || got < tc.minCover {
				t.Fatalf("upgradeCommandTTL=%v want=%v minCover=%v", got, tc.wantUpg, tc.minCover)
			}
			if got := svc.rollbackCommandTTL(); got != tc.wantRB || got < tc.minCover {
				t.Fatalf("rollbackCommandTTL=%v want=%v minCover=%v", got, tc.wantRB, tc.minCover)
			}
			owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
			planID, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.30", Waves: [][]string{{"s1"}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.Start(context.Background(), owner, planID, "123456"); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.AdvanceOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(disp.ttls) != 1 || disp.ttls[0] != tc.wantUpg {
				t.Fatalf("enqueued upgrade TTL=%v want=%v", disp.ttls, tc.wantUpg)
			}
			var upgPayload struct {
				MaxDBRollbackTimeoutSec int `json:"max_db_rollback_timeout_sec"`
			}
			if err := json.Unmarshal(disp.payloads[0], &upgPayload); err != nil {
				t.Fatal(err)
			}
			if upgPayload.MaxDBRollbackTimeoutSec != tc.wantCapSec {
				t.Fatalf("upgrade payload max_db_rollback_timeout_sec=%d want=%d", upgPayload.MaxDBRollbackTimeoutSec, tc.wantCapSec)
			}
			// Trigger rollback via failed command and assert rollback command TTL and payload cap.
			ws, _ := store.ListWaves(context.Background(), planID)
			cmdID := ws[0].Sites[0].CommandID
			disp.cmds[cmdID].Status = fleetproto.CommandStatusSucceeded
			disp.cmds[cmdID].Result = []byte(`{"backup_ref":"bak-1"}`)
			_, _ = svc.AdvanceOnce(context.Background())
			store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", SiteName: "Canary", Version: "0.2.30", DeviceID: "d1", GateOnline: true, HealthStatus: "unhealthy"}
			_, _ = svc.AdvanceOnce(context.Background())
			if len(disp.ttls) != 2 || disp.kinds[1] != fleetproto.CommandSiteRollback || disp.ttls[1] != tc.wantRB {
				t.Fatalf("enqueued commands=%v ttls=%v want rollback TTL=%v", disp.kinds, disp.ttls, tc.wantRB)
			}
			var rbPayload struct {
				MaxDBRollbackTimeoutSec int `json:"max_db_rollback_timeout_sec"`
			}
			if err := json.Unmarshal(disp.payloads[1], &rbPayload); err != nil {
				t.Fatal(err)
			}
			if rbPayload.MaxDBRollbackTimeoutSec != tc.wantCapSec {
				t.Fatalf("rollback payload max_db_rollback_timeout_sec=%d want=%d", rbPayload.MaxDBRollbackTimeoutSec, tc.wantCapSec)
			}
		})
	}
}
