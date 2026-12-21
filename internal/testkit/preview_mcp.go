package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const previewMCPResource = "http://127.0.0.1:28741/api/v1/mcp"

func ensurePreviewMCPGrants(grants *[]mockMCPGrant) {
	if *grants != nil {
		return
	}
	now := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	used := now.Add(30 * time.Minute)
	*grants = []mockMCPGrant{{
		ID:       "mcp_grant_demo_01",
		ClientID: "mcp_client_demo_01",
		Client:   "Claude Desktop",
		Scope:    "user",
		ReadOnly: true,
		Created:  now,
		Expires:  now.Add(30 * 24 * time.Hour),
		LastUsed: &used,
	}}
}

func previewMCPClientName(clientID string) string {
	switch clientID {
	case "mcp_client_demo_01", "":
		return "Claude Desktop"
	default:
		return "MCP Client (" + clientID + ")"
	}
}

func buildPreviewMCPRedirect(rawRedirectURI, state string, approved bool, seq int) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawRedirectURI))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	q := u.Query()
	if approved {
		q.Set("code", fmt.Sprintf("mcp_demo_code_%02d", seq))
	} else {
		q.Set("error", "access_denied")
	}
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return u.String(), true
}

// servePreviewMCPLocked serves the official /api/v1/user/mcp/* endpoints for both
// the center preview fixture and the standalone preview official mock.
func servePreviewMCPLocked(w http.ResponseWriter, r *http.Request, path, role string, grants *[]mockMCPGrant, seq *int) bool {
	if !strings.HasPrefix(path, "/user/mcp") {
		return false
	}
	switch {
	case path == "/user/mcp/config" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{"resource": previewMCPResource})
		return true
	case path == "/user/mcp/grants" && r.Method == http.MethodGet:
		ensurePreviewMCPGrants(grants)
		officialSuccess(w, *grants)
		return true
	case strings.HasPrefix(path, "/user/mcp/grants/") && r.Method == http.MethodDelete:
		ensurePreviewMCPGrants(grants)
		id := strings.TrimPrefix(path, "/user/mcp/grants/")
		found := false
		revoked := time.Now().UTC()
		for i := range *grants {
			if (*grants)[i].ID == id {
				(*grants)[i].Revoked = &revoked
				found = true
			}
		}
		if !found {
			officialFail(w, http.StatusNotFound, "MCP_GRANT_NOT_FOUND", "grant not found")
			return true
		}
		officialSuccess(w, map[string]any{"revoked": true})
		return true
	case path == "/user/mcp/authorize" && r.Method == http.MethodGet:
		q := r.URL.Query()
		clientID := strings.TrimSpace(q.Get("client_id"))
		if clientID == "" {
			clientID = "mcp_client_demo_01"
		}
		redirectURI := strings.TrimSpace(q.Get("redirect_uri"))
		if redirectURI == "" {
			redirectURI = "http://127.0.0.1:54123/callback"
		}
		resource := strings.TrimSpace(q.Get("resource"))
		if resource == "" {
			resource = previewMCPResource
		}
		officialSuccess(w, map[string]any{
			"client_id":    clientID,
			"client_name":  previewMCPClientName(clientID),
			"redirect_uri": redirectURI,
			"resource":     resource,
			"scope":        "mcp",
		})
		return true
	case path == "/user/mcp/authorize" && r.Method == http.MethodPost:
		var in struct {
			Authorization struct {
				ClientID    string `json:"client_id"`
				RedirectURI string `json:"redirect_uri"`
				State       string `json:"state"`
				Resource    string `json:"resource"`
			} `json:"authorization"`
			Approved bool   `json:"approved"`
			Scope    string `json:"scope"`
			ReadOnly *bool  `json:"read_only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid mcp authorize body")
			return true
		}
		if in.Approved && in.Scope == "admin" && role != "admin" {
			officialFail(w, http.StatusForbidden, "FORBIDDEN", "admin scope requires admin role")
			return true
		}
		readOnly := true
		if in.ReadOnly != nil {
			readOnly = *in.ReadOnly
		}
		scope := in.Scope
		if scope != "admin" {
			scope = "user"
		}
		clientID := strings.TrimSpace(in.Authorization.ClientID)
		if clientID == "" {
			clientID = "mcp_client_demo_01"
		}
		redirectURI := strings.TrimSpace(in.Authorization.RedirectURI)
		if redirectURI == "" {
			redirectURI = "http://127.0.0.1:54123/callback"
		}
		*seq++
		redirectURL, ok := buildPreviewMCPRedirect(redirectURI, in.Authorization.State, in.Approved, *seq)
		if !ok {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid redirect_uri")
			return true
		}
		if in.Approved {
			ensurePreviewMCPGrants(grants)
			now := time.Now().UTC()
			*grants = append(*grants, mockMCPGrant{
				ID:       fmt.Sprintf("mcp_grant_demo_%02d", *seq+1),
				ClientID: clientID,
				Client:   previewMCPClientName(clientID),
				Scope:    scope,
				ReadOnly: readOnly,
				Created:  now,
				Expires:  now.Add(30 * 24 * time.Hour),
			})
		}
		officialSuccess(w, map[string]any{"redirect_url": redirectURL})
		return true
	}
	return false
}
