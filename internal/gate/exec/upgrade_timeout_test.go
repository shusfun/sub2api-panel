package exec

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func TestDeriveDBRollbackTimeout(t *testing.T) {
	cases := []struct {
		name   string
		size   int64
		maxCap time.Duration
		want   time.Duration
	}{
		{"zero_uses_floor", 0, 0, 5 * time.Minute},
		{"negative_uses_floor", -1024, 0, 5 * time.Minute},
		{"small_10mib", 10 << 20, 0, 5*time.Minute + 11*time.Second},
		{"real_snapshot_593mib", 622352561, 0, 5*time.Minute + 695*time.Second},
		{"one_gib", 1 << 30, 0, 25 * time.Minute},
		{"three_gib_hits_default_cap", 3 << 30, 0, 60 * time.Minute},
		{"huge_no_overflow", math.MaxInt64, 0, 60 * time.Minute},
		{"custom_cap_120m_allows_5gib", 5 << 30, 120 * time.Minute, 105 * time.Minute},
		{"custom_cap_below_floor_clamps", 10 << 20, 3 * time.Minute, 3 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeriveDBRollbackTimeout(tc.size, tc.maxCap); got != tc.want {
				t.Fatalf("DeriveDBRollbackTimeout(%d, %v) = %v, want %v", tc.size, tc.maxCap, got, tc.want)
			}
		})
	}
}

func TestResolveMaxDBRollbackTimeout(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == EnvMaxDBRollbackTimeout {
				return v
			}
			return ""
		}
	}
	if got := resolveMaxDBRollbackTimeout(45*time.Minute, env("90m"), nil); got != 45*time.Minute {
		t.Fatalf("explicit override should win, got %v", got)
	}
	if got := resolveMaxDBRollbackTimeout(0, env("90m"), nil); got != 90*time.Minute {
		t.Fatalf("valid env override failed, got %v", got)
	}
	for _, bad := range []string{"", "   ", "0s", "-5m", "not-a-duration"} {
		if got := resolveMaxDBRollbackTimeout(0, env(bad), nil); got != fleetproto.DefaultMaxDBRollbackTimeout {
			t.Fatalf("invalid env %q should fall back to default, got %v", bad, got)
		}
	}
}

func TestComposeRollbackDBRestoreOrderAndPlanTimeout(t *testing.T) {
	ufs := newMemUpgradeFS()
	composePath := filepath.FromSlash("/opt/sub2api/compose.yaml")
	origCompose := "services:\n  postgres:\n    image: postgres:18-alpine\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}\n"
	ufs.setFile(composePath, origCompose)

	cmd := newFakeCmdExec(ufs)
	var healthy atomic.Bool
	healthy.Store(true)
	var curVer atomic.Value
	curVer.Store("0.2.30")
	offSrv := newOfficialVersionServer(t, &curVer, &healthy)
	defer offSrv.Close()

	runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:                     "/var/lib/gate",
		OfficialURL:                 offSrv.URL,
		OfficialHTTPClient:          offSrv.Client(),
		UpgradeFS:                   ufs,
		Cmd:                         cmd,
		SkipPullForLocalCompose:     true,
		SkipDownloadForLocalCompose: true,
		HealthPollInterval:          5 * time.Millisecond,
	})
	deploy := DeploymentInfo{Mode: DeployModeDockerCompose, WorkDir: "/opt/sub2api", ComposeFile: composePath}
	bakRef, err := runner.Backup(context.Background(), deploy)
	if err != nil {
		t.Fatalf("backup failed: %v", err)
	}

	// Unchanged migration -> short app-only rollback timeout.
	if d, needsDB := runner.PlanRollbackTimeout(context.Background(), deploy, bakRef); needsDB || d != DefaultAppRollbackTimeout {
		t.Fatalf("expected short app-only timeout, got %v needsDB=%v", d, needsDB)
	}

	// Simulate migration change and 1 GiB backup recorded in manifest.
	mPath := filepath.Join("/var/lib/gate/upgrade-backups", bakRef, backupManifestFile)
	rawM, _ := ufs.ReadFile(mPath)
	var m backupManifest
	_ = json.Unmarshal(rawM, &m)
	m.DBBackupSizeBytes = 1 << 30
	updatedM, _ := json.Marshal(m)
	_ = ufs.WriteFileAtomic(mPath, updatedM, 0o600)
	cmd.migrationID = "253:253_new.sql"

	if d, needsDB := runner.PlanRollbackTimeout(context.Background(), deploy, bakRef); !needsDB || d != 25*time.Minute {
		t.Fatalf("expected size-scaled DB timeout 25m, got %v needsDB=%v", d, needsDB)
	}

	// Run rollback and verify strict ordering: stop -> terminate -> restore -> app/config -> start -> health.
	cmd.calls = nil
	outcome, err := runner.RollbackWithOutcome(context.Background(), deploy, bakRef)
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if !outcome.DBRestored || outcome.DBRestoreReason != "migration_changed" || !outcome.Health.Healthy {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	wantSteps := []string{"stop_app", "terminate_db_connections", "restore_db", "restore_app_config", "start_app", "health_wait"}
	gotSteps := make([]string, 0, len(outcome.Steps))
	for _, s := range outcome.Steps {
		gotSteps = append(gotSteps, s.Step)
	}
	if strings.Join(gotSteps, "->") != strings.Join(wantSteps, "->") {
		t.Fatalf("unexpected steps:\n got: %v\nwant: %v", gotSteps, wantSteps)
	}

	stopIdx, termIdx, restoreIdx, upIdx := -1, -1, -1, -1
	for i, c := range cmd.calls {
		switch {
		case stopIdx == -1 && strings.Contains(c, " stop app"):
			stopIdx = i
		case termIdx == -1 && strings.Contains(c, "pg_terminate_backend"):
			termIdx = i
		case restoreIdx == -1 && strings.Contains(c, "pg_restore --clean --if-exists --single-transaction --no-owner --no-acl"):
			restoreIdx = i
		case upIdx == -1 && strings.Contains(c, " up -d --pull never"):
			upIdx = i
		}
	}
	if !(stopIdx >= 0 && stopIdx < termIdx && termIdx < restoreIdx && restoreIdx < upIdx) {
		t.Fatalf("commands executed out of order (stop=%d term=%d restore=%d up=%d): %v", stopIdx, termIdx, restoreIdx, upIdx, cmd.calls)
	}
}

