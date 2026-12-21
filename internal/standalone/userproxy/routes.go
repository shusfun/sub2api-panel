package userproxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	FlagAvailableChannels = "available_channels_enabled"
	FlagModelPlaza        = "model_plaza_enabled"
	FlagMCP               = "mcp_enabled"
	// forbiddenAdminPrefix is used solely to panic if any route entry targets official admin endpoints.
	forbiddenAdminPrefix = "/api/v1/admin"
)

// RouteSpec defines one explicitly allowlisted standalone user proxy route.
// No prefix passthrough is performed; paths outside this table always return 404.
type RouteSpec struct {
	Method         string
	PanelPath      string
	OfficialPath   string
	PathParam      string
	RequireCSRF    bool
	ReqFields      []string
	AllowEmptyBody bool
	QueryFields    []string
	FeatureFlag    string
	Project        func(raw json.RawMessage) (any, error)
}

func isMutating(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// ValidateRoute rejects any invalid or unsafe route table entry by panicking at build time.
func ValidateRoute(spec RouteSpec) {
	if spec.Method == "" || spec.PanelPath == "" || spec.OfficialPath == "" {
		panic(fmt.Sprintf("userproxy: incomplete route spec: %+v", spec))
	}
	if !strings.HasPrefix(spec.PanelPath, "/api/user/") {
		panic(fmt.Sprintf("userproxy: panel path must start with /api/user/: %s", spec.PanelPath))
	}
	if !strings.HasPrefix(spec.OfficialPath, "/api/v1/") {
		panic(fmt.Sprintf("userproxy: official path must start with /api/v1/: %s", spec.OfficialPath))
	}
	lower := strings.ToLower(spec.OfficialPath)
	if strings.HasPrefix(lower, forbiddenAdminPrefix) || strings.Contains(lower, "/admin/") || strings.HasSuffix(lower, "/admin") {
		panic(fmt.Sprintf("userproxy: forbidden official admin path in user proxy table: %s %s -> %s", spec.Method, spec.PanelPath, spec.OfficialPath))
	}
	if strings.Contains(spec.OfficialPath, "..") || strings.Contains(spec.OfficialPath, "//") {
		panic(fmt.Sprintf("userproxy: unsafe official path: %s", spec.OfficialPath))
	}
	if isMutating(spec.Method) && !spec.RequireCSRF {
		panic(fmt.Sprintf("userproxy: mutating route must require CSRF: %s %s", spec.Method, spec.PanelPath))
	}
	if spec.Project == nil {
		panic(fmt.Sprintf("userproxy: route missing response projector: %s %s", spec.Method, spec.PanelPath))
	}
}

// NewRouteTable validates every RouteSpec, rejects duplicates, and returns a defensive copy.
func NewRouteTable(specs []RouteSpec) []RouteSpec {
	seen := make(map[string]bool, len(specs))
	out := make([]RouteSpec, len(specs))
	for i, s := range specs {
		ValidateRoute(s)
		key := s.Method + " " + s.PanelPath
		if seen[key] {
			panic(fmt.Sprintf("userproxy: duplicate route spec: %s", key))
		}
		seen[key] = true
		out[i] = s
	}
	return out
}

// BuildRouteTable returns the validated default standalone user proxy route table.
func BuildRouteTable() []RouteSpec {
	return NewRouteTable(defaultRouteSpecs())
}

func defaultRouteSpecs() []RouteSpec {
	usageFilters := []string{
		"api_key_id",
		"group_id",
		"request_type",
		"stream",
		"native_compaction_v2",
		"billing_type",
		"billing_mode",
		"timezone",
		"start_date",
		"end_date",
		"model",
	}
	usageListQuery := append([]string{"page", "page_size", "limit", "sort_by", "sort_order"}, usageFilters...)
	usageStatsQuery := append(append([]string{}, usageFilters...), "period")
	usageTrendQuery := append(append([]string{}, usageStatsQuery...), "granularity")

	return []RouteSpec{
		// User profile (official PUT /api/v1/user updates username, not display_name).
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/profile",
			OfficialPath: "/api/v1/user/profile",
			Project:      projectProfile,
		},
		{
			Method:       http.MethodPut,
			PanelPath:    "/api/user/profile",
			OfficialPath: "/api/v1/user",
			RequireCSRF:  true,
			ReqFields:    []string{"username", "avatar_url", "balance_notify_enabled", "balance_notify_threshold_micros"},
			Project:      projectProfile,
		},
		{
			Method:       http.MethodPut,
			PanelPath:    "/api/user/profile/password",
			OfficialPath: "/api/v1/user/password",
			RequireCSRF:  true,
			ReqFields:    []string{"old_password", "new_password"},
			Project:      projectMessage,
		},

		// API Keys (plaintext key returned exclusively on POST create).
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/keys",
			OfficialPath: "/api/v1/keys",
			QueryFields:  []string{"page", "page_size", "limit", "sort_by", "sort_order", "search", "status", "group_id"},
			Project:      projectAPIKeyPage,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/keys/{key_id}",
			OfficialPath: "/api/v1/keys/{key_id}",
			PathParam:    "key_id",
			Project:      projectAPIKeyMasked,
		},
		{
			Method:       http.MethodPost,
			PanelPath:    "/api/user/keys",
			OfficialPath: "/api/v1/keys",
			RequireCSRF:  true,
			ReqFields: []string{
				"name",
				"group_id",
				"custom_key",
				"ip_whitelist",
				"ip_blacklist",
				"quota_micros",
				"expires_in_days",
				"rate_limit_5h_micros",
				"rate_limit_1d_micros",
				"rate_limit_7d_micros",
			},
			Project: projectAPIKeyCreated,
		},
		{
			Method:       http.MethodPut,
			PanelPath:    "/api/user/keys/{key_id}",
			OfficialPath: "/api/v1/keys/{key_id}",
			PathParam:    "key_id",
			RequireCSRF:  true,
			ReqFields: []string{
				"name",
				"group_id",
				"status",
				"ip_whitelist",
				"ip_blacklist",
				"quota_micros",
				"expires_at",
				"reset_quota",
				"rate_limit_5h_micros",
				"rate_limit_1d_micros",
				"rate_limit_7d_micros",
				"reset_rate_limit_usage",
			},
			Project: projectAPIKeyMasked,
		},
		{
			Method:         http.MethodDelete,
			PanelPath:      "/api/user/keys/{key_id}",
			OfficialPath:   "/api/v1/keys/{key_id}",
			PathParam:      "key_id",
			RequireCSRF:    true,
			AllowEmptyBody: true,
			Project:        projectMessage,
		},

		// Usage logs, stats, and trend.
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/usage",
			OfficialPath: "/api/v1/usage",
			QueryFields:  usageListQuery,
			Project:      projectUsagePage,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/usage/stats",
			OfficialPath: "/api/v1/usage/stats",
			QueryFields:  usageStatsQuery,
			Project:      projectUsageStats,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/usage/trend",
			OfficialPath: "/api/v1/usage/dashboard/trend",
			QueryFields:  usageTrendQuery,
			Project:      projectUsageTrend,
		},

		// Redeem (codes are always masked in responses).
		{
			Method:       http.MethodPost,
			PanelPath:    "/api/user/redeem",
			OfficialPath: "/api/v1/redeem",
			RequireCSRF:  true,
			ReqFields:    []string{"code"},
			Project:      projectRedeem,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/redeem/history",
			OfficialPath: "/api/v1/redeem/history",
			Project:      projectRedeemHistory,
		},

		// Subscriptions and available groups.
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/subscriptions",
			OfficialPath: "/api/v1/subscriptions",
			Project:      projectSubscriptions,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/subscriptions/progress",
			OfficialPath: "/api/v1/subscriptions/progress",
			Project:      projectSubscriptionProgress,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/groups",
			OfficialPath: "/api/v1/groups/available",
			Project:      projectGroups,
		},

		// Announcements.
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/announcements",
			OfficialPath: "/api/v1/announcements",
			QueryFields:  []string{"unread_only"},
			Project:      projectAnnouncements,
		},
		{
			Method:         http.MethodPost,
			PanelPath:      "/api/user/announcements/{announcement_id}/read",
			OfficialPath:   "/api/v1/announcements/{announcement_id}/read",
			PathParam:      "announcement_id",
			RequireCSRF:    true,
			AllowEmptyBody: true,
			Project:        projectMessage,
		},

		// TOTP management.
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/totp/status",
			OfficialPath: "/api/v1/user/totp/status",
			Project:      projectTOTPStatus,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/totp/verification-method",
			OfficialPath: "/api/v1/user/totp/verification-method",
			Project:      projectTOTPVerificationMethod,
		},
		{
			Method:         http.MethodPost,
			PanelPath:      "/api/user/totp/send-code",
			OfficialPath:   "/api/v1/user/totp/send-code",
			RequireCSRF:    true,
			AllowEmptyBody: true,
			Project:        projectSuccess,
		},
		{
			Method:         http.MethodPost,
			PanelPath:      "/api/user/totp/setup",
			OfficialPath:   "/api/v1/user/totp/setup",
			RequireCSRF:    true,
			AllowEmptyBody: true,
			ReqFields:      []string{"email_code", "password"},
			Project:        projectTOTPSetup,
		},
		{
			Method:       http.MethodPost,
			PanelPath:    "/api/user/totp/enable",
			OfficialPath: "/api/v1/user/totp/enable",
			RequireCSRF:  true,
			ReqFields:    []string{"totp_code", "setup_token"},
			Project:      projectSuccess,
		},
		{
			Method:       http.MethodPost,
			PanelPath:    "/api/user/totp/disable",
			OfficialPath: "/api/v1/user/totp/disable",
			RequireCSRF:  true,
			ReqFields:    []string{"email_code", "password"},
			Project:      projectSuccess,
		},

		// Feature-gated catalog endpoints.
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/channels",
			OfficialPath: "/api/v1/channels/available",
			FeatureFlag:  FlagAvailableChannels,
			Project:      projectChannels,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/models",
			OfficialPath: "/api/v1/model-plaza",
			FeatureFlag:  FlagModelPlaza,
			Project:      projectModelPlaza,
		},

		// MCP OAuth connection management and authorization (standalone only).
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/mcp/config",
			OfficialPath: "/api/v1/user/mcp/config",
			FeatureFlag:  FlagMCP,
			Project:      projectMCPConfig,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/mcp/grants",
			OfficialPath: "/api/v1/user/mcp/grants",
			FeatureFlag:  FlagMCP,
			Project:      projectMCPGrants,
		},
		{
			Method:         http.MethodDelete,
			PanelPath:      "/api/user/mcp/grants/{grant_id}",
			OfficialPath:   "/api/v1/user/mcp/grants/{grant_id}",
			PathParam:      "grant_id",
			RequireCSRF:    true,
			AllowEmptyBody: true,
			FeatureFlag:    FlagMCP,
			Project:        projectMCPRevoke,
		},
		{
			Method:       http.MethodGet,
			PanelPath:    "/api/user/mcp/authorize",
			OfficialPath: "/api/v1/user/mcp/authorize",
			QueryFields:  mcpAllowedQueryKeys,
			FeatureFlag:  FlagMCP,
			Project:      projectMCPConsent,
		},
		{
			Method:       http.MethodPost,
			PanelPath:    "/api/user/mcp/authorize",
			OfficialPath: "/api/v1/user/mcp/authorize",
			RequireCSRF:  true,
			ReqFields:    []string{"authorization", "approved", "scope", "read_only", "totp"},
			FeatureFlag:  FlagMCP,
			Project:      projectMCPAuthorizeResult,
		},
	}
}
