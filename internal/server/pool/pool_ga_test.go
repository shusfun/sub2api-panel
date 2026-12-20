package pool

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/ent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func newGATestDB(siteID int64, totpEnabled bool) *ent.Client {
	return ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"sites"`):
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == "site-alpha" {
					return []string{site.FieldID}, [][]any{{siteID}}, nil
				}
				return []string{site.FieldID}, nil, nil
			case strings.Contains(query, `"operators"`):
				return operator.Columns, [][]any{{
					int64(1), "owner@example.com", "Owner", "", "", totpEnabled, int64(0), int64(0),
					`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(1), int64(1), int64(1),
				}}, nil
			case strings.Contains(query, `"operator_site_grants"`):
				return operatorsitegrant.Columns, nil, nil
			default:
				return nil, nil, nil
			}
		},
	}))
}

func viewerAuth() core.SessionAuth {
	return core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       2,
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}
}

func TestGAEndpointsPermissionsAndBadInputs(t *testing.T) {
	h := &handler{s: &core.Server{Database: newGATestDB(1, false)}}
	viewer := viewerAuth()
	owner := ownerAuth()

	// Exact 403 for viewer on every write endpoint.
	writeCases := []struct {
		name string
		path string
		body string
		fn   func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error
	}{
		{"oauthComplete", "/api/admin/accounts/oauth/complete?site_key=site-alpha", `{"platform":"openai","session_id":"s1","state":"st1","code":"c1","name":"n1"}`, h.oauthComplete},
		{"oauthCookieAuth", "/api/admin/accounts/oauth/cookie-auth?site_key=site-alpha", `{"session_key":"sk","name":"n1"}`, h.oauthCookieAuth},
		{"batchCreateAccounts", "/api/admin/accounts/batch?site_key=site-alpha", `{"accounts":[{"name":"a1","platform":"openai","type":"apikey","credentials":{"api_key":"sk-1"}}]}`, h.batchCreateAccounts},
		{"importProxies", "/api/admin/proxies/import?site_key=site-alpha", `{"proxies":[{"name":"p1","protocol":"socks5","host":"1.2.3.4","port":1080}]}`, h.importProxies},
		{"batchCreateProxies", "/api/admin/proxies/batch?site_key=site-alpha", `{"proxies":[{"name":"p1","protocol":"socks5","host":"1.2.3.4","port":1080}]}`, h.batchCreateProxies},
	}
	for _, tc := range writeCases {
		t.Run("403_"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			assertProblemStatus(t, tc.fn(httptest.NewRecorder(), req, viewer), http.StatusForbidden, "not_allowed")
		})
	}

	// Exact 400 for invalid/empty/dirty inputs.
	badCases := []struct {
		name string
		path string
		body string
		fn   func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error
	}{
		{"oauth missing state openai", "/api/admin/accounts/oauth/complete?site_key=site-alpha", `{"platform":"openai","session_id":"s1","code":"c1","name":"n1"}`, h.oauthComplete},
		{"oauth missing name and account_id", "/api/admin/accounts/oauth/complete?site_key=site-alpha", `{"platform":"anthropic","session_id":"s1","code":"c1"}`, h.oauthComplete},
		{"oauth bad gemini oauth_type", "/api/admin/accounts/oauth/complete?site_key=site-alpha", `{"platform":"gemini","session_id":"s1","state":"st","code":"c1","name":"n1","oauth_type":"invalid"}`, h.oauthComplete},
		{"cookie empty session_key", "/api/admin/accounts/oauth/cookie-auth?site_key=site-alpha", `{"session_key":"   ","name":"n1"}`, h.oauthCookieAuth},
		{"cookie bad mode", "/api/admin/accounts/oauth/cookie-auth?site_key=site-alpha", `{"session_key":"sk","mode":"other","name":"n1"}`, h.oauthCookieAuth},
		{"batchCreate empty accounts", "/api/admin/accounts/batch?site_key=site-alpha", `{"accounts":[]}`, h.batchCreateAccounts},
		{"batchCreate missing credentials", "/api/admin/accounts/batch?site_key=site-alpha", `{"accounts":[{"name":"a1","platform":"openai","type":"apikey","credentials":{}}]}`, h.batchCreateAccounts},
		{"importProxies empty", "/api/admin/proxies/import?site_key=site-alpha", `{"proxies":[]}`, h.importProxies},
		{"importProxies bad port", "/api/admin/proxies/import?site_key=site-alpha", `{"proxies":[{"name":"p1","protocol":"http","host":"1.2.3.4","port":0}]}`, h.importProxies},
	}
	for _, tc := range badCases {
		t.Run("400_"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			assertProblemStatus(t, tc.fn(httptest.NewRecorder(), req, owner), http.StatusBadRequest, "invalid_input")
		})
	}

	badExportReq := httptest.NewRequest(http.MethodGet, "/api/admin/proxies/export?site_key=site-alpha&ids=0,abc", nil)
	assertProblemStatus(t, h.exportProxies(httptest.NewRecorder(), badExportReq, owner), http.StatusBadRequest, "invalid_input")

	// Cross-site viewer on exportProxies gets exact 403.
	crossSiteReq := httptest.NewRequest(http.MethodGet, "/api/admin/proxies/export?site_key=site-alpha", nil)
	crossSiteViewer := core.SessionAuth{Operator: platform.OperatorPrincipal{ID: 3, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive, Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 99}}}}
	assertProblemStatus(t, h.exportProxies(httptest.NewRecorder(), crossSiteReq, crossSiteViewer), http.StatusForbidden, "forbidden")
}

