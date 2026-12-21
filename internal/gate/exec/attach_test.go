package exec

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

func collectFleetprotoCommandKinds(t *testing.T) []fleetproto.CommandKind {
	t.Helper()
	dir := filepath.Join("..", "..", "fleetproto")
	fset := token.NewFileSet()
	seen := make(map[fleetproto.CommandKind]struct{})
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			var lastType string
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				curType := lastType
				if vs.Type != nil {
					if ident, ok := vs.Type.(*ast.Ident); ok {
						curType = ident.Name
						lastType = curType
					} else {
						curType = ""
						lastType = ""
					}
				}
				if curType != "CommandKind" {
					continue
				}
				for _, val := range vs.Values {
					lit, ok := val.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						return err
					}
					seen[fleetproto.CommandKind(s)] = struct{}{}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan fleetproto CommandKind constants: %v", err)
	}
	if len(seen) == 0 {
		t.Fatal("AST scan found zero CommandKind constants in internal/fleetproto")
	}
	out := make([]fleetproto.CommandKind, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func newTestAgentForAttach(t *testing.T, officialURL string) (*gate.Agent, gate.Paths) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	paths := gate.DefaultPaths(t.TempDir())
	cfg := gate.Config{
		Center:          "http://127.0.0.1:19999",
		DeviceID:        "gate_attach_01",
		SiteKey:         "site-attach",
		PrivateKey:      base64.StdEncoding.EncodeToString(priv),
		SiteOfficialURL: officialURL,
	}
	if err := gate.SaveConfig(paths.Config, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := gate.LoadConfig(paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := gate.NewCenterClientWithHTTP(loaded, &http.Client{}, &http.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return gate.NewAgentWithClient(paths, loaded, "1.0.0", cc), paths
}

func TestAttachLocalServicesCoversAllCommandKinds(t *testing.T) {
	allKinds := collectFleetprotoCommandKinds(t)
	agent, paths := newTestAgentForAttach(t, "http://127.0.0.1:18080")
	res := AttachLocalServices(context.Background(), agent, paths, gate.LocalConfig{
		SiteOfficialURL: "http://127.0.0.1:18080",
		AdminKey:        gate.NewSecretString("local-admin-key"),
	}, LocalServiceOptions{
		DeployMode:        "gate",
		DisableOpsSampler: true,
	})
	defer res.Cleanup()

	var missing []fleetproto.CommandKind
	for _, kind := range allKinds {
		if _, ok := agent.Registry().Get(kind); !ok {
			missing = append(missing, kind)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("AttachLocalServices missing executors for CommandKind(s): %v (total scanned=%d)", missing, len(allKinds))
	}
}

func TestAttachLocalServicesMissingCapabilitiesAndControlledErrors(t *testing.T) {
	agent, paths := newTestAgentForAttach(t, "")
	res := AttachLocalServices(context.Background(), agent, paths, gate.LocalConfig{}, LocalServiceOptions{
		DeployMode: "gate",
	})
	defer res.Cleanup()

	wantMissing := []string{
		"admin_api_key",
		"gate.uninstall",
		"official_url",
		"patrol.run",
		"site.config_apply",
		"site.config_check",
		"site.rollback",
		"site.upgrade",
		UpgradeReasonDeployUnknown,
		UpgradeReasonOfficialURLMissing,
	}
	sort.Strings(wantMissing)
	if !reflect.DeepEqual(res.MissingCapabilities, wantMissing) {
		t.Fatalf("unexpected missing capabilities:\n got: %v\nwant: %v", res.MissingCapabilities, wantMissing)
	}

	hb := agent.SnapshotFn(context.Background())
	if !reflect.DeepEqual(hb.MissingCapabilities, wantMissing) {
		t.Fatalf("heartbeat missing_capabilities mismatch: got %v want %v", hb.MissingCapabilities, wantMissing)
	}
	hb.Version = "1.0.0"
	hb.Protocol = fleetproto.HeartbeatProtocol
	hb.Full = true
	digest1, err := fleetproto.HeartbeatDigest(hb)
	if err != nil {
		t.Fatal(err)
	}
	hb.Digest = digest1
	if err := fleetproto.ValidateHeartbeat(hb, time.Now().UTC()); err != nil {
		t.Fatalf("heartbeat with missing_capabilities rejected: %v", err)
	}
	// Order-insensitive deterministic digest keeps steady state zero-write.
	reversed := append([]string(nil), hb.MissingCapabilities...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	hb.MissingCapabilities = reversed
	digest2, err := fleetproto.HeartbeatDigest(hb)
	if err != nil {
		t.Fatal(err)
	}
	if digest1 != digest2 {
		t.Fatalf("expected order-independent heartbeat digest, got %s vs %s", digest1, digest2)
	}

	checks := []struct {
		kind    fleetproto.CommandKind
		payload string
	}{
		{fleetproto.CommandUserAction, `{"action":"adjust_balance","user_id":1,"operation":"add","amount_micros":1000000}`},
		{fleetproto.CommandSiteQuery, `{"op":"users.list"}`},
		{fleetproto.CommandSiteMutate, `{"op":"users.update","params":{"id":1}}`},
		{fleetproto.CommandSiteConfigCheck, `{"desired":{}}`},
		{fleetproto.CommandSiteConfigApply, `{"desired":{}}`},
		{fleetproto.CommandSiteUpgrade, `{"plan_id":"p1","version":"0.2.25","asset_sha256":"` + strings.Repeat("a", 64) + `","urls":["https://example.com/a.tar.gz"],"max_db_rollback_timeout_sec":3600}`},
		{fleetproto.CommandSiteRollback, `{"plan_id":"p1","backup_ref":"bak-1","max_db_rollback_timeout_sec":3600}`},
		{fleetproto.CommandPatrolRun, `{}`},
		{fleetproto.CommandUninstall, `{}`},
	}
	for _, tc := range checks {
		fn, ok := agent.Registry().Get(tc.kind)
		if !ok {
			t.Fatalf("executor not registered for %s", tc.kind)
		}
		_, err := fn(context.Background(), fleetproto.CommandEnvelope{
			CommandID: "cmd_cap_01",
			OpID:      "op-cap-" + string(tc.kind),
			Kind:      tc.kind,
			Version:   1,
			Payload:   json.RawMessage(tc.payload),
		})
		var ce *fleetproto.CommandError
		if !errors.As(err, &ce) || ce.Code != errCodeCapabilityUnavailable {
			t.Fatalf("command %s expected capability_unavailable, got %v", tc.kind, err)
		}
	}
}

func TestAttachLocalServicesSelfUpdateValidation(t *testing.T) {
	agent, paths := newTestAgentForAttach(t, "http://127.0.0.1:18080")
	res := AttachLocalServices(context.Background(), agent, paths, gate.LocalConfig{
		SiteOfficialURL: "http://127.0.0.1:18080",
		AdminKey:        gate.NewSecretString("local-admin-key"),
	}, LocalServiceOptions{DisableOpsSampler: true})
	defer res.Cleanup()

	fn, ok := agent.Registry().Get(fleetproto.CommandSelfUpdate)
	if !ok {
		t.Fatal("gate.self_update executor not registered")
	}
	_, err := fn(context.Background(), fleetproto.CommandEnvelope{
		Kind:    fleetproto.CommandSelfUpdate,
		Payload: json.RawMessage(`{"version":"../bad","center_sha256":"` + strings.Repeat("a", 64) + `"}`),
	})
	var ce *fleetproto.CommandError
	if !errors.As(err, &ce) || ce.Code != errCodeInvalidInput {
		t.Fatalf("expected invalid_input for unsafe version, got %v", err)
	}
	_, err = fn(context.Background(), fleetproto.CommandEnvelope{
		Kind:    fleetproto.CommandSelfUpdate,
		Payload: json.RawMessage(`{"version":"1.2.3"}`),
	})
	if !errors.As(err, &ce) || ce.Code != errCodeInvalidInput {
		t.Fatalf("expected invalid_input when digests are missing, got %v", err)
	}
}

func TestAttachLocalServicesUserActionExecutesAndDeduplicates(t *testing.T) {
	var calls atomic.Int32
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/admin/users/997/balance" && r.Method == http.MethodPost {
			if r.Header.Get("X-API-Key") != "adm-local-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":997,"status":"active","balance":12.5}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer officialSrv.Close()

	agent, paths := newTestAgentForAttach(t, officialSrv.URL)
	res := AttachLocalServices(context.Background(), agent, paths, gate.LocalConfig{
		SiteOfficialURL: officialSrv.URL,
		AdminKey:        gate.NewSecretString("adm-local-secret"),
	}, LocalServiceOptions{
		OfficialHTTPClient: officialSrv.Client(),
		DisableOpsSampler:  true,
	})
	defer res.Cleanup()

	raw, err := runCmd(t, agent.Registry(), fleetproto.CommandUserAction, "invite-bonus:site-snapshot:997", map[string]any{
		"action":        "adjust_balance",
		"user_id":       997,
		"operation":     "add",
		"amount_micros": 5_000_000,
		"notes":         "邀请附带余额",
	})
	if err != nil {
		t.Fatalf("user.action failed: %v", err)
	}
	if !strings.Contains(string(raw), `"balance_micros":12500000`) {
		t.Fatalf("unexpected result: %s", string(raw))
	}
	if _, err := runCmd(t, agent.Registry(), fleetproto.CommandUserAction, "invite-bonus:site-snapshot:997", map[string]any{
		"action":        "adjust_balance",
		"user_id":       997,
		"operation":     "add",
		"amount_micros": 5_000_000,
		"notes":         "邀请附带余额",
	}); err != nil {
		t.Fatalf("replay failed: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 official balance call, got %d", calls.Load())
	}
}
