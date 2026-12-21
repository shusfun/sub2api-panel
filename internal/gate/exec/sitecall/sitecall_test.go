package sitecall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func newTestClient(t *testing.T, serverURL, adminKey string, reg *Registry) (*Client, *bytes.Buffer) {
	t.Helper()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c, err := NewClient(Config{
		BaseURL:     serverURL,
		AdminAPIKey: adminKey,
		Registry:    reg,
		Logger:      logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, &logBuf
}

func TestUnknownEndpointAndArbitraryPathRejected(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	}))
	defer srv.Close()

	client, _ := newTestClient(t, srv.URL, "secret-key", DefaultRegistry())

	// Unregistered endpoint ID.
	_, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"unknown.list"}`))
	var se *Error
	if !errors.As(err, &se) || se.Code != ErrCodeUnknownEndpoint {
		t.Fatalf("expected %s, got %v", ErrCodeUnknownEndpoint, err)
	}

	// Arbitrary "path" field must be rejected by strict decoding.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"settings.get","path":"/api/v1/admin/users"}`))
	if !errors.As(err, &se) || se.Code != ErrCodeInvalidParams {
		t.Fatalf("expected %s for arbitrary path field, got %v", ErrCodeInvalidParams, err)
	}

	// Path-like endpoint_id must be rejected.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"/api/v1/admin/settings"}`))
	if !errors.As(err, &se) || se.Code != ErrCodeInvalidParams {
		t.Fatalf("expected %s for path-like endpoint_id, got %v", ErrCodeInvalidParams, err)
	}

	// Kind mismatch: calling query endpoint as site.mutate.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{"endpoint_id":"settings.get"}`))
	if !errors.As(err, &se) || se.Code != ErrCodeKindMismatch {
		t.Fatalf("expected %s for kind mismatch, got %v", ErrCodeKindMismatch, err)
	}

	if hits != 0 {
		t.Fatalf("expected zero upstream calls, got %d", hits)
	}
}