func TestGAEndpointsGateOfflineReturns503(t *testing.T) {
	store := newFakeGateStore()
	if err := store.CreateSiteAndDevice(t.Context(), gatehub.SiteRecord{ID: 1, SiteKey: "site-alpha", Name: "A"}, gatehub.DeviceRecord{DeviceID: "d1", SiteKey: "site-alpha", Status: "revoked"}); err != nil {
		t.Fatal(err)
	}
	hub, err := gatehub.NewHub(gatehub.Options{Store: store, DataDir: t.TempDir(), Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	h := &handler{s: &core.Server{GateHub: hub, Database: newGATestDB(1, false)}}
	owner := ownerAuth()

	postCases := []struct {
		name string
		path string
		body string
		fn   func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error
	}{
		{"oauthComplete", "/api/admin/accounts/oauth/complete?site_key=site-alpha", `{"platform":"openai","session_id":"s1","state":"st1","code":"c1","name":"n1"}`, h.oauthComplete},
		{"oauthCookieAuth", "/api/admin/accounts/oauth/cookie-auth?site_key=site-alpha", `{"session_key":"sk","name":"n1"}`, h.oauthCookieAuth},
		{"batchCreateAccounts", "/api/admin/accounts/batch?site_key=site-alpha", `{"accounts":[{"name":"a1","platform":"openai","type":"apikey","credentials":{"api_key":"sk-1"}}]}`, h.batchCreateAccounts},
		{"importProxies", "/api/admin/proxies/import?site_key=site-alpha", `{"proxies":[{"name":"p1","protocol":"socks5","host":"1.2.3.4","port":1080}]}`, h.importProxies},
	}
	for _, tc := range postCases {
		t.Run("503_"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			assertProblemStatus(t, tc.fn(httptest.NewRecorder(), req, owner), http.StatusServiceUnavailable, "gate_offline")
		})
	}
	expReq := httptest.NewRequest(http.MethodGet, "/api/admin/proxies/export?site_key=site-alpha", nil)
	assertProblemStatus(t, h.exportProxies(httptest.NewRecorder(), expReq, owner), http.StatusServiceUnavailable, "gate_offline")
}

func TestGAEndpointsStepUpRequiredWhenEnabled(t *testing.T) {
	h := &handler{s: &core.Server{Database: newGATestDB(1, true)}}
	owner := ownerAuth()
	owner.Operator.TOTPEnabled = true

	cases := []struct {
		name string
		path string
		body string
		fn   func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error
	}{
		{"batchCreateAccounts", "/api/admin/accounts/batch?site_key=site-alpha", `{"accounts":[{"name":"a1","platform":"openai","type":"apikey","credentials":{"api_key":"sk-1"}}]}`, h.batchCreateAccounts},
		{"importProxies", "/api/admin/proxies/import?site_key=site-alpha", `{"proxies":[{"name":"p1","protocol":"socks5","host":"1.2.3.4","port":1080}]}`, h.importProxies},
		{"batchCreateProxies", "/api/admin/proxies/batch?site_key=site-alpha", `{"proxies":[{"name":"p1","protocol":"socks5","host":"1.2.3.4","port":1080}]}`, h.batchCreateProxies},
	}
	for _, tc := range cases {
		t.Run("totp_required_"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			assertProblemStatus(t, tc.fn(httptest.NewRecorder(), req, owner), http.StatusForbidden, "totp_required")
		})
	}
}

