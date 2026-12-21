package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	gatesitecall "sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func assertHTTPProblem(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Problem(%d, %q), got nil", wantStatus, wantCode)
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus {
		t.Fatalf("expected HTTP status %d, got %d (code=%q)", wantStatus, prob.Status, prob.Code)
	}
	if wantCode != "" && prob.Code != wantCode {
		t.Fatalf("expected code %q, got %q", wantCode, prob.Code)
	}
}

type fakeSystemSiteRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeSystemSiteRows) Columns() ([]string, error)            { return r.cols, nil }
func (r *fakeSystemSiteRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeSystemSiteRows) NextResultSet() bool                     { return false }
func (r *fakeSystemSiteRows) Close() error                            { return nil }
func (r *fakeSystemSiteRows) Err() error                              { return nil }
func (r *fakeSystemSiteRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeSystemSiteRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(row[i]); err != nil {
				return err
			}
			continue
		}
		target := reflect.ValueOf(dest[i]).Elem()
		rv := reflect.ValueOf(row[i])
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeSystemSiteDriver struct{ sites map[string]int64 }

func (d *fakeSystemSiteDriver) Close() error                       { return nil }
func (d *fakeSystemSiteDriver) Dialect() string                    { return dialect.Postgres }
func (d *fakeSystemSiteDriver) Tx(context.Context) (dialect.Tx, error) { return nil, errors.New("no tx") }
func (d *fakeSystemSiteDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeSystemSiteDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	var rows [][]any
	if strings.Contains(query, `"sites"`) {
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, exists := d.sites[key]; exists {
					rows = append(rows, []any{id})
				}
			}
		}
	}
	*out = entsql.Rows{ColumnScanner: &fakeSystemSiteRows{cols: []string{site.FieldID}, data: rows}}
	return nil
}

func TestSystemAuthAndAuditAppendOnly(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeSystemSiteDriver{sites: map[string]int64{"site-alpha": 1, "site-beta": 2}}))
	h := &handler{s: &core.Server{Origin: "http://127.0.0.1:28741", DataDir: t.TempDir(), Database: db}}
	viewerSite1 := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       10,
			Email:    "viewer@example.com",
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}
	owner := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@example.com",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}

	t.Run("unauthorized site_key returns 403", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/settings/site?site_key=site-beta", nil)
		assertHTTPProblem(t, h.adminSettingSection(rec, req, viewerSite1), http.StatusForbidden, "forbidden")
	})

	t.Run("legacy site_id returns 400", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/settings/site?site_id=2", nil)
		assertHTTPProblem(t, h.adminSettingSection(rec, req, viewerSite1), http.StatusBadRequest, "invalid_input")
	})

	t.Run("viewer cannot write settings", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/admin/settings/site?site_key=site-alpha", strings.NewReader(`{"values":{"site_name":"X"}}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.updateAdminSettingSection(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
	})

	t.Run("viewer cannot manage builtin modules", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/builtin-modules", nil)
		assertHTTPProblem(t, h.adminPluginsOverview(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
	})

	t.Run("viewer cannot mutate gateway plugins", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/gateway-plugins/1/enable?site_key=site-alpha", strings.NewReader(`{"rollout_percent":50}`))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", "1")
		assertHTTPProblem(t, h.gatewayPluginEnable(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
	})

	t.Run("center denies gateway plugin ui-session", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/gateway-plugins/1/ui-session?site_key=site-alpha", nil)
		req.SetPathValue("id", "1")
		assertHTTPProblem(t, h.gatewayPluginUISession(rec, req, owner), http.StatusForbidden, "not_allowed")
	})

	t.Run("auditLogClear is forbidden because ledger is append-only", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/audit-logs/clear", nil)
		assertHTTPProblem(t, h.auditLogClear(rec, req, owner), http.StatusForbidden, "not_allowed")
	})

	t.Run("owner connectionInfo returns center mode", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/settings-tools/connection", nil)
		if err := h.connectionInfo(rec, req, owner); err != nil {
			t.Fatalf("connectionInfo error: %v", err)
		}
		var out struct {
			Mode   string `json:"mode"`
			Origin string `json:"origin"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Mode != "center" || out.Origin != h.s.Origin {
			t.Fatalf("unexpected connectionInfo: %+v", out)
		}
	})

	t.Run("auditEntryFromView masks IPv4 and IPv6 client IPs", func(t *testing.T) {
		v4 := auditEntryFromView(platform.AuditEventView{ID: 1, CreatedAt: time.Now().UTC().Format(time.RFC3339), IP: "203.0.113.42"})
		if v4.IP != "203.0.113.0/24" {
			t.Fatalf("expected IPv4 masked to /24, got %q", v4.IP)
		}
		v6 := auditEntryFromView(platform.AuditEventView{ID: 2, CreatedAt: time.Now().UTC().Format(time.RFC3339), IP: "2001:db8:abcd:1234::9"})
		if v6.IP != "2001:db8:abcd:1234::/64" {
			t.Fatalf("expected IPv6 masked to /64, got %q", v6.IP)
		}
	})
}

func TestAuditLogHandlersMaskClientIP(t *testing.T) {
	ctx := context.Background()
	scopedURL, _ := pgtest.IsolatedSchema(t, "system_audit_ip")
	db, err := platform.OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	h := &handler{s: &core.Server{Origin: "http://127.0.0.1:28741", DataDir: t.TempDir(), Database: db}}
	owner := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@example.com",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}
	ev, err := db.AuditEvent.Create().
		SetOperatorID(1).
		SetOperatorEmail("owner@example.com").
		SetRoleCode(string(platform.RoleOwner)).
		SetAction("site.update").
		SetSiteID(0).
		SetResult("success").
		SetMethod(http.MethodPut).
		SetPath("/api/admin/settings/site?foo=bar").
		SetRequestID(platform.RandomHex(16)).
		SetIP("198.51.100.77").
		SetStatusCode(http.StatusOK).
		SetCreatedAt(time.Now().Unix()).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	recList := httptest.NewRecorder()
	reqList := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs", nil)
	if err := h.auditLogList(recList, reqList, owner); err != nil {
		t.Fatalf("auditLogList error: %v", err)
	}
	var listOut struct {
		Items []AuditEntry `json:"items"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listOut); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listOut.Items) != 1 || listOut.Items[0].IP != "198.51.100.0/24" {
		t.Fatalf("auditLogList expected masked IPv4 198.51.100.0/24, got %+v", listOut.Items)
	}
	rec := httptest.NewRecorder()
	idStr := strconv.Itoa(ev.ID)
	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs/"+idStr, nil)
	req.SetPathValue("id", idStr)
	if err := h.auditLogDetail(rec, req, owner); err != nil {
		t.Fatalf("auditLogDetail error: %v", err)
	}
	var out AuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if out.IP != "198.51.100.0/24" {
		t.Fatalf("auditLogDetail expected masked IPv4 198.51.100.0/24, got %q", out.IP)
	}
}

