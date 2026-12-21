package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestCenterAndStandaloneDocumentRoutes(t *testing.T) {
	centerAllowed := []string{
		"/", "/index.html", "/_ui", "/login",
		"/sites", "/sites/site-alpha", "/users", "/supply", "/supply/accounts/site-alpha/10",
		"/jobs", "/upgrade", "/system",
		"/channels/status", "/usage", "/settings",
		"/admin/accounts/12", "/admin/groups/5", "/admin/proxies/3", "/admin/users/7",
		"/custom/status-board",
	}
	for _, p := range centerAllowed {
		if !IsCenterDocumentRoute(p) {
			t.Errorf("expected center route %q to be allowed", p)
		}
	}

	centerRejected := []string{
		"/home", "/register", "/dashboard", "/keys", "/batch-image", "/docs/batch-image",
		"/purchase", "/orders", "/payment/result", "/affiliate", "/model-plaza",
		"/key-usage", "/legal/terms", "/admin/dashboard", "/admin/promo-codes",
		"/admin/prompt-audit", "/admin/channels/pricing", "/admin/affiliates/invites",
		"/admin/orders/dashboard", "/admin/orders/plans",
		"/settings/mcp", "/oauth/mcp/authorize",
		"/api/v1/mcp", "/api/v1/mcp/oauth/register",
		"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/api/v1/mcp",
		"/.well-known/oauth-authorization-server",
	}
	for _, p := range centerRejected {
		if IsCenterDocumentRoute(p) {
			t.Errorf("expected center route %q to be rejected", p)
		}
	}

	standaloneAllowed := []string{
		"/", "/index.html", "/_ui",
		"/setup", "/home", "/login", "/register", "/email-verify",
		"/forgot-password", "/reset-password",
		"/auth/callback", "/auth/oauth/callback", "/auth/linuxdo/callback",
		"/auth/wechat/callback", "/auth/wechat/payment/callback",
		"/auth/dingtalk/callback", "/auth/dingtalk/email-completion", "/auth/oidc/callback",
		"/key-usage", "/legal/terms-v1", "/model-plaza",
		"/dashboard", "/keys", "/batch-image", "/docs/batch-image",
		"/usage", "/redeem", "/affiliate", "/available-channels", "/profile",
		"/subscriptions", "/purchase", "/orders",
		"/payment/qrcode", "/payment/result", "/payment/stripe",
		"/payment/airwallex", "/payment/stripe-popup", "/custom/faq", "/monitor",
		"/settings/mcp", "/oauth/mcp/authorize",
		"/admin", "/admin/dashboard", "/admin/ops", "/admin/audit-logs",
		"/admin/users", "/admin/users/7", "/admin/groups", "/admin/groups/5",
		"/admin/channels", "/admin/channels/pricing", "/admin/channels/monitor",
		"/admin/subscriptions", "/admin/accounts", "/admin/accounts/12",
		"/admin/plugins", "/admin/announcements", "/admin/proxies", "/admin/proxies/3",
		"/admin/redeem", "/admin/promo-codes", "/admin/settings",
		"/admin/risk-control", "/admin/prompt-audit", "/admin/usage",
		"/admin/affiliates", "/admin/affiliates/invites",
		"/admin/affiliates/rebates", "/admin/affiliates/transfers",
		"/admin/orders/dashboard", "/admin/orders", "/admin/orders/plans",
	}
	for _, p := range standaloneAllowed {
		if !IsStandaloneDocumentRoute(p) {
			t.Errorf("expected standalone route %q to be allowed", p)
		}
	}

	standaloneRejected := []string{
		"/sites", "/sites/site-alpha", "/users", "/supply",
		"/supply/accounts", "/supply/accounts/site-alpha/10",
		"/jobs", "/upgrade", "/system", "/channels/status",
		"/admin/backups", "/admin/upstream-rules",
		"/legal/bad/path", "/custom/bad/path", "/admin/accounts/0", "/admin/accounts/abc",
		"/api/config", "/v1/chat/completions", "/unknown",
		"/api/v1/mcp", "/api/v1/mcp/oauth/register", "/api/v1/mcp/oauth/token", "/api/v1/mcp/oauth/revoke",
		"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/api/v1/mcp",
		"/.well-known/oauth-authorization-server",
	}
	for _, p := range standaloneRejected {
		if IsStandaloneDocumentRoute(p) {
			t.Errorf("expected standalone route %q to be rejected", p)
		}
	}
}

func TestSPAFileServerForStandalone(t *testing.T) {
	handler := SPAFileServerForStandalone(fstest.MapFS{
		"index.html": {Data: []byte("<html>standalone</html>")},
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/dashboard", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "<html>standalone</html>" {
		t.Fatalf("expected standalone SPA fallback 200, got code=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected Cache-Control: no-cache, got %q", rec.Header().Get("Cache-Control"))
	}

	recMiss := httptest.NewRecorder()
	reqMiss := httptest.NewRequest(http.MethodGet, "/sites", nil)
	handler.ServeHTTP(recMiss, reqMiss)
	if recMiss.Code != http.StatusNotFound {
		t.Fatalf("expected multi-site path /sites to return 404 in standalone, got %d", recMiss.Code)
	}

	for _, p := range []string{"/settings/mcp", "/oauth/mcp/authorize"} {
		recMCP := httptest.NewRecorder()
		handler.ServeHTTP(recMCP, httptest.NewRequest(http.MethodGet, p, nil))
		if recMCP.Code != http.StatusOK || recMCP.Body.String() != "<html>standalone</html>" {
			t.Fatalf("expected standalone MCP SPA route %s to return 200, got code=%d body=%q", p, recMCP.Code, recMCP.Body.String())
		}
	}

	for _, p := range []string{
		"/api/v1/mcp",
		"/api/v1/mcp/oauth/register",
		"/.well-known/oauth-protected-resource",
		"/.well-known/oauth-protected-resource/api/v1/mcp",
		"/.well-known/oauth-authorization-server",
	} {
		recProto := httptest.NewRecorder()
		handler.ServeHTTP(recProto, httptest.NewRequest(http.MethodGet, p, nil))
		if recProto.Code != http.StatusNotFound {
			t.Fatalf("expected MCP protocol path %s not to be captured by SPA, got %d", p, recProto.Code)
		}
	}
}
