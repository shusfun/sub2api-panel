package exec

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

type fakeSettingsClient struct {
	root      map[string]any
	subs      map[string]any
	failSub   string
	updateLog []string
}

func newFakeSettingsClient() *fakeSettingsClient {
	return &fakeSettingsClient{
		root: map[string]any{
			"registration_enabled":    true,
			"email_verify_enabled":    false,
			"default_proxy":           "",
			"tls_fingerprint_enabled": false,
		},
		subs: map[string]any{
			"/panel-rate-limit":  map[string]any{"enabled": true, "user_rpm": float64(60)},
			"/overload-cooldown": map[string]any{"enabled": true, "cooldown_minutes": float64(5)},
		},
	}
}

func (f *fakeSettingsClient) GetSettings(context.Context) (map[string]any, error) {
	raw, _ := json.Marshal(f.root)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func (f *fakeSettingsClient) UpdateSettings(_ context.Context, patch map[string]any) error {
	f.updateLog = append(f.updateLog, "PUT root")
	for k, v := range patch {
		f.root[k] = v
	}
	return nil
}

func (f *fakeSettingsClient) GetSubSetting(_ context.Context, subpath string) (any, error) {
	return f.subs[subpath], nil
}

func (f *fakeSettingsClient) UpdateSubSetting(_ context.Context, subpath string, body any) error {
	f.updateLog = append(f.updateLog, "PUT "+subpath)
	if f.failSub != "" && f.failSub == subpath {
		return errors.New("boom")
	}
	f.subs[subpath] = body
	return nil
}

func TestConfigWhitelistValidation(t *testing.T) {
	if err := ValidateConfigWhitelist(map[string]any{"unknown_secret": "x"}); err == nil {
		t.Fatal("expected unknown field to be rejected")
	}
	if err := ValidateConfigWhitelist(map[string]any{"default_proxy": "ftp://bad"}); err == nil {
		t.Fatal("expected invalid proxy scheme to be rejected")
	}
	if err := ValidateConfigWhitelist(map[string]any{
		"registration_enabled": false,
		"default_proxy":        "http://127.0.0.1:7890",
		"panel_rate_limit":     map[string]any{"enabled": true, "user_rpm": 30},
	}); err != nil {
		t.Fatalf("unexpected error for valid whitelist config: %v", err)
	}
}

func TestConfigCheckAndApplyRollback(t *testing.T) {
	client := newFakeSettingsClient()
	checkExec := newConfigCheckExecutor(client)
	applyExec := newConfigApplyExecutor(client)

	checkPayload, _ := json.Marshal(ConfigCheckPayload{
		TemplateID:      1,
		TemplateVersion: 2,
		Desired: map[string]any{
			"registration_enabled": false,
			"email_verify_enabled": false,
			"panel_rate_limit":     map[string]any{"enabled": true, "user_rpm": float64(30)},
		},
	})
	raw, err := checkExec(context.Background(), fleetproto.CommandEnvelope{Payload: checkPayload})
	if err != nil {
		t.Fatalf("config_check failed: %v", err)
	}
	var chk ConfigCheckResult
	if err := json.Unmarshal(raw, &chk); err != nil {
		t.Fatalf("unmarshal check result: %v", err)
	}
	if chk.Matches || len(chk.Drift) != 2 {
		t.Fatalf("expected 2 drifts, got matches=%v drift=%+v", chk.Matches, chk.Drift)
	}

	// Simulate failure on sub-setting write after root setting succeeded -> must roll back root.
	client.failSub = "/panel-rate-limit"
	applyPayload, _ := json.Marshal(ConfigApplyPayload{
		TemplateID:      1,
		TemplateVersion: 2,
		Desired: map[string]any{
			"registration_enabled": false,
			"panel_rate_limit":     map[string]any{"enabled": true, "user_rpm": float64(30)},
		},
	})
	resRaw, applyErr := applyExec(context.Background(), fleetproto.CommandEnvelope{Payload: applyPayload})
	if applyErr == nil {
		t.Fatal("expected apply error when sub-setting write fails")
	}
	var res ConfigApplyResult
	if err := json.Unmarshal(resRaw, &res); err != nil {
		t.Fatalf("unmarshal apply result: %v", err)
	}
	if !res.RolledBack {
		t.Fatalf("expected rolled_back=true, got %+v", res)
	}
	if got := client.root["registration_enabled"]; got != true {
		t.Fatalf("expected registration_enabled rolled back to true, got %v", got)
	}

	// Clear fault and verify apply succeeds idempotently.
	client.failSub = ""
	resRaw, applyErr = applyExec(context.Background(), fleetproto.CommandEnvelope{Payload: applyPayload})
	if applyErr != nil {
		t.Fatalf("expected apply success, got %v (%s)", applyErr, string(resRaw))
	}
	if got := client.root["registration_enabled"]; got != false {
		t.Fatalf("expected registration_enabled=false, got %v", got)
	}
}

type fakeFileInfo struct {
	name string
	dir  bool
	size int64
}

func (fi fakeFileInfo) Name() string { return fi.name }
func (fi fakeFileInfo) Size() int64  { return fi.size }
func (fi fakeFileInfo) Mode() fs.FileMode {
	if fi.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (fi fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (fi fakeFileInfo) IsDir() bool        { return fi.dir }
func (fi fakeFileInfo) Sys() any           { return nil }

type fakeDirEntry struct{ fi fakeFileInfo }

func (d fakeDirEntry) Name() string               { return d.fi.name }
func (d fakeDirEntry) IsDir() bool                { return d.fi.dir }
func (d fakeDirEntry) Type() fs.FileMode          { return d.fi.Mode().Type() }
func (d fakeDirEntry) Info() (fs.FileInfo, error) { return d.fi, nil }

type fakeFS struct {
	files map[string]string
	dirs  map[string][]string
}

func (f fakeFS) norm(p string) string { return filepath.ToSlash(p) }

func (f fakeFS) Stat(p string) (fs.FileInfo, error) {
	np := f.norm(p)
	if _, ok := f.files[np]; ok {
		return fakeFileInfo{name: filepath.Base(np)}, nil
	}
	if _, ok := f.dirs[np]; ok {
		return fakeFileInfo{name: filepath.Base(np), dir: true}, nil
	}
	return nil, fs.ErrNotExist
}

func (f fakeFS) ReadFile(p string) ([]byte, error) {
	np := f.norm(p)
	content, ok := f.files[np]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(content), nil
}

func (f fakeFS) ReadDir(p string) ([]fs.DirEntry, error) {
	np := f.norm(p)
	names, ok := f.dirs[np]
	if !ok {
		return nil, fs.ErrNotExist
	}
	out := make([]fs.DirEntry, 0, len(names))
	for _, n := range names {
		_, isDir := f.dirs[np+"/"+n]
		out = append(out, fakeDirEntry{fi: fakeFileInfo{name: n, dir: isDir}})
	}
	return out, nil
}

func TestDetectDeploymentModes(t *testing.T) {
	// 1Panel
	fs1Panel := fakeFS{
		files: map[string]string{
			"/opt/1panel/db/core.db":                            "sqlite",
			"/opt/1panel/apps/local/sub2api/docker-compose.yml": "services:\n  sub2api:\n",
		},
		dirs: map[string][]string{
			"/opt/1panel/apps":               {"local"},
			"/opt/1panel/apps/local/sub2api": {"docker-compose.yml"},
		},
	}
	if got := DetectDeployment(fs1Panel, DetectOptions{}); got.Mode != DeployMode1Panel {
		t.Fatalf("expected 1panel, got %+v", got)
	}

	// Docker Compose
	fsCompose := fakeFS{
		files: map[string]string{
			"/opt/sub2api/compose.yaml": "services:\n  app:\n    image: sub2api:latest\n",
		},
	}
	if got := DetectDeployment(fsCompose, DetectOptions{}); got.Mode != DeployModeDockerCompose {
		t.Fatalf("expected docker_compose, got %+v", got)
	}

	// systemd
	fsSystemd := fakeFS{
		files: map[string]string{
			"/etc/systemd/system/sub2api.service": "[Service]\nWorkingDirectory=/srv/sub2api\nExecStart=/usr/local/bin/sub2api serve\n",
		},
	}
	got := DetectDeployment(fsSystemd, DetectOptions{})
	if got.Mode != DeployModeSystemd || got.BinaryPath != "/usr/local/bin/sub2api" || got.WorkDir != "/srv/sub2api" {
		t.Fatalf("unexpected systemd detection: %+v", got)
	}

	// Unknown
	if u := DetectDeployment(fakeFS{}, DetectOptions{}); u.Mode != DeployModeUnknown {
		t.Fatalf("expected unknown, got %+v", u)
	}
}

type fakeUpgradeRunner struct {
	backupRef    string
	applyErr     error
	healthReport HealthReport
	rollbackCall int
	lastBackup   string
}

func (r *fakeUpgradeRunner) Backup(context.Context, DeploymentInfo) (string, error) {
	return r.backupRef, nil
}
func (r *fakeUpgradeRunner) DownloadAndVerify(context.Context, string, []string, string) (string, error) {
	return "/tmp/sub2api.tar.gz", nil
}
func (r *fakeUpgradeRunner) ApplyUpgrade(context.Context, DeploymentInfo, string, string) error {
	return r.applyErr
}
func (r *fakeUpgradeRunner) Rollback(_ context.Context, _ DeploymentInfo, ref string) error {
	r.rollbackCall++
	r.lastBackup = ref
	return nil
}
func (r *fakeUpgradeRunner) WaitHealthy(context.Context, string, time.Duration) (HealthReport, error) {
	return r.healthReport, nil
}

func TestSiteUpgradeAndRollbackExecutors(t *testing.T) {
	runner := &fakeUpgradeRunner{
		backupRef:    "bak-20261220-01",
		healthReport: HealthReport{Healthy: false, Detail: "502"},
	}
	deps := SiteExecutorDeps{
		UpgradeRunner: runner,
		DeployFS: fakeFS{
			files: map[string]string{"/opt/sub2api/docker-compose.yml": "services:\n  sub2api:\n"},
		},
		CurrentVersion: func() string { return "0.2.22" },
	}
	upgExec := newSiteUpgradeExecutor(deps)
	rbExec := newSiteRollbackExecutor(deps)

	// Reject unsupported target version.
	badVer, _ := json.Marshal(SiteUpgradePayload{
		PlanID:                  "upg_1",
		Version:                 "0.2.21",
		AssetSHA256:             strings.Repeat("a", 64),
		URLs:                    []string{"https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.21/app.tar.gz"},
		MaxDBRollbackTimeoutSec: 3600,
	})
	if _, err := upgExec(context.Background(), fleetproto.CommandEnvelope{Payload: badVer}); err == nil {
		t.Fatal("expected unsupported version rejection")
	}

	// Unhealthy after upgrade triggers automatic rollback.
	goodPayload, _ := json.Marshal(SiteUpgradePayload{
		PlanID:                  "upg_1",
		Version:                 "0.2.23",
		AssetSHA256:             strings.Repeat("b", 64),
		URLs:                    []string{"https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.23/app.tar.gz"},
		MaxDBRollbackTimeoutSec: 3600,
	})
	raw, err := upgExec(context.Background(), fleetproto.CommandEnvelope{Payload: goodPayload})
	if err == nil {
		t.Fatal("expected upgrade error when health check is unhealthy")
	}
	var upgRes SiteUpgradeResult
	_ = json.Unmarshal(raw, &upgRes)
	if !upgRes.RolledBack || runner.rollbackCall != 1 || runner.lastBackup != "bak-20261220-01" {
		t.Fatalf("expected automatic rollback with backup_ref, got %+v calls=%d", upgRes, runner.rollbackCall)
	}

	// Reject path-traversal backup_ref in rollback.
	badRB, _ := json.Marshal(SiteRollbackPayload{PlanID: "upg_1", BackupRef: "../etc/passwd", MaxDBRollbackTimeoutSec: 3600})
	if _, err := rbExec(context.Background(), fleetproto.CommandEnvelope{Payload: badRB}); err == nil {
		t.Fatal("expected traversal backup_ref rejection")
	}
}
