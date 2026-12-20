package system

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gatesitecall "sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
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

func TestSystemAuthAndAuditAppendOnly(t *testing.T) {
	h := &handler{s: &core.Server{Origin: "http://127.0.0.1:28741", DataDir: t.TempDir()}}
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

	t.Run("unauthorized site_id returns 403", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/settings/site?site_id=2", nil)
		assertHTTPProblem(t, h.adminSettingSection(rec, req, viewerSite1), http.StatusForbidden, "forbidden")
	})

	t.Run("viewer cannot write settings", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/admin/settings/site?site_id=1", strings.NewReader(`{"values":{"site_name":"X"}}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.updateAdminSettingSection(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
	})

	t.Run("viewer cannot manage builtin plugins", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/plugins", nil)
		assertHTTPProblem(t, h.adminPluginsOverview(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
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
