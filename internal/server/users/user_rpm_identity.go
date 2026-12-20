package users

import (
	"net/http"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

var allowedAuthIdentityProviders = map[string]bool{
	"email":    true,
	"linuxdo":  true,
	"oidc":     true,
	"wechat":   true,
	"dingtalk": true,
}

func decodeOptionalDeleteTOTP(r *http.Request) (string, error) {
	if r == nil || r.Body == nil || r.ContentLength == 0 {
		return "", nil
	}
	input, err := platform.DecodeBody[struct {
		TOTP string `json:"totp,omitempty"`
	}](r)
	if err != nil {
		return "", platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	return strings.TrimSpace(input.TOTP), nil
}

func (h *handler) adminSubscriptionProgress(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	view, err := siteQueryAs[sitecall.SubscriptionProgressView](r.Context(), h.s, siteID, "subscriptions.progress", idParam(id), nil)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) deleteAdminSubscription(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	bodyTOTP, err := decodeOptionalDeleteTOTP(r)
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, bodyTOTP)); err != nil {
		h.auditWrite(r, a, "subscriptions.delete", siteID, "subscription", errTargetID(id), err)
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "subscriptions.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "subscriptions.delete", siteID, "subscription", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) adminUserRPMStatus(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	view, err := siteQueryAs[sitecall.UserRPMStatusView](r.Context(), h.s, siteID, "users.rpm_status", idParam(id), nil)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) bindUserAuthIdentity(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		ProviderType    string            `json:"provider_type"`
		ProviderKey     string            `json:"provider_key"`
		ProviderSubject string            `json:"provider_subject"`
		Issuer          *string           `json:"issuer,omitempty"`
		Metadata        map[string]string `json:"metadata,omitempty"`
		Channel         *struct {
			Channel        string            `json:"channel"`
			ChannelAppID   string            `json:"channel_app_id"`
			ChannelSubject string            `json:"channel_subject"`
			Metadata       map[string]string `json:"metadata,omitempty"`
		} `json:"channel,omitempty"`
		TOTP string `json:"totp,omitempty"`
	}](r)
	if err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	pType := strings.ToLower(strings.TrimSpace(input.ProviderType))
	pKey := strings.TrimSpace(input.ProviderKey)
	pSub := strings.TrimSpace(input.ProviderSubject)
	if !allowedAuthIdentityProviders[pType] || pKey == "" || len(pKey) > 128 || pSub == "" || len(pSub) > 255 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Issuer != nil && len(strings.TrimSpace(*input.Issuer)) > 255 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if len(input.Metadata) > 32 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	payload := map[string]any{
		"provider_type":    pType,
		"provider_key":     pKey,
		"provider_subject": pSub,
	}
	if input.Issuer != nil && strings.TrimSpace(*input.Issuer) != "" {
		payload["issuer"] = strings.TrimSpace(*input.Issuer)
	}
	if len(input.Metadata) > 0 {
		payload["metadata"] = input.Metadata
	}
	if input.Channel != nil {
		ch := strings.TrimSpace(input.Channel.Channel)
		chApp := strings.TrimSpace(input.Channel.ChannelAppID)
		chSub := strings.TrimSpace(input.Channel.ChannelSubject)
		if ch == "" || len(ch) > 64 || len(chApp) > 128 || chSub == "" || len(chSub) > 255 || len(input.Channel.Metadata) > 32 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		chObj := map[string]any{
			"channel":         ch,
			"channel_app_id":  chApp,
			"channel_subject": chSub,
		}
		if len(input.Channel.Metadata) > 0 {
			chObj["metadata"] = input.Channel.Metadata
		}
		payload["channel"] = chObj
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "users.auth_identities.bind", siteID, "site_user", errTargetID(id), err)
		return err
	}
	view, err := siteMutateAs[sitecall.BoundAuthIdentityView](r.Context(), h.s, siteID, "users.auth_identities.bind", idParam(id), nil, payload, "")
	h.auditWrite(r, a, "users.auth_identities.bind", siteID, "site_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, view, err)
}
