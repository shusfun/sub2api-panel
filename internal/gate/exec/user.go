package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"sub2api-panel/internal/fleetproto"
)

const (
	userActionAdjustBalance = "adjust_balance"
	userActionDisable       = "disable"
	userActionEnable        = "enable"
	userActionSetGroupRate  = "set_group_rate"
	userActionResetLimits   = "reset_limits"
	userActionIssueKey      = "issue_key"

	maxBalanceAdjustMicros int64 = 1_000_000 * fleetproto.MicroScale
)

var allowedBalanceOps = map[string]bool{
	"set":      true,
	"add":      true,
	"subtract": true,
}

var allowedQuotaWindows = map[string]bool{
	"daily":   true,
	"weekly":  true,
	"monthly": true,
}

type userActionPayload struct {
	Action            string `json:"action"`
	UserID            int64  `json:"user_id"`
	Operation         string `json:"operation,omitempty"`
	AmountMicros      int64  `json:"amount_micros,omitempty"`
	Notes             string `json:"notes,omitempty"`
	GroupID           *int64 `json:"group_id,omitempty"`
	RateMicros        *int64 `json:"rate_micros,omitempty"`
	Platform          string `json:"platform,omitempty"`
	Window            string `json:"window,omitempty"`
	Name              string `json:"name,omitempty"`
	CustomKey         string `json:"custom_key,omitempty"`
	QuotaMicros       *int64 `json:"quota_micros,omitempty"`
	ExpiresInDays     *int   `json:"expires_in_days,omitempty"`
	RateLimit5hMicros *int64 `json:"rate_limit_5h_micros,omitempty"`
	RateLimit1dMicros *int64 `json:"rate_limit_1d_micros,omitempty"`
	RateLimit7dMicros *int64 `json:"rate_limit_7d_micros,omitempty"`
}

