package fleetapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const defaultCommandTTL = 5 * time.Minute

func (h *Handler) createPairing(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	target := core.AuditTarget{Action: platform.ActionGatePair, TargetType: "gate_pair"}
	if err := platform.CheckAccess(a.Operator, platform.ActionGatePair, 0); err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	var req struct {
		SiteName string   `json:"site_name,omitempty"`
		Domain   string   `json:"domain,omitempty"`
		Region   string   `json:"region,omitempty"`
		Tags     []string `json:"tags,omitempty"`
	}
	if r.Body != nil && r.Body != http.NoBody && (r.ContentLength > 0 || r.Header.Get("Content-Type") != "") {
		if err := platform.DecodeBodyInto(r, &req); err != nil {
			h.audit(r, a.Operator, target, err)
			return err
		}
	}
	if len(req.SiteName) > 120 || len(req.Domain) > 255 || len(req.Region) > 64 || len(req.Tags) > 32 {
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	if h.commands == nil {
		err := platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	token, err := h.commands.CreatePairToken(r.Context(), req.SiteName, req.Domain, req.Region, req.Tags)
	if err != nil {
		err = platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	origin := ""
	if h.s != nil {
		origin = strings.TrimSpace(h.s.Origin)
	}
	cmd := fmt.Sprintf("sub2api-panel gate --center %s --pair-token %s", origin, token)
	expiresAt := h.nowFn().UTC().Add(fleetproto.PairTokenTTL).Format(time.RFC3339)
	h.audit(r, a.Operator, target, nil)
	platform.WriteJSON(w, http.StatusOK, PairingResultView{Command: cmd, ExpiresAt: expiresAt})
	return nil
}

func (h *Handler) patchSite(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteRow, err := h.resolveSiteByKey(r.Context(), a.Operator, platform.ActionSiteWrite, r.PathValue("site_key"))
	if err != nil {
		if prob, ok := err.(*platform.Problem); ok && prob.Status == http.StatusForbidden {
			target := core.AuditTarget{Action: platform.ActionSiteWrite, TargetType: "site", TargetKey: r.PathValue("site_key")}
			h.audit(r, a.Operator, target, err)
		}
		return err
	}
	siteID := siteRow.ID
	target := core.AuditTarget{Action: platform.ActionSiteWrite, SiteID: siteID, TargetType: "site", TargetKey: siteRow.SiteKey}
	input, err := platform.DecodeBody[struct {
		Name   *string   `json:"name,omitempty"`
		Region *string   `json:"region,omitempty"`
		Tags   *[]string `json:"tags,omitempty"`
	}](r)
	if err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	var patch SiteMetaPatch
	if input.Name != nil {
		n := strings.TrimSpace(*input.Name)
		if n == "" || len(n) > 120 {
			err := platform.Fail(http.StatusBadRequest, "invalid_input")
			h.audit(r, a.Operator, target, err)
			return err
		}
		patch.Name = &n
	}
	if input.Region != nil {
		reg := strings.TrimSpace(*input.Region)
		if len(reg) > 64 {
			err := platform.Fail(http.StatusBadRequest, "invalid_input")
			h.audit(r, a.Operator, target, err)
			return err
		}
		patch.Region = &reg
	}
	if input.Tags != nil {
		if len(*input.Tags) > 32 {
			err := platform.Fail(http.StatusBadRequest, "invalid_input")
			h.audit(r, a.Operator, target, err)
			return err
		}
		clean := make([]string, 0, len(*input.Tags))
		for _, t := range *input.Tags {
			trimmed := strings.TrimSpace(t)
			if trimmed == "" || len(trimmed) > 48 {
				err := platform.Fail(http.StatusBadRequest, "invalid_input")
				h.audit(r, a.Operator, target, err)
				return err
			}
			clean = append(clean, trimmed)
		}
		patch.Tags = &clean
	}
	if patch.Name == nil && patch.Region == nil && patch.Tags == nil {
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	if h.repo == nil {
		err := platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	updated, err := h.repo.UpdateSiteMeta(r.Context(), siteID, patch, h.nowFn().UTC().Unix())
	if err != nil {
		if err == ErrNotFound {
			err = platform.Fail(http.StatusNotFound, "not_found")
		} else {
			err = platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		h.audit(r, a.Operator, target, err)
		return err
	}
	view, err := h.buildSiteDetailView(r, *updated)
	if err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	h.audit(r, a.Operator, target, nil)
	platform.WriteJSON(w, http.StatusOK, view)
	return nil
}

func (h *Handler) postAccountAction(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteRow, err := h.resolveSiteByKey(r.Context(), a.Operator, platform.ActionPoolWrite, r.PathValue("site_key"))
	if err != nil {
		if prob, ok := err.(*platform.Problem); ok && prob.Status == http.StatusForbidden {
			target := core.AuditTarget{Action: platform.ActionPoolWrite, TargetType: "site_account", TargetKey: r.PathValue("site_key") + "/" + r.PathValue("account_id")}
			h.audit(r, a.Operator, target, err)
		}
		return err
	}
	accountID, err := platform.ParsePositiveIDString(r.PathValue("account_id"))
	if err != nil {
		return err
	}
	siteID := siteRow.ID
	target := core.AuditTarget{
		Action:     platform.ActionPoolWrite,
		SiteID:     siteID,
		TargetType: "site_account",
		TargetKey:  fmt.Sprintf("%s/%s", siteRow.SiteKey, formatInt64(accountID)),
	}
	input, err := platform.DecodeBody[struct {
		Action string          `json:"action"`
		Patch  json.RawMessage `json:"patch,omitempty"`
		TOTP   string          `json:"totp,omitempty"`
	}](r)
	if err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	action := strings.TrimSpace(strings.ToLower(input.Action))
	var kind fleetproto.CommandKind
	needsTOTP := false
	switch action {
	case "update", "enable", "disable", "delete":
		kind = fleetproto.CommandAccountAction
		needsTOTP = true
	case "test":
		kind = fleetproto.CommandAccountAction
	case "sync_rate", "sync_models":
		kind = fleetproto.CommandAccountProbeSync
	default:
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	target.Action = "account." + action
	if needsTOTP || strings.TrimSpace(input.TOTP) != "" {
		if err := h.requireStepUp(r, a.Operator, input.TOTP); err != nil {
			h.audit(r, a.Operator, target, err)
			return err
		}
	}
	if len(input.Patch) > 0 && !json.Valid(input.Patch) {
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	if h.repo == nil || h.commands == nil {
		err := platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	dev, err := h.activeDeviceForSite(r, siteID)
	if err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	payload := struct {
		AccountID int64           `json:"account_id"`
		Action    string          `json:"action"`
		Patch     json.RawMessage `json:"patch,omitempty"`
	}{
		AccountID: accountID,
		Action:    action,
		Patch:     input.Patch,
	}
	opID := idempotencyKey(r, "acct")
	rec, _, err := h.commands.EnqueueCommand(r.Context(), dev.DeviceID, opID, kind, payload, defaultCommandTTL)
	if err != nil {
		err = platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	h.audit(r, a.Operator, target, nil)
	platform.WriteJSON(w, http.StatusAccepted, CommandQueuedView{CommandID: rec.CommandID})
	return nil
}

func (h *Handler) postUserActions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	target := core.AuditTarget{Action: "user.action", TargetType: "site_user"}
	input, err := platform.DecodeBody[struct {
		Targets []struct {
			SiteKey string `json:"site_key"`
			UserID  string `json:"user_id"`
		} `json:"targets"`
		Action string          `json:"action"`
		Params json.RawMessage `json:"params,omitempty"`
		TOTP   string          `json:"totp,omitempty"`
	}](r)
	if err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	if len(input.Targets) == 0 || len(input.Targets) > 200 {
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	action := strings.TrimSpace(strings.ToLower(input.Action))
	switch action {
	case "adjust_balance", "disable", "enable", "set_group_rate", "reset_limits":
	default:
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	target.Action = "user." + action
	type resolvedTarget struct {
		siteRow *SiteRow
		userID  int64
		userStr string
	}
	resolvedTargets := make([]resolvedTarget, 0, len(input.Targets))
	for _, tgt := range input.Targets {
		uid, err := platform.ParsePositiveIDString(tgt.UserID)
		if err != nil {
			h.audit(r, a.Operator, target, err)
			return err
		}
		siteRow, err := h.resolveSiteByKey(r.Context(), a.Operator, platform.ActionUserWrite, tgt.SiteKey)
		if err != nil {
			h.audit(r, a.Operator, target, err)
			return err
		}
		resolvedTargets = append(resolvedTargets, resolvedTarget{siteRow: siteRow, userID: uid, userStr: formatInt64(uid)})
	}
	if len(resolvedTargets) == 1 {
		target.SiteID = resolvedTargets[0].siteRow.ID
		target.TargetKey = fmt.Sprintf("%s/%s", resolvedTargets[0].siteRow.SiteKey, resolvedTargets[0].userStr)
	}
	if err := h.requireStepUp(r, a.Operator, input.TOTP); err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	if len(input.Params) > 0 && !json.Valid(input.Params) {
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	if h.repo == nil || h.commands == nil {
		err := platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}

	// Resolve active Gate devices before enqueueing so unauthorized/missing sites fail fast.
	siteDevices := make(map[int64]GateDeviceRow)
	for _, tgt := range resolvedTargets {
		if _, ok := siteDevices[tgt.siteRow.ID]; ok {
			continue
		}
		dev, err := h.activeDeviceForSite(r, tgt.siteRow.ID)
		if err != nil {
			target.SiteID = tgt.siteRow.ID
			h.audit(r, a.Operator, target, err)
			return err
		}
		siteDevices[tgt.siteRow.ID] = *dev
	}

	jobID := randomID("job")
	for idx, tgt := range resolvedTargets {
		dev := siteDevices[tgt.siteRow.ID]
		payload := struct {
			JobID  string          `json:"job_id"`
			UserID int64           `json:"user_id"`
			Action string          `json:"action"`
			Params json.RawMessage `json:"params,omitempty"`
		}{
			JobID:  jobID,
			UserID: tgt.userID,
			Action: action,
			Params: input.Params,
		}
		opID := fmt.Sprintf("%s_%d", jobID, idx)
		if _, _, err := h.commands.EnqueueCommand(r.Context(), dev.DeviceID, opID, fleetproto.CommandUserAction, payload, defaultCommandTTL); err != nil {
			err = platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			h.audit(r, a.Operator, target, err)
			return err
		}
	}
	h.audit(r, a.Operator, target, nil)
	platform.WriteJSON(w, http.StatusAccepted, JobQueuedView{JobID: jobID})
	return nil
}

func (h *Handler) putKeyPurpose(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteRow, err := h.resolveSiteByKey(r.Context(), a.Operator, platform.ActionPoolWrite, r.PathValue("site_key"))
	if err != nil {
		if prob, ok := err.(*platform.Problem); ok && prob.Status == http.StatusForbidden {
			target := core.AuditTarget{Action: "key.purpose", TargetType: "api_key", TargetKey: r.PathValue("site_key") + "/" + r.PathValue("key_id")}
			h.audit(r, a.Operator, target, err)
		}
		return err
	}
	keyID, err := platform.ParsePositiveIDString(r.PathValue("key_id"))
	if err != nil {
		return err
	}
	siteID := siteRow.ID
	keyIDStr := formatInt64(keyID)
	target := core.AuditTarget{
		Action:     "key.purpose",
		SiteID:     siteID,
		TargetType: "api_key",
		TargetKey:  fmt.Sprintf("%s/%s", siteRow.SiteKey, keyIDStr),
	}
	input, err := platform.DecodeBody[struct {
		Purpose        string `json:"purpose"`
		DownstreamName string `json:"downstream_name,omitempty"`
	}](r)
	if err != nil {
		h.audit(r, a.Operator, target, err)
		return err
	}
	purpose := strings.TrimSpace(strings.ToLower(input.Purpose))
	switch purpose {
	case fleetstore.PurposeUser, fleetstore.PurposeDownstream, fleetstore.PurposeSelf:
	default:
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	downstream := strings.TrimSpace(input.DownstreamName)
	if len(downstream) > 120 {
		err := platform.Fail(http.StatusBadRequest, "invalid_input")
		h.audit(r, a.Operator, target, err)
		return err
	}
	if purpose != fleetstore.PurposeDownstream {
		downstream = ""
	}
	if h.repo == nil {
		err := platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	err = h.repo.UpsertKeyPurpose(r.Context(), fleetstore.KeyPurposeRecord{
		SiteID:         siteID,
		KeyID:          keyID,
		Purpose:        purpose,
		DownstreamName: downstream,
	}, h.nowFn().UTC().Unix())
	if err != nil {
		err = platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		h.audit(r, a.Operator, target, err)
		return err
	}
	h.audit(r, a.Operator, target, nil)
	platform.WriteJSON(w, http.StatusOK, KeyPurposeView{
		SiteKey:        siteRow.SiteKey,
		KeyID:          keyIDStr,
		Purpose:        purpose,
		DownstreamName: downstream,
	})
	return nil
}

func (h *Handler) activeDeviceForSite(r *http.Request, siteID int64) (*GateDeviceRow, error) {
	siteRow, err := h.repo.GetSite(r.Context(), siteID)
	if err != nil {
		if err == ErrNotFound {
			return nil, platform.Fail(http.StatusNotFound, "not_found")
		}
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devices, err := h.repo.ListGateDevices(r.Context(), []string{siteRow.SiteKey})
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devByKey := h.resolveDeviceStates(r.Context(), devices)
	st, ok := devByKey[siteRow.SiteKey]
	if !ok || st.row.Status != "active" {
		return nil, platform.Fail(http.StatusConflict, "gate_offline")
	}
	return &st.row, nil
}

func idempotencyKey(r *http.Request, prefix string) string {
	raw := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(raw) >= 8 && len(raw) <= 128 && !strings.ContainsAny(raw, " \t\r\n/\\") {
		return raw
	}
	return randomID(prefix)
}

func formatInt64(v int64) string {
	return fmt.Sprintf("%d", v)
}
