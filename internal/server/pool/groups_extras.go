package pool

import (
	"net/http"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func poolStepUpCode(r *http.Request, bodyCode string) string {
	if c := strings.TrimSpace(bodyCode); c != "" {
		return c
	}
	if r == nil {
		return ""
	}
	if c := strings.TrimSpace(r.Header.Get("X-TOTP-Code")); c != "" {
		return c
	}
	if r.URL != nil {
		return strings.TrimSpace(r.URL.Query().Get("totp"))
	}
	return ""
}

func poolOptionalDeleteTOTP(r *http.Request) (string, error) {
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

func (h *handler) auditPoolWrite(r *http.Request, a core.SessionAuth, action string, siteID int64, targetType, targetKey string, err error) {
	if h.s == nil {
		return
	}
	h.s.AuditRequest(r, a.Operator, core.AuditTarget{
		Action:     action,
		SiteID:     siteID,
		TargetType: targetType,
		TargetKey:  targetKey,
	}, err)
}

func (h *handler) adminGroupLiveCapability(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	view, err := siteQueryAs[sitecall.PoolGroupLiveCapabilityView](h, r.Context(), siteID, "pool.groups.live_capability", nil, nil, poolReadTimeout)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) setGroupRPMOverrides(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Entries []struct {
			UserID      int64 `json:"user_id"`
			RPMOverride *int  `json:"rpm_override"`
		} `json:"entries"`
		TOTP string `json:"totp,omitempty"`
	}](r)
	if err != nil || len(input.Entries) == 0 || len(input.Entries) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, entry := range input.Entries {
		if entry.UserID < 1 || (entry.RPMOverride != nil && (*entry.RPMOverride < 0 || *entry.RPMOverride > 1_000_000)) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	targetKey := strconv.FormatInt(id, 10)
	if err := h.s.RequireOptionalStepUp(r, a, poolStepUpCode(r, input.TOTP)); err != nil {
		h.auditPoolWrite(r, a, "pool.group.rpm_overrides.set", siteID, "group", targetKey, err)
		return err
	}
	payload := struct {
		Entries []struct {
			UserID      int64 `json:"user_id"`
			RPMOverride *int  `json:"rpm_override"`
		} `json:"entries"`
	}{Entries: input.Entries}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.group.rpm_overrides.set", idPathParams(id), nil, payload, "", poolWriteTimeout)
	h.auditPoolWrite(r, a, "pool.group.rpm_overrides.set", siteID, "group", targetKey, err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) clearGroupRPMOverrides(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	bodyTOTP, err := poolOptionalDeleteTOTP(r)
	if err != nil {
		return err
	}
	targetKey := strconv.FormatInt(id, 10)
	if err := h.s.RequireOptionalStepUp(r, a, poolStepUpCode(r, bodyTOTP)); err != nil {
		h.auditPoolWrite(r, a, "pool.group.rpm_overrides.clear", siteID, "group", targetKey, err)
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.group.rpm_overrides.clear", idPathParams(id), nil, nil, "", poolWriteTimeout)
	h.auditPoolWrite(r, a, "pool.group.rpm_overrides.clear", siteID, "group", targetKey, err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}
