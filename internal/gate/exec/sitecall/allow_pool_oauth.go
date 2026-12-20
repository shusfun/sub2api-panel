package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func registerPoolOAuth(r *Registry) {
	oauthStartBody := []string{
		"proxy_id", "project_id", "oauth_type", "tier_id", "redirect_uri",
	}
	oauthCompleteBody := []string{
		"session_id", "state", "code", "proxy_id", "project_id",
		"oauth_type", "tier_id", "redirect_uri",
		"account_id", "name", "group_ids", "concurrency", "priority",
	}
	oauthCookieBody := []string{
		"session_key", "proxy_id", "account_id", "name", "group_ids",
	}

	endpoints := []Endpoint{
		// --- OAuth auth URL generation (token exchange must run locally inside Gate) ---
		{
			ID:                "pool.oauth.start.openai",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/openai/generate-auth-url",
			AllowedBody:       oauthStartBody,
			RedactResponseLog: true,
			MaxResponseBytes:  64 << 10,
		},
		{
			ID:                "pool.oauth.start.anthropic",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/accounts/generate-auth-url",
			AllowedBody:       oauthStartBody,
			RedactResponseLog: true,
			MaxResponseBytes:  64 << 10,
		},
		{
			ID:                "pool.oauth.start.anthropic_setup",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/accounts/generate-setup-token-url",
			AllowedBody:       oauthStartBody,
			RedactResponseLog: true,
			MaxResponseBytes:  64 << 10,
		},
		{
			ID:                "pool.oauth.start.gemini",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/gemini/oauth/auth-url",
			AllowedBody:       oauthStartBody,
			RedactResponseLog: true,
			MaxResponseBytes:  64 << 10,
		},
		{
			ID:                "pool.oauth.start.antigravity",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/antigravity/oauth/auth-url",
			AllowedBody:       oauthStartBody,
			RedactResponseLog: true,
			MaxResponseBytes:  64 << 10,
		},
		{
			ID:                "pool.oauth.start.grok",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/grok/oauth/auth-url",
			AllowedBody:       oauthStartBody,
			RedactResponseLog: true,
			MaxResponseBytes:  64 << 10,
		},

		// --- OAuth code exchange & Cookie auth (closed loop strictly inside Gate) ---
		{
			ID:                "pool.oauth.complete.openai",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/openai/exchange-code",
			AllowedBody:       oauthCompleteBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:   "pool.oauth.complete.openai",
				platform:     "openai",
				accountType:  "oauth",
				exchangePath: "/api/v1/admin/openai/exchange-code",
				requireState: true,
			}),
		},
		{
			ID:                "pool.oauth.complete.anthropic",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/accounts/exchange-code",
			AllowedBody:       oauthCompleteBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:    "pool.oauth.complete.anthropic",
				platform:      "anthropic",
				accountType:   "oauth",
				exchangePath:  "/api/v1/admin/accounts/exchange-code",
				useApplyRoute: true,
			}),
		},
		{
			ID:                "pool.oauth.complete.anthropic_setup",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/accounts/exchange-setup-token-code",
			AllowedBody:       oauthCompleteBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:    "pool.oauth.complete.anthropic_setup",
				platform:      "anthropic",
				accountType:   "setup-token",
				exchangePath:  "/api/v1/admin/accounts/exchange-setup-token-code",
				useApplyRoute: true,
			}),
		},
		{
			ID:                "pool.oauth.complete.gemini",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/gemini/oauth/exchange-code",
			AllowedBody:       oauthCompleteBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:   "pool.oauth.complete.gemini",
				platform:     "gemini",
				accountType:  "oauth",
				exchangePath: "/api/v1/admin/gemini/oauth/exchange-code",
				requireState: true,
			}),
		},
		{
			ID:                "pool.oauth.complete.antigravity",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/antigravity/oauth/exchange-code",
			AllowedBody:       oauthCompleteBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:   "pool.oauth.complete.antigravity",
				platform:     "antigravity",
				accountType:  "oauth",
				exchangePath: "/api/v1/admin/antigravity/oauth/exchange-code",
				requireState: true,
			}),
		},
		{
			ID:                "pool.oauth.complete.grok",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/grok/oauth/exchange-code",
			AllowedBody:       oauthCompleteBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:   "pool.oauth.complete.grok",
				platform:     "grok",
				accountType:  "oauth",
				exchangePath: "/api/v1/admin/grok/oauth/exchange-code",
			}),
		},
		{
			ID:                "pool.oauth.cookie_auth.anthropic",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/accounts/cookie-auth",
			AllowedBody:       oauthCookieBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:    "pool.oauth.cookie_auth.anthropic",
				platform:      "anthropic",
				accountType:   "oauth",
				exchangePath:  "/api/v1/admin/accounts/cookie-auth",
				useApplyRoute: true,
				isCookie:      true,
			}),
		},
		{
			ID:                "pool.oauth.cookie_auth.anthropic_setup",
			Kind:              fleetproto.CommandSiteMutate,
			Method:            http.MethodPost,
			PathTemplate:      "/api/v1/admin/accounts/setup-token-cookie-auth",
			AllowedBody:       oauthCookieBody,
			RedactResponseLog: true,
			MaxResponseBytes:  oauthAccountMaxResponseBytes,
			LocalExec: makeOAuthFlowExec(oauthFlowSpec{
				endpointID:    "pool.oauth.cookie_auth.anthropic_setup",
				platform:      "anthropic",
				accountType:   "setup-token",
				exchangePath:  "/api/v1/admin/accounts/setup-token-cookie-auth",
				useApplyRoute: true,
				isCookie:      true,
			}),
		},
	}

	for _, ep := range endpoints {
		r.MustRegister(ep)
	}
}
