package exec

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

type memUpgradeFS struct {
	mu          sync.Mutex
	files       map[string][]byte
	dirs        map[string]bool
	unwritable  map[string]bool
	renameCount int
}

func newMemUpgradeFS() *memUpgradeFS {
	return &memUpgradeFS{
		files:      map[string][]byte{},
		dirs:       map[string]bool{"/": true},
		unwritable: map[string]bool{},
	}
}

func (m *memUpgradeFS) norm(p string) string {
	return filepath.ToSlash(filepath.Clean(p))
}

func (m *memUpgradeFS) setFile(p string, content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := m.norm(p)
	m.files[np] = []byte(content)
	dir := filepath.ToSlash(filepath.Dir(np))
	for dir != "." && dir != "/" {
		m.dirs[dir] = true
		next := filepath.ToSlash(filepath.Dir(dir))
		if next == dir {
			break
		}
		dir = next
	}
}

func (m *memUpgradeFS) getFile(p string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[m.norm(p)]
	return string(b), ok
}

func (m *memUpgradeFS) Stat(p string) (fs.FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := m.norm(p)
	if b, ok := m.files[np]; ok {
		return fakeFileInfo{name: filepath.Base(np), size: int64(len(b))}, nil
	}
	if m.dirs[np] {
		return fakeFileInfo{name: filepath.Base(np), dir: true}, nil
	}
	return nil, fs.ErrNotExist
}

func (m *memUpgradeFS) ReadFile(p string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[m.norm(p)]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), b...), nil
}

func (m *memUpgradeFS) ReadDir(p string) ([]fs.DirEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := strings.TrimSuffix(m.norm(p), "/")
	prefix := np + "/"
	seen := map[string]bool{}
	var out []fs.DirEntry
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			name := strings.SplitN(rest, "/", 2)[0]
			if !seen[name] {
				seen[name] = true
				isDir := strings.Contains(rest, "/")
				out = append(out, fakeDirEntry{fi: fakeFileInfo{name: name, dir: isDir}})
			}
		}
	}
	for k := range m.dirs {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			name := strings.SplitN(rest, "/", 2)[0]
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, fakeDirEntry{fi: fakeFileInfo{name: name, dir: true}})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (m *memUpgradeFS) MkdirAll(p string, _ fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := m.norm(p)
	if m.unwritable[np] {
		return fs.ErrPermission
	}
	m.dirs[np] = true
	return nil
}

func (m *memUpgradeFS) WriteFileAtomic(p string, data []byte, _ fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := m.norm(p)
	m.files[np] = append([]byte(nil), data...)
	m.dirs[filepath.ToSlash(filepath.Dir(np))] = true
	return nil
}

func (m *memUpgradeFS) CopyFile(src, dst string, _ fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[m.norm(src)]
	if !ok {
		return fs.ErrNotExist
	}
	nd := m.norm(dst)
	m.files[nd] = append([]byte(nil), b...)
	m.dirs[filepath.ToSlash(filepath.Dir(nd))] = true
	return nil
}

func (m *memUpgradeFS) Rename(oldPath, newPath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	no := m.norm(oldPath)
	b, ok := m.files[no]
	if !ok {
		return fs.ErrNotExist
	}
	nn := m.norm(newPath)
	m.files[nn] = b
	delete(m.files, no)
	m.renameCount++
	return nil
}

func (m *memUpgradeFS) Remove(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, m.norm(p))
	return nil
}

func (m *memUpgradeFS) RemoveAll(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := strings.TrimSuffix(m.norm(p), "/")
	prefix := np + "/"
	delete(m.files, np)
	delete(m.dirs, np)
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			delete(m.files, k)
		}
	}
	for k := range m.dirs {
		if strings.HasPrefix(k, prefix) {
			delete(m.dirs, k)
		}
	}
	return nil
}

func (m *memUpgradeFS) CreateTempCheck(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := m.norm(dir)
	if m.unwritable[np] {
		return fs.ErrPermission
	}
	m.dirs[np] = true
	return nil
}

type memWriteCloser struct {
	buf bytes.Buffer
	on  func([]byte)
}

func (w *memWriteCloser) Write(p []byte) (int, error) { return w.buf.Write(p) }
func (w *memWriteCloser) Close() error                { w.on(w.buf.Bytes()); return nil }