func TestGAEndpointsSuccessFlowsViaGate(t *testing.T) {
	hub, siteID, cleanup := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.oauth.complete.openai":
			return json.RawMessage(`{"code":0,"data":{"id":21,"name":"OAI-Loop","platform":"openai","type":"oauth","status":"active","schedulable":true,"credentials":{"access_token":"TOK_DROP"}}}`), nil
		case "pool.oauth.cookie_auth.anthropic_setup":
			return json.RawMessage(`{"code":0,"data":{"id":22,"name":"Claude-Cookie","platform":"anthropic","type":"setup-token","status":"active","schedulable":true,"credentials":{"refresh_token":"RT_DROP"}}}`), nil
		case "pool.account.batch_create":
			return json.RawMessage(`{"code":0,"data":{"success":1,"failed":1,"results":[{"name":"A1","id":31,"success":true},{"name":"A2","success":false,"error":"bad key sk-DROP"}]}}`), nil
		case "pool.proxies.data_import":
			return json.RawMessage(`{"code":0,"data":{"proxy_created":1,"proxy_reused":1,"proxy_failed":0}}`), nil
		case "pool.proxies.data_export":
			return json.RawMessage(`{"code":0,"data":{"exported_at":"2026-12-21T00:00:00Z","proxies":[{"proxy_key":"socks5://u:p@1.2.3.4:1080","name":"SG","protocol":"socks5","host":"1.2.3.4","port":1080,"username":"USER_DROP","password":"PWD_DROP","status":"active"}]}}`), nil
		default:
			return nil, errors.New("sitecall_unknown_endpoint")
		}
	})
	defer cleanup()

	h := &handler{s: &core.Server{GateHub: hub, Database: newGATestDB(siteID, false)}}
	owner := ownerAuth()

	// 1. OAuth complete (create -> 201, zero tokens leaked).
	oReq := httptest.NewRequest(http.MethodPost, "/api/admin/accounts/oauth/complete?site_key=site-alpha", strings.NewReader(`{"platform":"openai","session_id":"s1","state":"st1","code":"c1","name":"OAI-Loop"}`))
	oReq.Header.Set("Content-Type", "application/json")
	oRec := httptest.NewRecorder()
	if err := h.oauthComplete(oRec, oReq, owner); err != nil {
		t.Fatalf("oauthComplete failed: %v", err)
	}
	if oRec.Code != http.StatusCreated || strings.Contains(oRec.Body.String(), "TOK_DROP") {
		t.Fatalf("unexpected oauthComplete resp code=%d body=%s", oRec.Code, oRec.Body.String())
	}

	// 2. Cookie auth (setup-token create -> 201, zero tokens leaked).
	cReq := httptest.NewRequest(http.MethodPost, "/api/admin/accounts/oauth/cookie-auth?site_key=site-alpha", strings.NewReader(`{"session_key":"sk-ant-sid","mode":"setup-token","name":"Claude-Cookie"}`))
	cReq.Header.Set("Content-Type", "application/json")
	cRec := httptest.NewRecorder()
	if err := h.oauthCookieAuth(cRec, cReq, owner); err != nil {
		t.Fatalf("oauthCookieAuth failed: %v", err)
	}
	if cRec.Code != http.StatusCreated || strings.Contains(cRec.Body.String(), "RT_DROP") {
		t.Fatalf("unexpected oauthCookieAuth resp code=%d body=%s", cRec.Code, cRec.Body.String())
	}

	// 3. Batch create accounts (200, redacted error).
	bReq := httptest.NewRequest(http.MethodPost, "/api/admin/accounts/batch?site_key=site-alpha", strings.NewReader(`{"accounts":[{"name":"A1","platform":"openai","type":"apikey","credentials":{"api_key":"sk-1"}},{"name":"A2","platform":"openai","type":"apikey","credentials":{"api_key":"sk-2"}}]}`))
	bReq.Header.Set("Content-Type", "application/json")
	bRec := httptest.NewRecorder()
	if err := h.batchCreateAccounts(bRec, bReq, owner); err != nil {
		t.Fatalf("batchCreateAccounts failed: %v", err)
	}
	if bRec.Code != http.StatusOK || strings.Contains(bRec.Body.String(), "sk-DROP") {
		t.Fatalf("unexpected batchCreateAccounts resp code=%d body=%s", bRec.Code, bRec.Body.String())
	}
	var bGot sitecall.PoolAccountBatchCreateView
	if err := json.Unmarshal(bRec.Body.Bytes(), &bGot); err != nil || bGot.Success != 1 || bGot.Failed != 1 {
		t.Fatalf("unexpected batchCreateAccounts payload: %s err=%v", bRec.Body.String(), err)
	}

	// 4. Import proxies (200, official data import counts).
	iReq := httptest.NewRequest(http.MethodPost, "/api/admin/proxies/import?site_key=site-alpha", strings.NewReader(`{"proxies":[{"name":"SG","protocol":"socks5","host":"1.2.3.4","port":1080}]}`))
	iReq.Header.Set("Content-Type", "application/json")
	iRec := httptest.NewRecorder()
	if err := h.importProxies(iRec, iReq, owner); err != nil {
		t.Fatalf("importProxies failed: %v", err)
	}
	var iGot sitecall.PoolProxyImportView
	if err := json.Unmarshal(iRec.Body.Bytes(), &iGot); err != nil || iGot.Created != 1 || iGot.Reused != 1 {
		t.Fatalf("unexpected importProxies payload: %s err=%v", iRec.Body.String(), err)
	}

	// 5. Export proxies (200, Cache-Control: no-store, no plaintext credentials).
	eReq := httptest.NewRequest(http.MethodGet, "/api/admin/proxies/export?site_key=site-alpha&ids=4,5", nil)
	eRec := httptest.NewRecorder()
	if err := h.exportProxies(eRec, eReq, owner); err != nil {
		t.Fatalf("exportProxies failed: %v", err)
	}
	if eRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", eRec.Header().Get("Cache-Control"))
	}
	for _, secret := range []string{"USER_DROP", "PWD_DROP", "u:p@1.2.3.4"} {
		if strings.Contains(eRec.Body.String(), secret) {
			t.Fatalf("exportProxies leaked %q: %s", secret, eRec.Body.String())
		}
	}
}