func TestPathParamInjectionRejected(t *testing.T) {
	reg := NewRegistry()
	reg.MustRegister(Endpoint{
		ID:           "users.detail",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	reg.MustRegister(Endpoint{
		ID:           "templates.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/templates/:name",
		PathParams:   map[string]ParamRule{"name": ParamSlug},
	})

	var mu sync.Mutex
	var lastPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastPath = r.URL.Path
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"data":{"ok":true}}`))
	}))
	defer srv.Close()

	client, _ := newTestClient(t, srv.URL, "secret-key", reg)

	// Valid numeric ID succeeds.
	if _, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"users.detail","path_params":{"id":"42"}}`)); err != nil {
		t.Fatalf("expected valid numeric id allowed: %v", err)
	}
	if lastPath != "/api/v1/admin/users/42" {
		t.Fatalf("unexpected rendered path: %q", lastPath)
	}

	// Injection attempts MUST fail closed.
	badIDs := []string{
		"",
		"../settings",
		"1/../2",
		"%2e%2e",
		"42%2fadmin",
		"42/extra",
		`42\extra`,
		"42 1",
		" 42",
		"42\n",
		"42?x=1",
		"42#frag",
		"abc",
		"-1",
	}
	for _, id := range badIDs {
		raw, _ := json.Marshal(fleetproto.SiteCallParams{
			EndpointID: "users.detail",
			PathParams: map[string]string{"id": id},
		})
		_, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, raw)
		var se *Error
		if !errors.As(err, &se) || se.Code != ErrCodeInvalidPathParam {
			t.Errorf("expected %s for id=%q, got %v", ErrCodeInvalidPathParam, id, err)
		}
	}

	// Slug rejects traversal, encoding, and spaces too.
	for _, name := range []string{"../x", "a%20b", "a b", "a/b", "-bad"} {
		raw, _ := json.Marshal(fleetproto.SiteCallParams{
			EndpointID: "templates.get",
			PathParams: map[string]string{"name": name},
		})
		_, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, raw)
		var se *Error
		if !errors.As(err, &se) || se.Code != ErrCodeInvalidPathParam {
			t.Errorf("expected %s for slug=%q, got %v", ErrCodeInvalidPathParam, name, err)
		}
	}

	// Undeclared extra path parameter rejected.
	_, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"users.detail","path_params":{"id":"42","extra":"1"}}`))
	var se *Error
	if !errors.As(err, &se) || se.Code != ErrCodeInvalidPathParam {
		t.Fatalf("expected %s for extra path_param, got %v", ErrCodeInvalidPathParam, err)
	}
}

func TestQueryAndBodyAllowlistFiltering(t *testing.T) {
	reg := NewRegistry()
	reg.MustRegister(Endpoint{
		ID:           "redeem.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/redeem-codes",
		AllowedQuery: []string{"page", "page_size"},
	})
	reg.MustRegister(Endpoint{
		ID:           "redeem.create",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/redeem-codes",
		AllowedBody:  []string{"count", "value"},
	})

	var gotQuery string
	var gotBody map[string]any
	var gotAPIKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.Header.Get("x-api-key")
		gotQuery = r.URL.RawQuery
		if r.Body != nil && r.Method == http.MethodPost {
			gotBody = nil
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"data":{"ok":true}}`))
	}))
	defer srv.Close()

	client, _ := newTestClient(t, srv.URL, "local-admin-secret", reg)

	// Query allowlist drops "evil" and "token".
	_, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{
		"endpoint_id": "redeem.list",
		"query": {"page": "2", "page_size": "50", "evil": "drop", "token": "drop"}
	}`))
	if err != nil {
		t.Fatalf("redeem.list failed: %v", err)
	}
	if gotQuery != "page=2&page_size=50" {
		t.Fatalf("unexpected filtered query: %q", gotQuery)
	}
	if gotAPIKey != "local-admin-secret" {
		t.Fatalf("expected x-api-key header sent on admin endpoint")
	}

	// Body on site.query must be rejected.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{
		"endpoint_id": "redeem.list",
		"body": {"a": 1}
	}`))
	var se *Error
	if !errors.As(err, &se) || se.Code != ErrCodeInvalidBody {
		t.Fatalf("expected %s for body on site.query, got %v", ErrCodeInvalidBody, err)
	}

	// Body allowlist drops "role" and "admin_key".
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{
		"endpoint_id": "redeem.create",
		"body": {"count": 5, "value": 10, "role": "superadmin", "admin_key": "injected"}
	}`))
	if err != nil {
		t.Fatalf("redeem.create failed: %v", err)
	}
	if len(gotBody) != 2 || gotBody["count"] != float64(5) || gotBody["value"] != float64(10) {
		t.Fatalf("unexpected filtered body: %+v", gotBody)
	}
	if _, leaked := gotBody["role"]; leaked {
		t.Fatal("disallowed body field 'role' leaked to upstream")
	}
}

func TestResponseSizeLimitAndErrorMapping(t *testing.T) {
	reg := NewRegistry()
	reg.MustRegister(Endpoint{
		ID:               "small.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/small",
		MaxResponseBytes: 32,
	})
	reg.MustRegister(Endpoint{
		ID:           "err.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/err",
	})
	reg.MustRegister(Endpoint{
		ID:           "health.check",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/health",
		NoAuth:       true,
	})

	statusToReturn := http.StatusOK
	bodyToReturn := `{"code":0,"data":{"pad":"` + strings.Repeat("x", 64) + `"}}`
	var healthAPIKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			healthAPIKey = r.Header.Get("x-api-key")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		w.WriteHeader(statusToReturn)
		_, _ = w.Write([]byte(bodyToReturn))
	}))
	defer srv.Close()

	client, logBuf := newTestClient(t, srv.URL, "secret-key", reg)

	// Oversized response fails with controlled error code (no truncated payload returned).
	res, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"small.get"}`))
	var se *Error
	if res != nil || !errors.As(err, &se) || se.Code != ErrCodeResponseTooLarge {
		t.Fatalf("expected %s, got res=%s err=%v", ErrCodeResponseTooLarge, string(res), err)
	}

	// Official HTTP errors map to controlled codes and NEVER expose raw body in returned error.
	cases := []struct {
		status int
		want   string
	}{
		{http.StatusBadRequest, ErrCodeBadRequest},
		{http.StatusUnauthorized, ErrCodeUnauthorized},
		{http.StatusForbidden, ErrCodeForbidden},
		{http.StatusNotFound, ErrCodeNotFound},
		{http.StatusConflict, ErrCodeConflict},
		{http.StatusTooManyRequests, ErrCodeRateLimited},
		{http.StatusBadGateway, ErrCodeUnavailable},
		{http.StatusGatewayTimeout, ErrCodeTimeout},
		{http.StatusInternalServerError, ErrCodeUpstreamErr},
	}
	for _, tc := range cases {
		statusToReturn = tc.status
		bodyToReturn = `{"message":"INTERNAL_RAW_SECRET_TRACE_XYZ"}`
		_, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"err.get"}`))
		if !errors.As(err, &se) || se.Code != tc.want {
			t.Errorf("status %d: expected %s, got %v", tc.status, tc.want, err)
		}
		if strings.Contains(err.Error(), "INTERNAL_RAW_SECRET_TRACE_XYZ") {
			t.Errorf("status %d: raw upstream error leaked into returned error", tc.status)
		}
	}
	// Raw error snippet IS recorded in local Gate logs.
	if !strings.Contains(logBuf.String(), "INTERNAL_RAW_SECRET_TRACE_XYZ") {
		t.Fatal("expected raw upstream error logged locally")
	}

	// HTTP 200 with non-zero envelope code and null data is mapped to upstream_error.
	statusToReturn = http.StatusOK
	bodyToReturn = `{"code":5001,"message":"RAW_ENVELOPE_ERR","data":null}`
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"err.get"}`))
	if !errors.As(err, &se) || se.Code != ErrCodeUpstreamErr {
		t.Fatalf("expected %s for envelope error, got %v", ErrCodeUpstreamErr, err)
	}
	if strings.Contains(err.Error(), "RAW_ENVELOPE_ERR") {
		t.Fatal("raw envelope error leaked")
	}

	// NoAuth endpoint does not transmit x-api-key.
	rawHealth, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"health.check"}`))
	if err != nil || string(rawHealth) != `{"status":"ok"}` {
		t.Fatalf("unexpected health response: raw=%s err=%v", string(rawHealth), err)
	}
	if healthAPIKey != "" {
		t.Fatal("NoAuth endpoint must not send x-api-key header")
	}

	// Missing admin key fails closed on authenticated endpoints.
	noKeyClient, _ := newTestClient(t, srv.URL, "", reg)
	_, err = noKeyClient.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"err.get"}`))
	if !errors.As(err, &se) || se.Code != ErrCodeAdminKeyMissing {
		t.Fatalf("expected %s, got %v", ErrCodeAdminKeyMissing, err)
	}

	// Timeout maps to upstream_timeout.
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()
	slowClient, _ := NewClient(Config{
		BaseURL:     slowSrv.URL,
		AdminAPIKey: "k",
		HTTPClient:  &http.Client{Timeout: 30 * time.Millisecond},
		Registry:    reg,
	})
	_, err = slowClient.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"err.get"}`))
	if !errors.As(err, &se) || se.Code != ErrCodeTimeout {
		t.Fatalf("expected %s for timeout, got %v", ErrCodeTimeout, err)
	}
}

func TestCoreEndpointsRegistered(t *testing.T) {
	ep, ok := DefaultRegistry().Lookup("settings.get")
	if !ok || ep.Kind != fleetproto.CommandSiteQuery || ep.Method != http.MethodGet || ep.PathTemplate != "/api/v1/admin/settings" || ep.NoAuth {
		t.Fatalf("unexpected settings.get registration: ok=%v ep=%+v", ok, ep)
	}
	hp, ok := DefaultRegistry().Lookup("health.get")
	if !ok || hp.Kind != fleetproto.CommandSiteQuery || hp.Method != http.MethodGet || hp.PathTemplate != "/health" || !hp.NoAuth {
		t.Fatalf("unexpected health.get registration: ok=%v ep=%+v", ok, hp)
	}
}

func TestStepUpMachineForbiddenMappedToSiteStepUpRequired(t *testing.T) {
	reg := NewRegistry()
	reg.MustRegister(Endpoint{
		ID:           "dm.create",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/data-management/backups",
	})

	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	client, _ := newTestClient(t, srv.URL, "secret-key", reg)

	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"admin api key forbidden code", 403, `{"code":"STEP_UP_ADMIN_API_KEY_FORBIDDEN","message":"raw secret trace"}`, ErrCodeSiteStepUpRequired},
		{"mcp oauth forbidden code", 403, `{"code":"STEP_UP_MCP_OAUTH_FORBIDDEN","message":"raw"}`, ErrCodeSiteStepUpRequired},
		{"machine credential forbidden code", 403, `{"code":"STEP_UP_MACHINE_CREDENTIAL_FORBIDDEN","message":"raw"}`, ErrCodeSiteStepUpRequired},
		{"reason field fallback", 403, `{"reason":"STEP_UP_ADMIN_API_KEY_FORBIDDEN"}`, ErrCodeSiteStepUpRequired},
		{"numeric code with reason (settings update)", 403, `{"code":403,"message":"raw secret trace","reason":"STEP_UP_ADMIN_API_KEY_FORBIDDEN"}`, ErrCodeSiteStepUpRequired},
		{"totp required stays forbidden", 403, `{"code":"STEP_UP_REQUIRED","message":"totp needed"}`, ErrCodeForbidden},
		{"totp not enabled stays forbidden", 403, `{"code":"STEP_UP_TOTP_NOT_ENABLED","message":"bind totp"}`, ErrCodeForbidden},
		{"generic 403 stays forbidden", 403, `{"code":"FORBIDDEN","message":"denied"}`, ErrCodeForbidden},
		{"non-403 status ignores reason", 400, `{"code":"STEP_UP_ADMIN_API_KEY_FORBIDDEN"}`, ErrCodeBadRequest},
		{"invalid json 403 stays forbidden", 403, `STEP_UP_ADMIN_API_KEY_FORBIDDEN`, ErrCodeForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status = tc.status
			body = tc.body
			_, err := client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{"endpoint_id":"dm.create"}`))
			var se *Error
			if !errors.As(err, &se) || se.Code != tc.want {
				t.Fatalf("expected %s, got %v", tc.want, err)
			}
			if strings.Contains(err.Error(), "raw secret trace") {
				t.Fatalf("raw upstream message leaked: %v", err)
			}
		})
	}
}