func TestSettingCatalogKeysRegisteredInGateAllowlist(t *testing.T) {
	reg := gatesitecall.DefaultRegistry()
	mainEp, ok := reg.Lookup("system.settings.update")
	if !ok {
		t.Fatal("missing system.settings.update in gate allowlist")
	}
	mainWritable := make(map[string]bool, len(mainEp.AllowedBody))
	for _, k := range mainEp.AllowedBody {
		mainWritable[k] = true
	}
	for _, section := range SettingCatalog {
		for _, grp := range section.Groups {
			for _, f := range grp.Fields {
				if f.Fixed || f.Kind == "info" {
					continue
				}
				if f.source == "" {
					if !mainWritable[f.name] {
						t.Errorf("catalog key %q missing from system.settings.update AllowedBody", f.name)
					}
					continue
				}
				epID := "system.settings." + f.source + ".update"
				ep, ok := reg.Lookup(epID)
				if !ok {
					t.Errorf("missing sub-source endpoint %q for %q", epID, f.Key)
					continue
				}
				found := false
				for _, k := range ep.AllowedBody {
					if k == f.name {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("sub-source key %q missing from %q AllowedBody", f.name, epID)
				}
			}
		}
	}
}

func TestTOTPSetupStoreIsolationAndExpiry(t *testing.T) {
	store := newTOTPSetupStore()
	now := time.Now()
	tok, err := store.put(1, "sealed-1", now)
	if err != nil || tok == "" {
		t.Fatalf("put failed: %v", err)
	}
	// Wrong operator cannot claim another operator's setup token.
	if _, ok := store.take(2, tok, now); ok {
		t.Fatal("cross-operator token claim must fail")
	}
	// Valid operator can claim exactly once.
	got, ok := store.take(1, tok, now)
	if !ok || got != "sealed-1" {
		t.Fatalf("expected sealed-1, got %q ok=%v", got, ok)
	}
	if _, ok := store.take(1, tok, now); ok {
		t.Fatal("setup token must be single-use")
	}
	// Expired token is rejected.
	tok2, _ := store.put(1, "sealed-2", now)
	if _, ok := store.take(1, tok2, now.Add(totpSetupTTL+time.Second)); ok {
		t.Fatal("expired setup token must fail")
	}
}
