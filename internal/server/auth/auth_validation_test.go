package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestLoginRejectsInvalidInputs(t *testing.T) {
	h := &handler{s: &core.Server{}}
	cases := []struct {
		name string
		body string
	}{
		{"whitespace email", `{"email":"   ","password":"secret-password"}`},
		{"invalid email", `{"email":"not-an-email","password":"secret-password"}`},
		{"empty password", `{"email":"admin@example.test","password":""}`},
		{"too long password", `{"email":"admin@example.test","password":"` + strings.Repeat("a", 257) + `"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/session/login", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			err := h.login(rec, req)
			assertProblemStatus(t, err, http.StatusBadRequest, "invalid_input")
		})
	}
}

func TestSetupInitRejectsWeakPasswordAndInvalidToken(t *testing.T) {
	s := &core.Server{
		Setup:      true,
		InitTokens: platform.NewInitTokens(nil),
	}
	h := &handler{
		s:            s,
		pendingSetup: make(map[string]pendingBootstrap),
	}

	// Weak password -> 400
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/setup/init", strings.NewReader(`{"init_token":"valid-placeholder-token-1234","email":"owner@example.test","password":"short"}`))
	req.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.setupInit(rec, req), http.StatusBadRequest, "invalid_input")

	// Invalid init token -> 403
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/setup/init", strings.NewReader(`{"init_token":"invalid-token-value-123456","email":"owner@example.test","password":"very-strong-password-123"}`))
	req2.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.setupInit(rec2, req2), http.StatusForbidden, "init_token_invalid")

	// Valid init token succeeds once and consumes token
	rawToken, _, err := s.InitTokens.Issue(req2.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/setup/init", strings.NewReader(`{"init_token":"`+rawToken+`","email":"owner@example.test","password":"very-strong-password-123"}`))
	req3.Header.Set("Content-Type", "application/json")
	if err := h.setupInit(rec3, req3); err != nil {
		t.Fatalf("expected first setupInit to succeed, got %v", err)
	}
	if !strings.Contains(rec3.Body.String(), `"totp_secret"`) || !strings.Contains(rec3.Body.String(), `"otpauth_uri"`) {
		t.Fatalf("expected TOTP enrollment payload, got %s", rec3.Body.String())
	}

	// Reusing init token must fail with 403
	rec4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodPost, "/api/setup/init", strings.NewReader(`{"init_token":"`+rawToken+`","email":"owner@example.test","password":"very-strong-password-123"}`))
	req4.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.setupInit(rec4, req4), http.StatusForbidden, "init_token_invalid")
}

func TestStepUpIsStrictlyFailClosed(t *testing.T) {
	s := &core.Server{}
	req := httptest.NewRequest(http.MethodPost, "/api/sites/1/danger", nil)
	auth := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@example.test",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}
	assertProblemStatus(t, s.RequireOptionalStepUp(req, auth, ""), http.StatusForbidden, "totp_required")
	assertProblemStatus(t, s.RequireOptionalStepUp(req, auth, "123456"), http.StatusForbidden, "totp_required")
	if !s.StepUpEnabled(req.Context(), 1) {
		t.Fatal("expected StepUpEnabled to fail closed (true) when DB is unavailable")
	}
}

func TestAuditEndpointEnforcesRoleAndSiteScope(t *testing.T) {
	sites := map[string]int64{
		"site-alpha": 1,
		"site-beta":  2,
	}
	h := &handler{
		s: &core.Server{},
		resolveSiteID: func(_ context.Context, rawSiteKey string) (int64, error) {
			id, ok := sites[rawSiteKey]
			if !ok {
				return 0, platform.Fail(http.StatusNotFound, "not_found")
			}
			return id, nil
		},
	}

	// Issuer has no audit.read -> exact 403 not_allowed
	issuerAuth := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       10,
			RoleCode: platform.RoleIssuer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: 1}},
		},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/audit", nil)
	assertProblemStatus(t, h.listAuditEvents(rec, req, issuerAuth), http.StatusForbidden, "not_allowed")

	viewerAuth := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       11,
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}

	// Empty or malformed site_key -> exact 400 invalid_input
	for _, rawQuery := range []string{"site_key=", "site_key=bad!key", "site_key=" + strings.Repeat("a", 129)} {
		rBad := httptest.NewRecorder()
		reqBad := httptest.NewRequest(http.MethodGet, "/api/audit?"+rawQuery, nil)
		assertProblemStatus(t, h.listAuditEvents(rBad, reqBad, viewerAuth), http.StatusBadRequest, "invalid_input")
	}

	// Unknown site_key -> exact 404 not_found
	rMissing := httptest.NewRecorder()
	reqMissing := httptest.NewRequest(http.MethodGet, "/api/audit?site_key=site-missing", nil)
	assertProblemStatus(t, h.listAuditEvents(rMissing, reqMissing, viewerAuth), http.StatusNotFound, "not_found")

	// Viewer granted site-alpha requesting site-beta -> exact 403 not_allowed
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/audit?site_key=site-beta", nil)
	assertProblemStatus(t, h.listAuditEvents(rec2, req2, viewerAuth), http.StatusForbidden, "not_allowed")

	// Viewer granted site-alpha requesting site-alpha -> 200 OK with empty items (no DB wired)
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/api/audit?site_key=site-alpha", nil)
	if err := h.listAuditEvents(rec3, req3, viewerAuth); err != nil {
		t.Fatalf("expected authorized site_key=site-alpha to succeed, got %v", err)
	}
	if strings.Contains(rec3.Body.String(), `"site_id"`) {
		t.Fatalf("audit response must not expose site_id: %s", rec3.Body.String())
	}
}

func TestCanEquivalenceWithWriteAccessCheck(t *testing.T) {
	ops := []platform.OperatorPrincipal{
		{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive},
		{ID: 2, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive, Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}}},
		{ID: 3, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive, Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}}},
		{ID: 4, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive, Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: 2}}},
	}
	for _, op := range ops {
		for _, action := range platform.AllActions {
			for _, siteID := range []int64{0, 1, 2} {
				allowed := platform.Can(op, action, siteID)
				err := platform.CheckAccess(op, action, siteID)
				if allowed && err != nil {
					t.Errorf("op=%d/%s action=%s site=%d: Can=true but CheckAccess returned %v", op.ID, op.RoleCode, action, siteID, err)
				}
				if !allowed {
					assertProblemStatus(t, err, http.StatusForbidden, "not_allowed")
				}
			}
		}
	}
}

func TestPublicConfigCenterReturnsExactFieldsWithoutOTP(t *testing.T) {
	cases := []struct {
		name     string
		accounts []core.DevLoginAccount
		wantLen  int
	}{
		{name: "production without dev accounts", accounts: nil, wantLen: 0},
		{
			name: "preview with dev accounts",
			accounts: []core.DevLoginAccount{
				{Label: "站长", Email: "admin@example.test", Password: "fixture-password"},
			},
			wantLen: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &handler{s: &core.Server{DataDir: t.TempDir(), DevAccounts: tc.accounts}}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
			if err := h.publicConfig(rec, req); err != nil {
				t.Fatalf("publicConfig failed: %v", err)
			}
			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode config json: %v", err)
			}
			wantKeys := []string{"mode", "site_name", "setup_required", "platforms"}
			if tc.wantLen > 0 {
				wantKeys = append(wantKeys, "dev_accounts")
			}
			if len(payload) != len(wantKeys) {
				t.Fatalf("expected exactly %d keys in /api/config response, got %d: %v", len(wantKeys), len(payload), payload)
			}
			for _, key := range wantKeys {
				if _, ok := payload[key]; !ok {
					t.Fatalf("missing required key %q in /api/config response", key)
				}
			}
			if payload["mode"] != "center" {
				t.Fatalf("expected mode=center, got %v", payload["mode"])
			}
			if tc.wantLen == 0 {
				if _, exists := payload["dev_accounts"]; exists {
					t.Fatalf("expected dev_accounts key to be omitted when empty, got %v", payload["dev_accounts"])
				}
				return
			}
			rawAccounts, ok := payload["dev_accounts"].([]any)
			if !ok {
				t.Fatalf("expected dev_accounts array, got %T", payload["dev_accounts"])
			}
			if len(rawAccounts) != tc.wantLen {
				t.Fatalf("expected %d dev_accounts, got %d", tc.wantLen, len(rawAccounts))
			}
			for _, item := range rawAccounts {
				acc, ok := item.(map[string]any)
				if !ok {
					t.Fatalf("unexpected dev account type %T", item)
				}
				if _, hasOTP := acc["otp"]; hasOTP {
					t.Fatalf("dev_accounts must not expose otp field: %v", acc)
				}
				if _, hasSecret := acc["totp_secret"]; hasSecret {
					t.Fatalf("dev_accounts must not expose totp_secret field: %v", acc)
				}
			}
		})
	}
}

func assertProblemStatus(t *testing.T, err error, status int, code string) {
	t.Helper()
	var prob *platform.Problem
	if err == nil || !errors.As(err, &prob) || prob.Status != status || prob.Code != code {
		t.Fatalf("expected %d %s, got %v", status, code, err)
	}
}
