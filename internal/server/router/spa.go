package router

import (
	"io/fs"
	"net/http"
	"strings"

	"sub2api-panel/internal/platform"
)

func IsPanelDocumentRoute(p string) bool {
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
			return !strings.Contains(siteID, "/") && isFleetSegmentID(siteID)
		}
		if strings.HasPrefix(trimmed, "supply/accounts/") {
			rest := strings.TrimPrefix(trimmed, "supply/accounts/")
			siteID, accountID, ok := strings.Cut(rest, "/")
			return ok && !strings.Contains(accountID, "/") && isFleetSegmentID(siteID) && isFleetSegmentID(accountID)
		}
		parent, id, ok := strings.Cut(trimmed, "/")
		if parent == "admin" {
			parent, id, ok = strings.Cut(id, "/")
			switch parent {
			case "accounts", "groups", "proxies", "users":
			default:
				return false
			}
		} else if parent == "custom" {
			return ok && platform.CustomSlugPattern.MatchString(id)
		} else {
			return false
		}
		if !ok || len(id) == 0 || len(id) > 16 || id[0] == '0' {
			return false
		}
		for _, digit := range id {
			if digit < '0' || digit > '9' {
				return false
			}
		}
		return true
	}
}

func isFleetSegmentID(raw string) bool {
	if len(raw) == 0 || len(raw) > 128 {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !isAlnum {
				return false
			}
			continue
		}
		if !isAlnum && c != '.' && c != '_' && c != ':' && c != '-' {
			return false
		}
	}
	return true
}

func SPAFileServer(root fs.FS) http.Handler {
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && IsPanelDocumentRoute(r.URL.Path) && r.URL.Path != "/" && r.URL.Path != "/index.html" {
			clone := r.Clone(r.Context())
			clone.URL.Path = "/"
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, clone)
			return
		}
		files.ServeHTTP(w, r)
	})
}
