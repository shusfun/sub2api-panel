package exec

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"slices"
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

func TestDeriveRollbackMaxCap(t *testing.T) {
	cases := []struct {
		name    string
		payload time.Duration
		local   time.Duration
		want    time.Duration
	}{
		{"no_local_uses_payload", 120 * time.Minute, 0, 120 * time.Minute},
		{"local_lower_wins", 60 * time.Minute, 30 * time.Minute, 30 * time.Minute},
		{"local_higher_cannot_raise", 60 * time.Minute, 120 * time.Minute, 60 * time.Minute},
		{"equal_caps", 45 * time.Minute, 45 * time.Minute, 45 * time.Minute},
		{"no_payload_uses_local", 0, 30 * time.Minute, 30 * time.Minute},
		{"both_unset_uses_default", 0, 0, fleetproto.DefaultMaxDBRollbackTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeriveRollbackMaxCap(tc.payload, tc.local); got != tc.want {
				t.Fatalf("DeriveRollbackMaxCap(%v, %v) = %v, want %v", tc.payload, tc.local, got, tc.want)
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
		if got := resolveMaxDBRollbackTimeout(0, env(bad), nil); got != 0 {
			t.Fatalf("invalid/empty env %q should mean no local override (0), got %v", bad, got)
		}
	}
}

func TestFilterACLEntriesExcludesDefaultACL(t *testing.T) {
	toc := `;
; Archive created at 2026-12-22 02:00:00 UTC
5558; 0 0 ACL - SCHEMA public pg_database_owner
5561; 0 0 ACL public TABLE account_groups sub2api
5562; 0 0 ACL public SEQUENCE users_id_seq sub2api
2637; 826 57362 DEFAULT ACL public DEFAULT PRIVILEGES FOR TABLES postgres
2638; 826 57363 DEFAULT ACL public DEFAULT PRIVILEGES FOR SEQUENCES postgres
100; 1259 16384 TABLE public acl_audit sub2api
101; 1259 16385 TABLE DATA public users sub2api
malformed line
`
	got, count := filterACLEntries([]byte(toc))
	if count != 3 {
		t.Fatalf("expected 3 object ACL entries, got %d:\n%s", count, string(got))
	}
	out := string(got)
	if strings.Contains(out, "DEFAULT ACL") || strings.Contains(out, "acl_audit") || strings.Contains(out, "TABLE DATA") {
		t.Fatalf("unexpected non-ACL line included:\n%s", out)
	}
	for _, want := range []string{"5558;", "5561;", "5562;"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing expected ACL entry %s in:\n%s", want, out)
		}
	}
}

func TestParseComposeACLPrepOutput(t *testing.T) {
	p, n, err := parseComposeACLPrepOutput([]byte("/tmp/panel-acl.AbCd12\n12\n"))
	if err != nil || p != "/tmp/panel-acl.AbCd12" || n != 12 {
		t.Fatalf("valid output rejected: path=%q count=%d err=%v", p, n, err)
	}
	for _, bad := range []string{
		"",
		"/etc/passwd\n1\n",
		"/tmp/panel-acl/../evil\n1\n",
		"/tmp/panel-acl.bad;rm\n1\n",
		"/tmp/panel-acl.AbCd12\n-1\n",
		"/tmp/panel-acl.AbCd12\n",
	} {
		if _, _, err := parseComposeACLPrepOutput([]byte(bad)); err == nil {
			t.Fatalf("expected invalid prep output %q to fail", bad)
		}
	}
}

func TestRollbackPayloadRequiresMaxCapAndRespectsMin(t *testing.T) {
	ufs := newMemUpgradeFS()
	composePath := filepath.FromSlash("/opt/sub2api/compose.yaml")
	ufs.setFile(composePath, "services:\n  postgres:\n    image: postgres:18-alpine\n  app:\n    image: ghcr.io/wei-shaw/sub2api:0.2.30\n")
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
		MaxDBRollbackTimeout:        90 * time.Minute, // higher than payload 30m -> must NOT raise!
		SkipPullForLocalCompose:     true,
		SkipDownloadForLocalCompose: true,
	})
	deps := SiteExecutorDeps{UpgradeRunner: runner, DeployFS: ufs, DetectOptions: DetectOptions{ComposeDirs: []string{"/opt/sub2api"}}}
	upgExec := newSiteUpgradeExecutor(deps)
	rbExec := newSiteRollbackExecutor(deps)

	// Missing max_db_rollback_timeout_sec rejected with invalid_input on both upgrade and rollback.
	for _, tc := range []struct {
		name string
		fn   func(context.Context, fleetproto.CommandEnvelope) (json.RawMessage, error)
		body string
	}{
		{"upgrade_missing", upgExec, `{"plan_id":"p1","version":"0.2.30","asset_sha256":"` + strings.Repeat("a", 64) + `","urls":["https://example.com/a.tar.gz"]}`},
		{"upgrade_zero", upgExec, `{"plan_id":"p1","version":"0.2.30","asset_sha256":"` + strings.Repeat("a", 64) + `","urls":["https://example.com/a.tar.gz"],"max_db_rollback_timeout_sec":0}`},
		{"upgrade_negative", upgExec, `{"plan_id":"p1","version":"0.2.30","asset_sha256":"` + strings.Repeat("a", 64) + `","urls":["https://example.com/a.tar.gz"],"max_db_rollback_timeout_sec":-5}`},
		{"rollback_missing", rbExec, `{"plan_id":"p1","backup_ref":"bak-1"}`},
		{"rollback_zero", rbExec, `{"plan_id":"p1","backup_ref":"bak-1","max_db_rollback_timeout_sec":0}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.fn(context.Background(), fleetproto.CommandEnvelope{Payload: json.RawMessage(tc.body)})
			var ce *fleetproto.CommandError
			if !errors.As(err, &ce) || ce.Code != errCodeInvalidInput {
				t.Fatalf("expected invalid_input, got %v", err)
			}
		})
	}

	deploy := DeploymentInfo{Mode: DeployModeDockerCompose, WorkDir: "/opt/sub2api", ComposeFile: composePath}
	bakRef, err := runner.Backup(context.Background(), deploy)
	if err != nil {
		t.Fatal(err)
	}
	mPath := filepath.Join("/var/lib/gate/upgrade-backups", bakRef, backupManifestFile)
	rawM, _ := ufs.ReadFile(mPath)
	var m backupManifest
	_ = json.Unmarshal(rawM, &m)
	m.DBBackupSizeBytes = 5 << 30 // derives 105m uncapped
	updatedM, _ := json.Marshal(m)
	_ = ufs.WriteFileAtomic(mPath, updatedM, 0o600)
	cmd.migrationID = "253:253_new.sql"

	// Payload cap 30m wins even though local override is 90m.
	ctx30 := withRollbackMaxCap(context.Background(), 30*time.Minute)
	if d, needsDB := runner.PlanRollbackTimeout(ctx30, deploy, bakRef); !needsDB || d != 30*time.Minute {
		t.Fatalf("expected payload cap 30m (local 90m must not raise), got %v needsDB=%v", d, needsDB)
	}
	// Local cap 20m lowers payload cap 60m.
	runnerLow := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:              "/var/lib/gate",
		OfficialURL:          offSrv.URL,
		OfficialHTTPClient:   offSrv.Client(),
		UpgradeFS:            ufs,
		Cmd:                  cmd,
		MaxDBRollbackTimeout: 20 * time.Minute,
	})
	ctx60 := withRollbackMaxCap(context.Background(), 60*time.Minute)
	if d, needsDB := runnerLow.PlanRollbackTimeout(ctx60, deploy, bakRef); !needsDB || d != 20*time.Minute {
		t.Fatalf("expected local cap 20m to lower payload 60m, got %v needsDB=%v", d, needsDB)
	}
	// No local override uses payload cap 120m directly (derives 105m for 5 GiB).
	runnerNoLocal := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:            "/var/lib/gate",
		OfficialURL:        offSrv.URL,
		OfficialHTTPClient: offSrv.Client(),
		UpgradeFS:          ufs,
		Cmd:                cmd,
	})
	ctx120 := withRollbackMaxCap(context.Background(), 120*time.Minute)
	if d, needsDB := runnerNoLocal.PlanRollbackTimeout(ctx120, deploy, bakRef); !needsDB || d != 105*time.Minute {
		t.Fatalf("expected payload cap 120m to allow 105m, got %v needsDB=%v", d, needsDB)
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
	if !cmd.hasCall("pg_dump -Fc --no-owner") || cmd.hasCall("pg_dump -Fc --no-owner --no-acl") {
		t.Fatalf("compose backup must keep --no-owner and drop --no-acl: %v", cmd.calls)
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

	// Run rollback and verify strict ordering: stop -> terminate -> restore_db -> restore_acl -> app/config -> start -> health.
	cmd.calls = nil
	outcome, err := runner.RollbackWithOutcome(context.Background(), deploy, bakRef)
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if !outcome.DBRestored || outcome.DBRestoreReason != "migration_changed" || !outcome.Health.Healthy {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	wantSteps := []string{"stop_app", "terminate_db_connections", "restore_db", "restore_acl", "restore_app_config", "start_app", "health_wait"}
	gotSteps := make([]string, 0, len(outcome.Steps))
	for _, s := range outcome.Steps {
		gotSteps = append(gotSteps, s.Step)
	}
	if strings.Join(gotSteps, "->") != strings.Join(wantSteps, "->") {
		t.Fatalf("unexpected steps:\n got: %v\nwant: %v", gotSteps, wantSteps)
	}

	stopIdx, termIdx, restoreIdx, prepACLIdx, applyACLIdx, upIdx := -1, -1, -1, -1, -1, -1
	for i, c := range cmd.calls {
		switch {
		case stopIdx == -1 && strings.Contains(c, " stop app"):
			stopIdx = i
		case termIdx == -1 && strings.Contains(c, "pg_terminate_backend"):
			termIdx = i
		case restoreIdx == -1 && strings.Contains(c, "pg_restore --clean --if-exists --single-transaction --no-owner --no-acl --exit-on-error"):
			restoreIdx = i
		case prepACLIdx == -1 && strings.Contains(c, "mktemp /tmp/panel-toc"):
			prepACLIdx = i
		case applyACLIdx == -1 && strings.Contains(c, "pg_restore -L") && strings.Contains(c, "--single-transaction --no-owner --exit-on-error"):
			applyACLIdx = i
		case upIdx == -1 && strings.Contains(c, " up -d --pull never"):
			upIdx = i
		}
	}
	if !(stopIdx >= 0 && stopIdx < termIdx && termIdx < restoreIdx && restoreIdx < prepACLIdx && prepACLIdx < applyACLIdx && applyACLIdx < upIdx) {
		t.Fatalf("commands executed out of order (stop=%d term=%d restore=%d prepACL=%d applyACL=%d up=%d): %v", stopIdx, termIdx, restoreIdx, prepACLIdx, applyACLIdx, upIdx, cmd.calls)
	}
	if !cmd.hasCall(`rm -f "$1"`) {
		t.Fatalf("expected container ACL temp file cleanup call, got: %v", cmd.calls)
	}
}

func TestComposeRollbackACLRestoreFailureReportsAndKeepsSiteUp(t *testing.T) {
	ufs := newMemUpgradeFS()
	composePath := filepath.FromSlash("/opt/sub2api/compose.yaml")
	ufs.setFile(composePath, "services:\n  postgres:\n    image: postgres:18-alpine\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}\n")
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
	agent, _ := newTestAgentForAttach(t, offSrv.URL)
	RegisterSiteExecutors(agent, SiteExecutorDeps{
		UpgradeRunner: runner,
		DeployFS:      ufs,
		DetectOptions: DetectOptions{ComposeDirs: []string{"/opt/sub2api"}},
	})

	deploy := DeploymentInfo{Mode: DeployModeDockerCompose, WorkDir: "/opt/sub2api", ComposeFile: composePath}
	bakRef, err := runner.Backup(context.Background(), deploy)
	if err != nil {
		t.Fatal(err)
	}
	cmd.migrationID = "253:253_new.sql"
	cmd.aclApplyErr = errors.New("permission denied")

	rbFn, _ := agent.Registry().Get(fleetproto.CommandSiteRollback)
	payload, _ := json.Marshal(SiteRollbackPayload{
		PlanID:                  "p_acl",
		BackupRef:               bakRef,
		TargetVersion:           "0.2.30",
		MaxDBRollbackTimeoutSec: 3600,
	})
	raw, rbErr := rbFn(context.Background(), fleetproto.CommandEnvelope{Payload: payload})
	var ce *fleetproto.CommandError
	if !errors.As(rbErr, &ce) || ce.Code != errCodeUpgradeACLRestoreFailed || !strings.Contains(ce.Message, "deploy/official-grants-ro.sql") {
		t.Fatalf("expected acl_restore_failed with grants hint, got %v", rbErr)
	}
	var res SiteRollbackResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if !res.DBRestored || res.DBRestoreReason != errCodeUpgradeACLRestoreFailed || !res.Health.Healthy {
		t.Fatalf("expected DBRestored=true, acl_restore_failed, and app healthy, got %+v", res)
	}
	foundACLStep := false
	for _, s := range res.Steps {
		if s.Step == "restore_acl" && s.Status == "failed" && s.Code == errCodeUpgradeACLRestoreFailed && strings.Contains(s.Detail, "deploy/official-grants-ro.sql") {
			foundACLStep = true
		}
	}
	if !foundACLStep {
		t.Fatalf("expected restore_acl failed step with grants hint, got %+v", res.Steps)
	}
	if !runner.ACLRestoreFailed() {
		t.Fatal("expected runner.ACLRestoreFailed() == true")
	}
	hb := agent.SnapshotFn(context.Background())
	if !slices.Contains(hb.MissingCapabilities, UpgradeReasonACLRestoreFailed) {
		t.Fatalf("expected heartbeat missing_capabilities to include %s, got %v", UpgradeReasonACLRestoreFailed, hb.MissingCapabilities)
	}
	// A subsequent successful ACL restore clears the flag.
	cmd.aclApplyErr = nil
	if _, err := runner.RollbackWithOutcome(context.Background(), deploy, bakRef); err != nil {
		t.Fatalf("expected second rollback to succeed, got %v", err)
	}
	if runner.ACLRestoreFailed() {
		t.Fatal("expected ACLRestoreFailed flag cleared after successful ACL restore")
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

func TestSiteRollbackResultDBRestoredAlwaysSerialized(t *testing.T) {
	raw, err := json.Marshal(SiteRollbackResult{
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
