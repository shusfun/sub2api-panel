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
}