func TestComposeRollbackTimeoutRunsCleanupWithoutStartingApp(t *testing.T) {
	ufs := newMemUpgradeFS()
	composePath := filepath.FromSlash("/opt/sub2api/compose.yaml")
	ufs.setFile(composePath, "services:\n  postgres:\n    image: postgres:18-alpine\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}\n")
	cmd := newFakeCmdExec(ufs)
	runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:                     "/var/lib/gate",
		OfficialURL:                 "http://127.0.0.1:18080",
		UpgradeFS:                   ufs,
		Cmd:                         cmd,
		SkipPullForLocalCompose:     true,
		SkipDownloadForLocalCompose: true,
	})
	deploy := DeploymentInfo{Mode: DeployModeDockerCompose, WorkDir: "/opt/sub2api", ComposeFile: composePath}
	bakRef, err := runner.Backup(context.Background(), deploy)
	if err != nil {
		t.Fatalf("backup failed: %v", err)
	}
	cmd.migrationID = "253:253_new.sql"
	cmd.calls = nil
	cmd.runCtxErrs = map[string]error{}

	// Simulate parent context cancellation/deadline during pg_restore.
	rbCtx, cancel := context.WithCancel(context.Background())
	cmd.restoreHook = func(context.Context) error {
		cancel()
		return context.DeadlineExceeded
	}
	outcome, rbErr := runner.RollbackWithOutcome(rbCtx, deploy, bakRef)
	if rbErr == nil {
		t.Fatal("expected rollback failure on restore timeout")
	}
	if outcome.DBRestored || outcome.DBRestoreReason != "migration_changed_restore_failed" {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	wantSteps := []string{"stop_app", "terminate_db_connections", "restore_db", "cleanup_db_connections"}
	gotSteps := make([]string, 0, len(outcome.Steps))
	for _, s := range outcome.Steps {
		gotSteps = append(gotSteps, s.Step)
	}
	if strings.Join(gotSteps, "->") != strings.Join(wantSteps, "->") {
		t.Fatalf("unexpected steps:\n got: %v\nwant: %v", gotSteps, wantSteps)
	}
	if cmd.hasCall(" up -d") {
		t.Fatalf("must not start app after failed db restore: %v", cmd.calls)
	}
	termCount := 0
	for _, c := range cmd.calls {
		if strings.Contains(c, "pg_terminate_backend") {
			termCount++
			if ctxErr := cmd.runCtxErrs[c]; ctxErr != nil {
				t.Fatalf("cleanup terminate must run with fresh non-cancelled context, got %v", ctxErr)
			}
		}
	}
	if termCount != 2 {
		t.Fatalf("expected terminate before restore AND after failure (2 calls), got %d: %v", termCount, cmd.calls)
	}
	if !cmd.hasCall("pkill -x pg_restore") {
		t.Fatalf("expected compose orphan pg_restore cleanup call, got: %v", cmd.calls)
	}
}

func TestSiteUpgradeResultDBRestoredAlwaysSerialized(t *testing.T) {
	raw, err := json.Marshal(SiteUpgradeResult{
		PlanID:     "p1",
		DBRestored: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"db_restored":false`) {
		t.Fatalf("expected explicit db_restored:false in JSON, got %s", string(raw))
	}
}
