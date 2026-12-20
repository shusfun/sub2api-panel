package system

import (
	"net/http"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

// 个人设置：直接维护中控台 Operator 账号资料、密码与活跃会话。
func (h *handler) personalSettingsRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/settings/profile", false, h.profile)
	h.s.Route(mux, "PUT /api/settings/profile", false, h.updateProfile)
	h.s.Route(mux, "PUT /api/settings/password", false, h.changePassword)
}

type profileView struct {
	ID          int64  `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	RoleCode    string `json:"role_code"`
	Status      string `json:"status"`
	TOTPEnabled bool   `json:"totp_enabled"`
	LastLoginAt string `json:"last_login_at,omitempty"`
}

func (h *handler) profile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	op, err := h.s.Database.Operator.Get(r.Context(), int(a.Operator.ID))
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	lastLogin := ""
	if op.LastLoginAt > 0 {
		lastLogin = time.Unix(op.LastLoginAt, 0).UTC().Format(time.RFC3339)
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.WriteJSON(w, http.StatusOK, profileView{
		ID:          int64(op.ID),
		Email:       op.Email,
		DisplayName: op.DisplayName,
		Username:    op.DisplayName,
		Role:        string(op.RoleCode),
		RoleCode:    string(op.RoleCode),
		Status:      string(op.Status),
		TOTPEnabled: op.TotpEnabled,
		LastLoginAt: lastLogin,
	})
	return nil
}

func (h *handler) updateProfile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	input, err := platform.DecodeBody[struct {
		DisplayName *string `json:"display_name,omitempty"`
		Username    *string `json:"username,omitempty"`
	}](r)
	if err != nil {
		return err
	}
	var nextName *string
	if input.DisplayName != nil {
		v := strings.TrimSpace(*input.DisplayName)
		nextName = &v
	} else if input.Username != nil {
		v := strings.TrimSpace(*input.Username)
		nextName = &v
	}
	if nextName == nil || len([]rune(*nextName)) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	_, err = h.s.Database.Operator.UpdateOneID(int(a.Operator.ID)).
		SetDisplayName(*nextName).
		SetUpdatedAt(time.Now().Unix()).
		Save(r.Context())
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	return h.profile(w, r, a)
}

func (h *handler) changePassword(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	input, err := platform.DecodeBody[struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}](r)
	if err != nil || input.Old == "" || len(input.Old) > 256 || len(input.New) < 12 || len(input.New) > 256 || input.Old == input.New {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	op, err := h.s.Database.Operator.Get(r.Context(), int(a.Operator.ID))
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if !platform.VerifyPassword(input.Old, op.PasswordHash) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	newHash, err := platform.HashPassword(input.New)
	if err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if _, err := h.s.Database.Operator.UpdateOneID(op.ID).
		SetPasswordHash(newHash).
		SetUpdatedAt(time.Now().Unix()).
		Save(r.Context()); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	// 改密后立即吊销该操作者全部活跃会话，强制重新登录。
	if h.s.Sessions != nil {
		if a.Local != nil {
			h.s.Sessions.Revoke(r.Context(), a.Local)
		}
		_, _ = h.s.Sessions.RevokeOtherOperatorSessions(r.Context(), a.Operator.ID, nil, time.Now())
	}
	platform.ClearSessionCookie(w, strings.HasPrefix(h.s.Origin, "https://"))
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}