type userActionResult struct {
	Action        string `json:"action"`
	UserID        int64  `json:"user_id"`
	Status        string `json:"status,omitempty"`
	BalanceMicros *int64 `json:"balance_micros,omitempty"`
	GroupID       *int64 `json:"group_id,omitempty"`
	RateMicros    *int64 `json:"rate_micros,omitempty"`
	Platform      string `json:"platform,omitempty"`
	Window        string `json:"window,omitempty"`
	KeyID         int64  `json:"key_id,omitempty"`
	Name          string `json:"name,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	Mask          string `json:"mask,omitempty"`
	APIKey        string `json:"api_key,omitempty"`
	Replayed      bool   `json:"replayed,omitempty"`
}

func (rt *runtime) handleUserAction(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, json.RawMessage, error) {
	var in userActionPayload
	if err := decodeStrict(cmd.Payload, &in); err != nil {
		return nil, nil, err
	}
	if in.UserID <= 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "positive user_id is required", false)
	}
	switch in.Action {
	case userActionAdjustBalance:
		return rt.execUserAdjustBalance(ctx, cmd.OpID, in)
	case userActionDisable:
		return rt.execUserStatus(ctx, cmd.OpID, in.UserID, "disabled", userActionDisable)
	case userActionEnable:
		return rt.execUserStatus(ctx, cmd.OpID, in.UserID, "active", userActionEnable)
	case userActionSetGroupRate:
		return rt.execUserSetGroupRate(ctx, cmd.OpID, in)
	case userActionResetLimits:
		return rt.execUserResetLimits(ctx, cmd.OpID, in)
	case userActionIssueKey:
		return rt.execUserIssueKey(ctx, cmd.OpID, in)
	default:
		return nil, nil, newCmdError(errCodeInvalidInput, "unsupported user action", false)
	}
}

func (rt *runtime) execUserAdjustBalance(ctx context.Context, opID string, in userActionPayload) (json.RawMessage, json.RawMessage, error) {
	if !allowedBalanceOps[in.Operation] {
		return nil, nil, newCmdError(errCodeInvalidInput, "invalid balance operation", false)
	}
	if in.AmountMicros <= 0 || in.AmountMicros > maxBalanceAdjustMicros {
		return nil, nil, newCmdError(errCodeInvalidInput, "amount_micros out of range", false)
	}
	if len(in.Notes) > 255 {
		return nil, nil, newCmdError(errCodeInvalidInput, "notes too long", false)
	}
	body := map[string]any{
		"balance":   microsToDecimal(in.AmountMicros),
		"operation": in.Operation,
		"notes":     in.Notes,
	}
	var out struct {
		ID      int64        `json:"id"`
		Status  string       `json:"status"`
		Balance *json.Number `json:"balance"`
	}
	path := fmt.Sprintf("/admin/users/%d/balance", in.UserID)
	if err := rt.official.doJSON(ctx, http.MethodPost, path, opID, body, &out); err != nil {
		return nil, nil, err
	}
	res := userActionResult{Action: userActionAdjustBalance, UserID: in.UserID, Status: out.Status}
	if out.Balance != nil {
		if m, err := parseNumberToMicros(*out.Balance); err == nil {
			res.BalanceMicros = &m
		}
	}
	raw, err := marshalJSON(res)
	return raw, raw, err
}

func (rt *runtime) execUserStatus(ctx context.Context, opID string, userID int64, status, action string) (json.RawMessage, json.RawMessage, error) {
	var out struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	path := fmt.Sprintf("/admin/users/%d", userID)
	if err := rt.official.doJSON(ctx, http.MethodPut, path, opID, map[string]string{"status": status}, &out); err != nil {
		return nil, nil, err
	}
	resStatus := out.Status
	if resStatus == "" {
		resStatus = status
	}
	raw, err := marshalJSON(userActionResult{Action: action, UserID: userID, Status: resStatus})
	return raw, raw, err
}

func (rt *runtime) execUserSetGroupRate(ctx context.Context, opID string, in userActionPayload) (json.RawMessage, json.RawMessage, error) {
	if in.GroupID == nil || *in.GroupID <= 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "positive group_id is required", false)
	}
	var rateVal any
	if in.RateMicros != nil {
		if *in.RateMicros < 0 || *in.RateMicros > maxRateMultiplierMicros {
			return nil, nil, newCmdError(errCodeInvalidInput, "invalid rate_micros", false)
		}
		rateVal = microsToDecimal(*in.RateMicros)
	}
	rates := map[string]any{
		strconv.FormatInt(*in.GroupID, 10): rateVal,
	}
	path := fmt.Sprintf("/admin/users/%d", in.UserID)
	if err := rt.official.doJSON(ctx, http.MethodPut, path, opID, map[string]any{"group_rates": rates}, nil); err != nil {
		return nil, nil, err
	}
	raw, err := marshalJSON(userActionResult{
		Action:     userActionSetGroupRate,
		UserID:     in.UserID,
		GroupID:    in.GroupID,
		RateMicros: in.RateMicros,
	})
	return raw, raw, err
}

func (rt *runtime) execUserResetLimits(ctx context.Context, opID string, in userActionPayload) (json.RawMessage, json.RawMessage, error) {
	plat := strings.TrimSpace(in.Platform)
	win := strings.TrimSpace(in.Window)
	if plat == "" || len(plat) > 64 || !allowedQuotaWindows[win] {
		return nil, nil, newCmdError(errCodeInvalidInput, "valid platform and window (daily|weekly|monthly) are required", false)
	}
	body := map[string]string{
		"platform": plat,
		"window":   win,
	}
	path := fmt.Sprintf("/admin/users/%d/platform-quotas/reset", in.UserID)
	if err := rt.official.doJSON(ctx, http.MethodPost, path, opID, body, nil); err != nil {
		return nil, nil, err
	}
	raw, err := marshalJSON(userActionResult{
		Action:   userActionResetLimits,
		UserID:   in.UserID,
		Platform: plat,
		Window:   win,
	})
	return raw, raw, err
}

func (rt *runtime) execUserIssueKey(ctx context.Context, opID string, in userActionPayload) (json.RawMessage, json.RawMessage, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return nil, nil, newCmdError(errCodeInvalidInput, "valid key name is required", false)
	}
	body := map[string]any{
		"name": name,
	}
	if in.GroupID != nil {
		if *in.GroupID <= 0 {
			return nil, nil, newCmdError(errCodeInvalidInput, "invalid group_id", false)
		}
		body["group_id"] = *in.GroupID
	}
	if in.CustomKey != "" {
		ck := strings.TrimSpace(in.CustomKey)
		if len(ck) < 8 || len(ck) > 128 || strings.ContainsAny(ck, " \t\r\n") {
			return nil, nil, newCmdError(errCodeInvalidInput, "invalid custom_key format", false)
		}
		body["custom_key"] = ck
	}
	if in.QuotaMicros != nil {
		if *in.QuotaMicros < 0 {
			return nil, nil, newCmdError(errCodeInvalidInput, "invalid quota_micros", false)
		}
		body["quota"] = microsToDecimal(*in.QuotaMicros)
	}
	if in.ExpiresInDays != nil {
		if *in.ExpiresInDays <= 0 || *in.ExpiresInDays > 3650 {
			return nil, nil, newCmdError(errCodeInvalidInput, "invalid expires_in_days", false)
		}
		body["expires_in_days"] = *in.ExpiresInDays
	}
	for field, val := range map[string]*int64{
		"rate_limit_5h": in.RateLimit5hMicros,
		"rate_limit_1d": in.RateLimit1dMicros,
		"rate_limit_7d": in.RateLimit7dMicros,
	} {
		if val != nil {
			if *val < 0 {
				return nil, nil, newCmdError(errCodeInvalidInput, "invalid "+field, false)
			}
			body[field] = microsToDecimal(*val)
		}
	}

	var out struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Key     string `json:"key"`
		GroupID *int64 `json:"group_id"`
		Status  string `json:"status"`
	}
	path := fmt.Sprintf("/admin/users/%d/api-keys", in.UserID)
	if err := rt.official.doJSON(ctx, http.MethodPost, path, opID, body, &out); err != nil {
		return nil, nil, err
	}
	if out.ID <= 0 || strings.TrimSpace(out.Key) == "" {
		return nil, nil, newCmdError(errCodeInvalidResponse, "official did not return created api key", false)
	}
	prefix, mask := fleetproto.MaskAPIKey(out.Key)
	rt.log.Info("user api key issued", "op_id", opID, "user_id", in.UserID, "key_id", out.ID, "mask", mask)

	// Return plaintext key strictly once in the initial response.
	first := userActionResult{
		Action:  userActionIssueKey,
		UserID:  in.UserID,
		KeyID:   out.ID,
		Name:    out.Name,
		GroupID: out.GroupID,
		Status:  out.Status,
		Prefix:  prefix,
		Mask:    mask,
		APIKey:  out.Key,
	}
	// Cache only redacted metadata for idempotent replays so plaintext is never stored.
	replay := first
	replay.APIKey = ""
	replay.Replayed = true

	firstRaw, err := marshalJSON(first)
	if err != nil {
		return nil, nil, err
	}
	replayRaw, err := marshalJSON(replay)
	if err != nil {
		return nil, nil, err
	}
	return firstRaw, replayRaw, nil
}
