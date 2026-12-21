package userproxy

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"sub2api-panel/internal/platform"
)

var (
	mcpGrantIDPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	mcpCodeChallengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

// MCPConfigView models GET /api/user/mcp/config.
type MCPConfigView struct {
	Resource string `json:"resource"`
}

// MCPGrantView is the allowlisted view of an MCP OAuth grant.
// Access/refresh tokens, code hashes, user_id, token_version, and resource are never exposed.
type MCPGrantView struct {
	ID          string  `json:"id"`
	ClientID    string  `json:"client_id"`
	ClientName  string  `json:"client_name"`
	Scope       string  `json:"scope"`
	ReadOnly    bool    `json:"read_only"`
	CreatedAt   string  `json:"created_at"`
	ExpiresAt   string  `json:"expires_at"`
	LastUsedAt  *string `json:"last_used_at"`
	RevokedAt   *string `json:"revoked_at"`
	Invalidated bool    `json:"invalidated"`
}

// MCPGrantsListView wraps GET /api/user/mcp/grants.
type MCPGrantsListView struct {
	Items []MCPGrantView `json:"items"`
}

// MCPRevokeView models DELETE /api/user/mcp/grants/{grant_id}.
type MCPRevokeView struct {
	Revoked bool `json:"revoked"`
}

// MCPConsentView models GET /api/user/mcp/authorize.
type MCPConsentView struct {
	ClientID    string `json:"client_id"`
	ClientName  string `json:"client_name"`
	RedirectURI string `json:"redirect_uri"`
	Resource    string `json:"resource"`
	Scope       string `json:"scope"`
}

// MCPAuthorizeResultView models POST /api/user/mcp/authorize.
type MCPAuthorizeResultView struct {
	RedirectURL string `json:"redirect_url"`
}

func isSafeMCPResourceURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "#") {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return true
	}
	if scheme == "http" {
		host := strings.ToLower(u.Hostname())
		return host == "127.0.0.1" || host == "localhost" || host == "::1"
	}
	return false
}

func isSafeMCPRedirectURI(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "#") {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" || u.Hostname() == "" || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "https" || scheme == "http"
}

func redirectOrigin(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

func validateMCPAuthorizeRedirectURL(redirectURL, expectedRedirectURI string) bool {
	if !isSafeMCPRedirectURI(redirectURL) || !isSafeMCPRedirectURI(expectedRedirectURI) {
		return false
	}
	dest, err := url.Parse(strings.TrimSpace(redirectURL))
	if err != nil {
		return false
	}
	expected, err := url.Parse(strings.TrimSpace(expectedRedirectURI))
	if err != nil {
		return false
	}
	return redirectOrigin(dest) == redirectOrigin(expected) && dest.Path == expected.Path
}

func projectMCPConfig(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[struct {
		Resource string `json:"resource"`
	}](raw)
	if err != nil {
		return nil, err
	}
	resource := strings.TrimSpace(w.Resource)
	if !isSafeMCPResourceURL(resource) {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return MCPConfigView{Resource: resource}, nil
}

func projectMCPGrants(raw json.RawMessage) (any, error) {
	type wireGrant struct {
		ID          string  `json:"id"`
		ClientID    string  `json:"client_id"`
		ClientName  string  `json:"client_name"`
		Scope       string  `json:"scope"`
		ReadOnly    bool    `json:"read_only"`
		CreatedAt   string  `json:"created_at"`
		ExpiresAt   string  `json:"expires_at"`
		LastUsedAt  *string `json:"last_used_at"`
		RevokedAt   *string `json:"revoked_at"`
		Invalidated bool    `json:"invalidated"`
	}
	rows, err := decodeOfficial[[]wireGrant](raw)
	if err != nil {
		return nil, err
	}
	items := make([]MCPGrantView, 0, len(rows))
	for _, g := range rows {
		id := strings.TrimSpace(g.ID)
		if !mcpGrantIDPattern.MatchString(id) {
			return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		if g.Scope != "user" && g.Scope != "admin" {
			return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		items = append(items, MCPGrantView{
			ID:          id,
			ClientID:    strings.TrimSpace(g.ClientID),
			ClientName:  strings.TrimSpace(g.ClientName),
			Scope:       g.Scope,
			ReadOnly:    g.ReadOnly,
			CreatedAt:   g.CreatedAt,
			ExpiresAt:   g.ExpiresAt,
			LastUsedAt:  g.LastUsedAt,
			RevokedAt:   g.RevokedAt,
			Invalidated: g.Invalidated,
		})
	}
	return MCPGrantsListView{Items: items}, nil
}

func projectMCPRevoke(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[struct {
		Revoked bool `json:"revoked"`
	}](raw)
	if err != nil {
		return nil, err
	}
	return MCPRevokeView{Revoked: w.Revoked}, nil
}

func projectMCPConsent(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[struct {
		ClientID    string `json:"client_id"`
		ClientName  string `json:"client_name"`
		RedirectURI string `json:"redirect_uri"`
		Resource    string `json:"resource"`
		Scope       string `json:"scope"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(w.ClientID) == "" ||
		strings.TrimSpace(w.ClientName) == "" ||
		!isSafeMCPRedirectURI(w.RedirectURI) ||
		!isSafeMCPResourceURL(w.Resource) ||
		w.Scope != "mcp" {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return MCPConsentView{
		ClientID:    strings.TrimSpace(w.ClientID),
		ClientName:  strings.TrimSpace(w.ClientName),
		RedirectURI: strings.TrimSpace(w.RedirectURI),
		Resource:    strings.TrimSpace(w.Resource),
		Scope:       w.Scope,
	}, nil
}

func projectMCPAuthorizeResult(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[struct {
		RedirectURL string `json:"redirect_url"`
	}](raw)
	if err != nil {
		return nil, err
	}
	redirectURL := strings.TrimSpace(w.RedirectURL)
	if !isSafeMCPRedirectURI(redirectURL) {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return MCPAuthorizeResultView{RedirectURL: redirectURL}, nil
}
