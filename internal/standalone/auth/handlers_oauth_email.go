package auth

import (
	"encoding/json"
	"net/http"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
)

const (
	pathOAuthPendingCreate    = "/api/v1/auth/oauth/pending/create-account"
	pathOAuthPendingBindLogin = "/api/v1/auth/oauth/pending/bind-login"
)

type oauthCompleteEmailRequest struct {
	ChallengeID string `json:"challenge_id"`
	Email       string `json:"email"`
	Password    string `json:"password,omitempty"`
	VerifyCode  string `json:"verify_code,omitempty"`
	Action      string `json:"action,omitempty"`
	captchaFields
}

func mergeOfficialCookies(base, updates []*http.Cookie) []*http.Cookie {
	index := make(map[string]int, len(base)+len(updates))
	out := make([]*http.Cookie, 0, len(base)+len(updates))
	add := func(ck *http.Cookie) {
		if ck == nil || ck.Name == "" || ck.Name == standalone.CookieName || ck.Name == platform.CookieName {
			return
		}
		if idx, exists := index[ck.Name]; exists {
			out[idx] = ck
			return
		}
		index[ck.Name] = len(out)
		out = append(out, ck)
	}
	for _, ck := range base {
		add(ck)
	}
	for _, ck := range updates {
		add(ck)
	}
	return out
}

func restoreStoredCookies(stored []storedCookie) []*http.Cookie {
	if len(stored) == 0 {
		return nil
	}
	out := make([]*http.Cookie, 0, len(stored))
	for _, ck := range stored {
		if ck.Name == "" || ck.Name == standalone.CookieName || ck.Name == platform.CookieName {
			continue
		}
		out = append(out, &http.Cookie{Name: ck.Name, Value: ck.Value})
	}
	return out
}

// postOAuthCompleteEmail completes a pending OAuth email/account flow using official
// POST /api/v1/auth/oauth/pending/create-account (default) or pending/bind-login (action="bind").
func (h *handler) postOAuthCompleteEmail(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[oauthCompleteEmailRequest](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(req.Email)
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "create"
	}
	if action != "create" && action != "bind" {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if !platform.ValidEmail(email) {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if action == "create" {
		if len(req.Password) < 6 || len(req.Password) > 256 {
			return platform.Fail(http.StatusBadRequest, "invalid_request")
		}
	} else if req.Password == "" || len(req.Password) > 256 {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := h.limiter.CheckIPEmail(r.Context(), rlLoginIP, rlLoginEmail, h.s.ClientIP(r), email); err != nil {
		return err
	}
	pending, err := h.challenges.Take(r.Context(), req.ChallengeID, challengeKindOAuth)
	if err != nil {
		return err
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	cookies := mergeOfficialCookies(filterOfficialCookies(r.Cookies()), restoreStoredCookies(pending.Cookies))

	var officialPath string
	var payload any
	if action == "bind" {
		officialPath = pathOAuthPendingBindLogin
		payload = struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}{
			Email:    email,
			Password: req.Password,
		}
	} else {
		officialPath = pathOAuthPendingCreate
		payload = struct {
			Email      string `json:"email"`
			Password   string `json:"password"`
			VerifyCode string `json:"verify_code,omitempty"`
			captchaFields
		}{
			Email:         email,
			Password:      req.Password,
			VerifyCode:    strings.TrimSpace(req.VerifyCode),
			captchaFields: req.captchaFields,
		}
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, officialPath, "", payload, cookies)
	if upErr != nil {
		return mapOfficialError(upErr, "oauth_failed")
	}
	var probe struct {
		Requires2FA     bool   `json:"requires_2fa"`
		TempToken       string `json:"temp_token"`
		UserEmailMasked string `json:"user_email_masked"`
		AuthResult      string `json:"auth_result"`
		Step            string `json:"step"`
		Email           string `json:"email"`
	}
	_ = json.Unmarshal(res.Data, &probe)
	if probe.Requires2FA {
		if strings.TrimSpace(probe.TempToken) == "" {
			return platform.Fail(http.StatusBadGateway, "oauth_failed")
		}
		cid, cErr := h.challenges.Save(r.Context(), challengePayload{
			Kind:      challengeKind2FA,
			TempToken: probe.TempToken,
			Provider:  pending.Provider,
			Redirect:  pending.Redirect,
		})
		if cErr != nil {
			return cErr
		}
		platform.WriteJSON(w, http.StatusOK, Challenge2FAResponse{
			Requires2FA:     true,
			ChallengeID:     cid,
			UserEmailMasked: probe.UserEmailMasked,
		})
		return nil
	}
	if probe.AuthResult == "pending_session" || probe.Step == "choose_account_action_required" {
		merged := mergeOfficialCookies(cookies, res.SetCookies)
		cid, cErr := h.saveOAuthChallenge(r, pending.Provider, pending.Redirect, merged)
		if cErr != nil {
			return cErr
		}
		respEmail := strings.TrimSpace(probe.Email)
		if respEmail == "" {
			respEmail = email
		}
		platform.WriteJSON(w, http.StatusOK, ChallengeBindResponse{
			RequiresBind: true,
			ChallengeID:  cid,
			Email:        respEmail,
		})
		return nil
	}
	var tok officialTokenResp
	if err := json.Unmarshal(res.Data, &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return platform.Fail(http.StatusBadGateway, "oauth_failed")
	}
	return h.createAndRespondSession(w, r, tok, false)
}