func (m *memUpgradeFS) OpenWrite(p string, _ fs.FileMode) (io.WriteCloser, error) {
	np := m.norm(p)
	return &memWriteCloser{on: func(b []byte) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.files[np] = append([]byte(nil), b...)
		m.dirs[filepath.ToSlash(filepath.Dir(np))] = true
	}}, nil
}

func (m *memUpgradeFS) OpenRead(p string) (io.ReadCloser, error) {
	b, err := m.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

type fakeCmdExec struct {
	mu          sync.Mutex
	calls       []string
	lookOK      map[string]bool
	failMatch   string
	migrationID string
	restoreErr  error
	aclPrepOut  string
	aclPrepErr  error
	aclApplyErr error
	tocOutput   string
	restoreHook func(ctx context.Context) error
	runCtxErrs  map[string]error
	ufs         *memUpgradeFS
}

const defaultFakeTOC = `;
; Archive created at 2026-12-22 02:00:00 UTC
5558; 0 0 ACL - SCHEMA public pg_database_owner
5567; 0 0 ACL public TABLE accounts sub2api
5787; 0 0 ACL public TABLE usage_logs sub2api
5825; 0 0 ACL public TABLE users sub2api
2637; 826 57362 DEFAULT ACL public DEFAULT PRIVILEGES FOR TABLES postgres
100; 1259 16384 TABLE public acl_audit sub2api
`

func newFakeCmdExec(ufs *memUpgradeFS) *fakeCmdExec {
	return &fakeCmdExec{
		lookOK:      map[string]bool{"systemctl": true, "docker": true, "pg_dump": true, "pg_restore": true, "psql": true},
		migrationID: "252:252_init.sql",
		aclPrepOut:  "/tmp/panel-acl.Test01\n4\n",
		tocOutput:   defaultFakeTOC,
		runCtxErrs:  map[string]error{},
		ufs:         ufs,
	}
}

func (f *fakeCmdExec) LookPath(file string) (string, error) {
	if f.lookOK[file] {
		return "/usr/bin/" + file, nil
	}
	return "", errors.New("not found")
}

func (f *fakeCmdExec) Run(ctx context.Context, _ []string, name string, args ...string) ([]byte, []byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	if f.runCtxErrs != nil {
		f.runCtxErrs[line] = ctx.Err()
	}
	mig := f.migrationID
	failMatch := f.failMatch
	aclApplyErr := f.aclApplyErr
	f.mu.Unlock()
	if failMatch != "" && strings.Contains(line, failMatch) {
		return nil, []byte("simulated secret stderr"), errors.New("command failed")
	}
	if aclApplyErr != nil && name == "pg_restore" && strings.Contains(line, "-L ") {
		return nil, []byte("permission denied"), aclApplyErr
	}
	if strings.Contains(line, "pg_terminate_backend") {
		return []byte("2\n"), nil, nil
	}
	if strings.Contains(line, "schema_migrations") {
		return []byte(mig + "\n"), nil, nil
	}
	return []byte("ok\n"), nil, nil
}

func (f *fakeCmdExec) RunStreamToFile(_ context.Context, _ []string, dstPath string, _ int64, name string, args ...string) (int64, error) {
	line := name + " " + strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	toc := f.tocOutput
	failMatch := f.failMatch
	f.mu.Unlock()
	if failMatch != "" && strings.Contains(line, failMatch) {
		return 0, errors.New("command failed")
	}
	if name == "pg_restore" && len(args) > 0 && args[0] == "-l" {
		f.ufs.setFile(dstPath, toc)
		return int64(len(toc)), nil
	}
	dump := []byte("-- fake pg_dump\nSELECT 1;\n")
	f.ufs.setFile(dstPath, string(dump))
	return int64(len(dump)), nil
}

func (f *fakeCmdExec) RunStreamFromFile(ctx context.Context, env []string, srcPath string, name string, args ...string) error {
	_, _, err := f.RunStreamFromFileOutput(ctx, env, srcPath, name, args...)
	return err
}

func (f *fakeCmdExec) RunStreamFromFileOutput(ctx context.Context, _ []string, srcPath string, name string, args ...string) ([]byte, []byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	hook := f.restoreHook
	rerr := f.restoreErr
	aclPrepOut := f.aclPrepOut
	aclPrepErr := f.aclPrepErr
	aclApplyErr := f.aclApplyErr
	f.mu.Unlock()
	if _, ok := f.ufs.getFile(srcPath); !ok {
		return nil, nil, fs.ErrNotExist
	}
	if strings.Contains(line, "mktemp /tmp/panel-toc") {
		if aclPrepErr != nil {
			return nil, []byte("prep failed"), aclPrepErr
		}
		return []byte(aclPrepOut), nil, nil
	}
	if strings.Contains(line, "pg_restore -L") {
		if aclApplyErr != nil {
			return nil, []byte("acl apply failed"), aclApplyErr
		}
		return nil, nil, nil
	}
	if hook != nil {
		return nil, nil, hook(ctx)
	}
	if rerr != nil {
		return nil, nil, rerr
	}
	return nil, nil, nil
}

func (f *fakeCmdExec) hasCall(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

func makeTestTarGz(t *testing.T, binContent []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{
		Name:     "sub2api",
		Mode:     0o755,
		Size:     int64(len(binContent)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binContent); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func newOfficialVersionServer(t *testing.T, version *atomic.Value, healthy *atomic.Bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/api/v1/settings/public":
			ver, _ := version.Load().(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"code":0,"data":{"version":%q}}`, ver)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestHostUpgradeRunnerSystemdSuccessAndRetention(t *testing.T) {
	ufs := newMemUpgradeFS()
	ufs.setFile("/etc/systemd/system/sub2api.service", "[Service]\nWorkingDirectory=/opt/sub2api\nExecStart=/opt/sub2api/sub2api\n")
	ufs.setFile("/opt/sub2api/sub2api", "old-binary-v0.2.29")
	ufs.setFile("/etc/sub2api/config.yaml", "server:\n  port: 8080\n")

	cmd := newFakeCmdExec(ufs)
	tarBytes, tarSHA := makeTestTarGz(t, []byte("new-binary-v0.2.30"))
	dlSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarBytes)
	}))
	defer dlSrv.Close()

	var curVer atomic.Value
	curVer.Store("0.2.29")
	var healthy atomic.Bool
	healthy.Store(true)
	offSrv := newOfficialVersionServer(t, &curVer, &healthy)
	defer offSrv.Close()

	tick := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:             "/var/lib/gate",
		OfficialURL:         offSrv.URL,
		OfficialDatabaseURL: "postgres://sub2api:secret@127.0.0.1:5432/sub2api?sslmode=disable",
		OfficialHTTPClient:  offSrv.Client(),
		PublicHTTPClient:    dlSrv.Client(),
		UpgradeFS:           ufs,
		Cmd:                 cmd,
		Retention:           5,
		HealthPollInterval:  5 * time.Millisecond,
		Now:                 func() time.Time { return tick },
	})

	// Seed 6 older backups to verify retention cap keeps newest 5.
	for i := 1; i <= 6; i++ {
		ufs.setFile(fmt.Sprintf("/var/lib/gate/upgrade-backups/bak-20261220T00000%dZ-000%d/manifest.json", i, i), `{}`)
	}

	// Simulate official server switching version once systemctl start executes.
	origRun := &versionSwitchCmd{fakeCmdExec: cmd, onStart: func() { curVer.Store("0.2.30") }}
	runner.cmd = origRun

	deps := SiteExecutorDeps{
		UpgradeRunner:  runner,
		DeployFS:       ufs,
		CurrentVersion: func() string { return "0.2.29" },
	}
	execFn := newSiteUpgradeExecutor(deps)
	payload, _ := json.Marshal(SiteUpgradePayload{
		PlanID:                  "upg_sys_ok",
		Version:                 "0.2.30",
		AssetSHA256:             tarSHA,
		URLs:                    []string{dlSrv.URL + "/sub2api_0.2.30_linux_amd64.tar.gz"},
		HealthTimeoutSec:        2,
		MaxDBRollbackTimeoutSec: 3600,
	})
	raw, err := execFn(context.Background(), fleetproto.CommandEnvelope{Payload: payload})
	if err != nil {
		t.Fatalf("expected systemd upgrade success, got %v (%s)", err, string(raw))
	}
	var res SiteUpgradeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.DeployMode != DeployModeSystemd || !res.Health.Healthy || res.Health.Version != "0.2.30" || res.RolledBack {
		t.Fatalf("unexpected result: %+v", res)
	}
	if gotBin, _ := ufs.getFile("/opt/sub2api/sub2api"); gotBin != "new-binary-v0.2.30" {
		t.Fatalf("expected replaced binary, got %q", gotBin)
	}
	if !cmd.hasCall("pg_dump -Fc --no-owner") || cmd.hasCall("pg_dump -Fc --no-owner --no-acl") || !cmd.hasCall("systemctl stop sub2api.service") || !cmd.hasCall("systemctl start sub2api.service") {
		t.Fatalf("missing expected systemd/pg_dump commands (must keep --no-owner and omit --no-acl): %v", cmd.calls)
	}
	if len(res.Steps) < 6 {
		t.Fatalf("expected all upgrade steps recorded, got %+v", res.Steps)
	}
	entries, _ := ufs.ReadDir("/var/lib/gate/upgrade-backups")
	if len(entries) != 5 {
		t.Fatalf("expected backup retention cap=5, got %d (%v)", len(entries), entries)
	}
}

type versionSwitchCmd struct {
	*fakeCmdExec
	onStart func()
}

func (v *versionSwitchCmd) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, []byte, error) {
	out, errOut, err := v.fakeCmdExec.Run(ctx, env, name, args...)
	if err == nil && name == "systemctl" && len(args) > 0 && args[0] == "start" && v.onStart != nil {
		v.onStart()
	}
	return out, errOut, err
}

func TestHostUpgradeRunnerSystemdRollbackMigrationGated(t *testing.T) {
	for _, tc := range []struct {
		name           string
		postMigration  string
		wantDBRestored bool
		wantReason     string
		wantRestore    bool
		wantSteps      []string
	}{
		{
			name:           "unchanged_skips_db_restore",
			postMigration:  "252:252_init.sql",
			wantDBRestored: false,
			wantReason:     "migration_unchanged",
			wantRestore:    false,
			wantSteps:      []string{"validate", "detect_deploy", "backup", "download_verify", "apply_upgrade", "health_wait", "restore_app_config", "restore_db", "restore_acl", "rollback"},
		},
		{
			name:           "changed_restores_db",
			postMigration:  "253:253_new_col.sql",
			wantDBRestored: true,
			wantReason:     "migration_changed",
			wantRestore:    true,
			wantSteps:      []string{"validate", "detect_deploy", "backup", "download_verify", "apply_upgrade", "health_wait", "stop_app", "terminate_db_connections", "restore_db", "restore_acl", "restore_app_config", "start_app", "health_wait", "rollback"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ufs := newMemUpgradeFS()
			ufs.setFile("/etc/systemd/system/sub2api.service", "[Service]\nWorkingDirectory=/opt/sub2api\nExecStart=/opt/sub2api/sub2api\n")
			ufs.setFile("/opt/sub2api/sub2api", "old-binary-v0.2.29")
			ufs.setFile("/etc/sub2api/config.yaml", "mode: old\n")

			cmd := newFakeCmdExec(ufs)
			tarBytes, tarSHA := makeTestTarGz(t, []byte("broken-binary-v0.2.30"))
			dlSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(tarBytes)
			}))
			defer dlSrv.Close()

			var curVer atomic.Value
			curVer.Store("0.2.29")
			var healthy atomic.Bool
			healthy.Store(false)
			var startCount atomic.Int32
			offSrv := newOfficialVersionServer(t, &curVer, &healthy)
			defer offSrv.Close()

			nowMu := sync.Mutex{}
			curTime := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
			runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
				DataDir:             "/var/lib/gate",
				OfficialURL:         offSrv.URL,
				OfficialDatabaseURL: "postgres://sub2api:secret@127.0.0.1:5432/sub2api?sslmode=disable",
				OfficialHTTPClient:  offSrv.Client(),
				PublicHTTPClient:    dlSrv.Client(),
				UpgradeFS:           ufs,
				Cmd: &versionSwitchCmd{fakeCmdExec: cmd, onStart: func() {
					n := startCount.Add(1)
					if n == 1 {
						// Simulate migration change during the failed upgrade start.
						cmd.mu.Lock()
						cmd.migrationID = tc.postMigration
						cmd.mu.Unlock()
					} else {
						// Service returns healthy once rollback restores previous version.
						healthy.Store(true)
					}
					nowMu.Lock()
					curTime = curTime.Add(5 * time.Second)
					nowMu.Unlock()
				}},
				HealthPollInterval: 5 * time.Millisecond,
				Now: func() time.Time {
					nowMu.Lock()
					defer nowMu.Unlock()
					curTime = curTime.Add(500 * time.Millisecond)
					return curTime
				},
			})

			execFn := newSiteUpgradeExecutor(SiteExecutorDeps{UpgradeRunner: runner, DeployFS: ufs})
			payload, _ := json.Marshal(SiteUpgradePayload{
				PlanID:                  "upg_rb",
				Version:                 "0.2.30",
				AssetSHA256:             tarSHA,
				URLs:                    []string{dlSrv.URL + "/sub2api_0.2.30_linux_amd64.tar.gz"},
				HealthTimeoutSec:        1,
				MaxDBRollbackTimeoutSec: 3600,
			})
			raw, err := execFn(context.Background(), fleetproto.CommandEnvelope{Payload: payload})
			var ce *fleetproto.CommandError
			if !errors.As(err, &ce) || ce.Code != errCodeUpgradeHealthTimeout {
				t.Fatalf("expected %s, got %v", errCodeUpgradeHealthTimeout, err)
			}
			var rawMap map[string]any
			if err := json.Unmarshal(raw, &rawMap); err != nil {
				t.Fatal(err)
			}
			if _, ok := rawMap["db_restored"]; !ok {
				t.Fatalf("db_restored must always be present in JSON (even when false): %s", string(raw))
			}
			var res SiteUpgradeResult
			_ = json.Unmarshal(raw, &res)
			if !res.RolledBack || res.DBRestored != tc.wantDBRestored || res.DBRestoreReason != tc.wantReason {
				t.Fatalf("unexpected rollback result: %+v", res)
			}
			if gotBin, _ := ufs.getFile("/opt/sub2api/sub2api"); gotBin != "old-binary-v0.2.29" {
				t.Fatalf("expected binary restored, got %q", gotBin)
			}
			if got := cmd.hasCall("pg_restore --clean --if-exists --single-transaction --no-owner --no-acl --exit-on-error -d sub2api"); got != tc.wantRestore {
				t.Fatalf("pg_restore called=%v, want=%v (calls=%v)", got, tc.wantRestore, cmd.calls)
			}
			if got := cmd.hasCall("pg_restore -L "); got != tc.wantRestore {
				t.Fatalf("pg_restore -L (acl) called=%v, want=%v (calls=%v)", got, tc.wantRestore, cmd.calls)
			}
			gotSteps := make([]string, 0, len(res.Steps))
			for _, s := range res.Steps {
				gotSteps = append(gotSteps, s.Step)
			}
			if strings.Join(gotSteps, "->") != strings.Join(tc.wantSteps, "->") {
				t.Fatalf("unexpected step order:\n got: %v\nwant: %v", gotSteps, tc.wantSteps)
			}
			manifestBytes, err := ufs.ReadFile(filepath.Join("/var/lib/gate/upgrade-backups", res.BackupRef, backupManifestFile))
			if err != nil {
				t.Fatalf("read manifest: %v", err)
			}
			var m backupManifest
			if err := json.Unmarshal(manifestBytes, &m); err != nil {
				t.Fatal(err)
			}
			if m.DBBackupFile != "db.dump" || m.DBBackupFormat != "custom" || m.DBBackupSizeBytes <= 0 {
				t.Fatalf("unexpected manifest db metadata: %+v", m)
			}
		})
	}
}

func TestHostUpgradeRunnerComposeSuccessAndRollback(t *testing.T) {
	origCompose := "services:\n  postgres:\n    image: postgres:18-alpine\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.29}\n"

	// 1. Success path
	ufs := newMemUpgradeFS()
	ufs.setFile("/opt/sub2api/compose.yaml", origCompose)
	ufs.setFile("/opt/sub2api/.runtime/config.yaml", "server:\n  port: 8080\n")
	cmd := newFakeCmdExec(ufs)
	tarBytes, tarSHA := makeTestTarGz(t, []byte("unused-for-compose"))
	dlSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarBytes)
	}))
	defer dlSrv.Close()

	var curVer atomic.Value
	curVer.Store("0.2.29")
	var healthy atomic.Bool
	healthy.Store(true)
	offSrv := newOfficialVersionServer(t, &curVer, &healthy)
	defer offSrv.Close()

	runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:            "/var/lib/gate",
		OfficialURL:        offSrv.URL,
		OfficialHTTPClient: offSrv.Client(),
		PublicHTTPClient:   dlSrv.Client(),
		UpgradeFS:          ufs,
		Cmd:                &composeSwitchCmd{fakeCmdExec: cmd, onUp: func() { curVer.Store("0.2.30") }},
		HealthPollInterval: 5 * time.Millisecond,
	})
	execFn := newSiteUpgradeExecutor(SiteExecutorDeps{UpgradeRunner: runner, DeployFS: ufs})
	payload, _ := json.Marshal(SiteUpgradePayload{
		PlanID:                  "upg_cmp_ok",
		Version:                 "0.2.30",
		AssetSHA256:             tarSHA,
		URLs:                    []string{dlSrv.URL + "/sub2api_0.2.30_linux_amd64.tar.gz"},
		HealthTimeoutSec:        2,
		MaxDBRollbackTimeoutSec: 3600,
	})
	raw, err := execFn(context.Background(), fleetproto.CommandEnvelope{Payload: payload})
	if err != nil {
		t.Fatalf("compose upgrade failed: %v (%s)", err, string(raw))
	}
	var res SiteUpgradeResult
	_ = json.Unmarshal(raw, &res)
	if res.DeployMode != DeployModeDockerCompose || !res.Health.Healthy || res.Health.Version != "0.2.30" {
		t.Fatalf("unexpected compose result: %+v", res)
	}
	gotCompose, _ := ufs.getFile("/opt/sub2api/compose.yaml")
	if !strings.Contains(gotCompose, "${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}") {
		t.Fatalf("compose image tag not updated cleanly: %s", gotCompose)
	}
	if !cmd.hasCall("docker pull ghcr.io/wei-shaw/sub2api:0.2.30") || !cmd.hasCall("docker compose -f "+filepath.FromSlash("/opt/sub2api/compose.yaml")+" up -d") {
		t.Fatalf("missing expected docker commands: %v", cmd.calls)
	}

	// 2. Rollback on health timeout
	healthy.Store(false)
	ufs.setFile("/opt/sub2api/compose.yaml", origCompose)
	rawRB, errRB := execFn(context.Background(), fleetproto.CommandEnvelope{Payload: payload})
	var ce *fleetproto.CommandError
	if !errors.As(errRB, &ce) || ce.Code != errCodeUpgradeHealthTimeout {
		t.Fatalf("expected health timeout code, got %v", errRB)
	}
	var rbRes SiteUpgradeResult
	_ = json.Unmarshal(rawRB, &rbRes)
	if !rbRes.RolledBack {
		t.Fatalf("expected compose rollback=true, got %+v", rbRes)
	}
	restoredCompose, _ := ufs.getFile("/opt/sub2api/compose.yaml")
	if restoredCompose != origCompose {
		t.Fatalf("expected original compose restored:\ngot:  %q\nwant: %q", restoredCompose, origCompose)
	}
}

type composeSwitchCmd struct {
	*fakeCmdExec
	onUp func()
}

func (c *composeSwitchCmd) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, []byte, error) {
	out, errOut, err := c.fakeCmdExec.Run(ctx, env, name, args...)
	if err == nil && name == "docker" && len(args) >= 4 && args[0] == "compose" && args[3] == "up" && c.onUp != nil {
		c.onUp()
	}
	return out, errOut, err
}

func TestHostUpgradeRunnerRejectsChecksumAndVersion(t *testing.T) {
	for _, mode := range []string{DeployModeSystemd, DeployModeDockerCompose} {
		t.Run(mode, func(t *testing.T) {
			ufs := newMemUpgradeFS()
			if mode == DeployModeSystemd {
				ufs.setFile("/etc/systemd/system/sub2api.service", "[Service]\nWorkingDirectory=/opt/sub2api\nExecStart=/opt/sub2api/sub2api\n")
				ufs.setFile("/opt/sub2api/sub2api", "orig")
			} else {
				ufs.setFile("/opt/sub2api/compose.yaml", "services:\n  sub2api:\n    image: ghcr.io/wei-shaw/sub2api:0.2.29\n")
			}
			cmd := newFakeCmdExec(ufs)
			tarBytes, _ := makeTestTarGz(t, []byte("payload"))
			dlSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(tarBytes)
			}))
			defer dlSrv.Close()

			runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
				DataDir:          "/var/lib/gate",
				OfficialURL:      "http://127.0.0.1:18080",
				PublicHTTPClient: dlSrv.Client(),
				UpgradeFS:        ufs,
				Cmd:              cmd,
			})
			execFn := newSiteUpgradeExecutor(SiteExecutorDeps{UpgradeRunner: runner, DeployFS: ufs})

			// Unsupported version
			badVerPayload, _ := json.Marshal(SiteUpgradePayload{
				PlanID:                  "p1",
				Version:                 "0.2.21",
				AssetSHA256:             strings.Repeat("a", 64),
				URLs:                    []string{dlSrv.URL + "/a.tar.gz"},
				MaxDBRollbackTimeoutSec: 3600,
			})
			_, err := execFn(context.Background(), fleetproto.CommandEnvelope{Payload: badVerPayload})
			var ce *fleetproto.CommandError
			if !errors.As(err, &ce) || ce.Code != errCodeUpgradeUnsupportedVersion {
				t.Fatalf("expected %s, got %v", errCodeUpgradeUnsupportedVersion, err)
			}

			// Checksum mismatch
			badSHAPayload, _ := json.Marshal(SiteUpgradePayload{
				PlanID:                  "p2",
				Version:                 "0.2.30",
				AssetSHA256:             strings.Repeat("f", 64),
				URLs:                    []string{dlSrv.URL + "/a.tar.gz"},
				MaxDBRollbackTimeoutSec: 3600,
			})
			_, err = execFn(context.Background(), fleetproto.CommandEnvelope{Payload: badSHAPayload})
			if !errors.As(err, &ce) || ce.Code != errCodeUpgradeInvalidChecksum {
				t.Fatalf("expected %s, got %v", errCodeUpgradeInvalidChecksum, err)
			}
			if cmd.hasCall("systemctl stop") || cmd.hasCall("docker pull") {
				t.Fatalf("must not apply upgrade after checksum mismatch: %v", cmd.calls)
			}
		})
	}
}

func TestRewriteComposeImageTagVariants(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		svc  string
	}{
		{
			name: "ghcr_plain",
			in:   "services:\n  sub2api:\n    image: ghcr.io/wei-shaw/sub2api:0.2.29\n",
			want: "services:\n  sub2api:\n    image: ghcr.io/wei-shaw/sub2api:0.2.30\n",
			svc:  "sub2api",
		},
		{
			name: "dockerhub_quoted",
			in:   "services:\n  app:\n    image: 'weishaw/sub2api:latest' # pinned\n",
			want: "services:\n  app:\n    image: 'weishaw/sub2api:0.2.30' # pinned\n",
			svc:  "app",
		},
		{
			name: "env_default_wrapper",
			in:   "services:\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.29}\r\n",
			want: "services:\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}\r\n",
			svc:  "app",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, svc, _, _, err := rewriteComposeImageTag(tc.in, "0.2.30", "")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want || svc != tc.svc {
				t.Fatalf("got svc=%q body=%q; want svc=%q body=%q", svc, got, tc.svc, tc.want)
			}
		})
	}
	if _, _, _, _, err := rewriteComposeImageTag("services:\n  redis:\n    image: redis:8-alpine\n", "0.2.30", ""); err == nil {
		t.Fatal("expected error when sub2api image missing")
	}
}

func TestProbeUpgradeCapabilitiesAndAttachWiring(t *testing.T) {
	// Missing docker on compose host
	ufs := newMemUpgradeFS()
	ufs.setFile("/opt/sub2api/compose.yaml", "services:\n  sub2api:\n    image: ghcr.io/wei-shaw/sub2api:0.2.30\n")
	cmd := newFakeCmdExec(ufs)
	cmd.lookOK["docker"] = false
	_, reasons := ProbeUpgradeCapabilities(context.Background(), HostUpgradeRunnerOptions{
		DataDir:     "/var/lib/gate",
		OfficialURL: "http://127.0.0.1:8080",
		DeployFS:    ufs,
		UpgradeFS:   ufs,
		Cmd:         cmd,
	})
	if len(reasons) != 1 || reasons[0] != UpgradeReasonDockerUnavailable {
		t.Fatalf("expected docker_unavailable, got %v", reasons)
	}

	// Complete compose setup wired cleanly via AttachLocalServices
	cmd.lookOK["docker"] = true
	agent, paths := newTestAgentForAttach(t, "http://127.0.0.1:18080")
	res := AttachLocalServices(context.Background(), agent, paths, gate.LocalConfig{
		SiteOfficialURL: "http://127.0.0.1:18080",
		AdminKey:        gate.NewSecretString("local-admin-key"),
	}, LocalServiceOptions{
		DeployMode:        "gate",
		DeployFS:          ufs,
		UpgradeFS:         ufs,
		UpgradeCmd:        cmd,
		DisableOpsSampler: true,
	})
	defer res.Cleanup()
	for _, mc := range res.MissingCapabilities {
		if mc == "site.upgrade" || mc == "site.rollback" {
			t.Fatalf("expected upgrade runner attached with no upgrade missing caps, got %v", res.MissingCapabilities)
		}
	}
}

func TestRunStreamToFileOverflowNoDeadlock(t *testing.T) {
	if os.Getenv("PANEL_TEST_STREAM_FLOOD") == "1" {
		chunk := bytes.Repeat([]byte("A"), 32<<10)
		for i := 0; i < 64; i++ {
			if _, err := os.Stdout.Write(chunk); err != nil {
				return
			}
		}
		return
	}
	dst := filepath.Join(t.TempDir(), "overflow.sql")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := (OSCommandExecutor{}).RunStreamToFile(
		ctx,
		[]string{"PANEL_TEST_STREAM_FLOOD=1"},
		dst,
		1024,
		os.Args[0],
		"-test.run=^TestRunStreamToFileOverflowNoDeadlock$",
	)
	if err == nil || !strings.Contains(err.Error(), "exceeds max size") {
		t.Fatalf("expected max size error without deadlock, got: %v", err)
	}
	if _, statErr := os.Stat(dst); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected oversized output file to be removed, statErr=%v", statErr)
	}
}

func TestComposeSkipPullPassesPullNever(t *testing.T) {
	ufs := newMemUpgradeFS()
	origCompose := "services:\n  app:\n    image: ${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}\n"
	composePath := filepath.FromSlash("/opt/sub2api/compose.yaml")
	ufs.setFile(composePath, origCompose)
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
	if err := runner.ApplyUpgrade(context.Background(), deploy, "0.2.30", "local:0.2.30"); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if err := runner.Rollback(context.Background(), deploy, bakRef); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if cmd.hasCall("docker pull ") {
		t.Fatalf("unexpected docker pull when SkipPullForLocalCompose=true: %v", cmd.calls)
	}
	wantUp := "docker compose -f " + composePath + " up -d --pull never"
	count := 0
	for _, c := range cmd.calls {
		if c == wantUp {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected %q for both apply and rollback (got %d): %v", wantUp, count, cmd.calls)
	}
}

func TestHostUpgradeRunnerSystemdACLRestoreFailureAndCleanup(t *testing.T) {
	ufs := newMemUpgradeFS()
	ufs.setFile("/etc/systemd/system/sub2api.service", "[Service]\nWorkingDirectory=/opt/sub2api\nExecStart=/opt/sub2api/sub2api\n")
	ufs.setFile("/opt/sub2api/sub2api", "old-binary-v0.2.29")
	cmd := newFakeCmdExec(ufs)
	var healthy atomic.Bool
	healthy.Store(true)
	var curVer atomic.Value
	curVer.Store("0.2.29")
	offSrv := newOfficialVersionServer(t, &curVer, &healthy)
	defer offSrv.Close()

	runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:             "/var/lib/gate",
		OfficialURL:         offSrv.URL,
		OfficialDatabaseURL: "postgres://sub2api:secret@127.0.0.1:5432/sub2api?sslmode=disable",
		OfficialHTTPClient:  offSrv.Client(),
		UpgradeFS:           ufs,
		Cmd:                 cmd,
		HealthPollInterval:  5 * time.Millisecond,
	})
	deploy := DeploymentInfo{
		Mode:       DeployModeSystemd,
		WorkDir:    "/opt/sub2api",
		UnitPath:   "/etc/systemd/system/sub2api.service",
		BinaryPath: "/opt/sub2api/sub2api",
	}
	bakRef, err := runner.Backup(context.Background(), deploy)
	if err != nil {
		t.Fatalf("backup failed: %v", err)
	}
	cmd.migrationID = "253:253_new.sql"
	cmd.aclApplyErr = errors.New("grant denied")
	outcome, rbErr := runner.RollbackWithOutcome(context.Background(), deploy, bakRef)
	var ce *fleetproto.CommandError
	if !errors.As(rbErr, &ce) || ce.Code != errCodeUpgradeACLRestoreFailed || !strings.Contains(ce.Message, "deploy/official-grants-ro.sql") {
		t.Fatalf("expected acl_restore_failed, got %v", rbErr)
	}
	if !outcome.DBRestored || outcome.DBRestoreReason != errCodeUpgradeACLRestoreFailed || !outcome.Health.Healthy {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	bakDir := filepath.Join("/var/lib/gate/upgrade-backups", bakRef)
	entries, _ := ufs.ReadDir(bakDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".toc-") || strings.HasPrefix(e.Name(), ".acl-") {
			t.Fatalf("temp file %s was not cleaned up from backup dir", e.Name())
		}
	}
}
