package router

import (
	"io/fs"
	"net/http"
	"strings"

	"sub2api-panel/internal/platform"
)

func isPositiveEntityID(id string) bool {
	if len(id) == 0 || len(id) > 16 || id[0] == '0' {
		return false
	}
	for _, digit := range id {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func isAdminEntityRoute(trimmed string) bool {
	parent, rest, ok := strings.Cut(trimmed, "/")
	if !ok || parent != "admin" {
		return false
	}
	section, id, ok := strings.Cut(rest, "/")
	if !ok {
		return false
	}
	switch section {
	case "accounts", "groups", "proxies", "users":
		return isPositiveEntityID(id)
	default:
		return false
	}
}

func isCustomSlugRoute(trimmed string) bool {
	parent, id, ok := strings.Cut(trimmed, "/")
	return ok && parent == "custom" && platform.CustomSlugPattern.MatchString(id)
}

func isLegalDocRoute(trimmed string) bool {
	parent, id, ok := strings.Cut(trimmed, "/")
	return ok && parent == "legal" && platform.CustomSlugPattern.MatchString(id)
}

// IsCenterDocumentRoute reports whether p is a valid SPA document route for the
// multi-site center console.
func IsCenterDocumentRoute(p string) bool {
	switch p {
	case "/", "/index.html", "/_ui", "/login",
		"/sites", "/users", "/supply", "/supply/accounts", "/jobs", "/upgrade", "/system",
		"/usage", "/settings", "/channels/status", "/admin/ops", "/admin/accounts", "/admin/groups", "/admin/proxies", "/admin/users", "/admin/redeem", "/admin/plugins", "/admin/announcements", "/admin/audit-logs", "/admin/risk-control", "/admin/backups", "/admin/orders",
		"/admin/subscriptions", "/admin/channels", "/admin/upstream-rules", "/admin/affiliates", "/admin/settings":
		return true
	default:
		trimmed := strings.TrimPrefix(p, "/")
		if strings.HasPrefix(trimmed, "sites/") {
			siteID := strings.TrimPrefix(trimmed, "sites/")
			return !strings.Contains(siteID, "/") && platform.IsFleetSegmentID(siteID)
		}
		if strings.HasPrefix(trimmed, "users/") {
			rest := strings.TrimPrefix(trimmed, "users/")
			siteID, userID, ok := strings.Cut(rest, "/")
			return ok && !strings.Contains(userID, "/") && platform.IsFleetSegmentID(siteID) && isPositiveEntityID(userID)
		}
		if strings.HasPrefix(trimmed, "supply/accounts/") {
			rest := strings.TrimPrefix(trimmed, "supply/accounts/")
			siteID, accountID, ok := strings.Cut(rest, "/")
			return ok && !strings.Contains(accountID, "/") && platform.IsFleetSegmentID(siteID) && platform.IsFleetSegmentID(accountID)
		}
		return isAdminEntityRoute(trimmed) || isCustomSlugRoute(trimmed)
	}
}

// IsStandaloneDocumentRoute reports whether p is a valid SPA document route for
// standalone full-takeover mode (matching the official Sub2API frontend paths).
func IsStandaloneDocumentRoute(p string) bool {
	switch p {
	// Dev gallery & index
	case "/index.html", "/_ui":
		return true
	// Public & auth
	case "/setup", "/home", "/login", "/register", "/email-verify",
		"/forgot-password", "/reset-password",
		"/auth/callback", "/auth/oauth/callback", "/auth/linuxdo/callback",
		"/auth/wechat/callback", "/auth/wechat/payment/callback",
		"/auth/dingtalk/callback", "/auth/dingtalk/email-completion",
		"/auth/oidc/callback",
		"/key-usage", "/model-plaza":
		return true
	// End-user
	case "/", "/dashboard", "/keys", "/batch-image", "/docs/batch-image",
		"/usage", "/redeem", "/affiliate", "/available-channels", "/profile",
		"/subscriptions", "/purchase", "/orders",
		"/payment/qrcode", "/payment/result", "/payment/stripe",
		"/payment/airwallex", "/payment/stripe-popup",
		"/monitor", "/settings/mcp", "/oauth/mcp/authorize":
		return true
	// Admin
	case "/admin", "/admin/dashboard", "/admin/ops", "/admin/audit-logs",
		"/admin/users", "/admin/groups",
		"/admin/channels", "/admin/channels/pricing", "/admin/channels/monitor",
		"/admin/subscriptions", "/admin/accounts", "/admin/plugins",
		"/admin/announcements", "/admin/proxies", "/admin/redeem",
		"/admin/promo-codes", "/admin/settings", "/admin/risk-control",
		"/admin/prompt-audit", "/admin/usage",
		"/admin/affiliates", "/admin/affiliates/invites",
		"/admin/affiliates/rebates", "/admin/affiliates/transfers",
		"/admin/orders/dashboard", "/admin/orders", "/admin/orders/plans", "/admin/backups":
		return true
	default:
		trimmed := strings.TrimPrefix(p, "/")
		return isLegalDocRoute(trimmed) || isCustomSlugRoute(trimmed) || isAdminEntityRoute(trimmed)
	}
}

// IsPanelDocumentRoute reports center SPA document routes (default deployment mode).
func IsPanelDocumentRoute(p string) bool {
	return IsCenterDocumentRoute(p)
}

func spaFileServerWithMatcher(root fs.FS, match func(string) bool) http.Handler {
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && match(r.URL.Path) && r.URL.Path != "/" && r.URL.Path != "/index.html" {
			clone := r.Clone(r.Context())
			clone.URL.Path = "/"
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, clone)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// SPAFileServer serves center console SPA document routes.
func SPAFileServer(root fs.FS) http.Handler {
	return spaFileServerWithMatcher(root, IsCenterDocumentRoute)
}

// SPAFileServerForStandalone serves standalone full-takeover SPA document routes.
func SPAFileServerForStandalone(root fs.FS) http.Handler {
	return spaFileServerWithMatcher(root, IsStandaloneDocumentRoute)
}
