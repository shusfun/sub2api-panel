package exec

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

const (
	accountActionCreate     = "create"
	accountActionUpdate     = "update"
	accountActionEnable     = "enable"
	accountActionDisable    = "disable"
	accountActionDelete     = "delete"
	accountActionTest       = "test"
	accountActionSyncModels = "sync_models"

	maxRateMultiplierMicros int64 = 1_000 * fleetproto.MicroScale
)

var allowedAccountTypes = map[string]bool{
	"oauth":           true,
	"setup-token":     true,
	"apikey":          true,
	"upstream":        true,
	"bedrock":         true,
	"service_account": true,
}

var allowedAccountStatuses = map[string]bool{
	"active":   true,
	"inactive": true,
	"error":    true,
}

type accountActionPayload struct {
	Action    string             `json:"action"`
	AccountID int64              `json:"account_id,omitempty"`
	ModelID   string             `json:"model_id,omitempty"`
	Patch     *accountPatchInput `json:"patch,omitempty"`
}

type accountPatchInput struct {
	Name                 *string        `json:"name,omitempty"`
	Notes                *string        `json:"notes,omitempty"`
	Platform             *string        `json:"platform,omitempty"`
	Type                 *string        `json:"type,omitempty"`
	Credentials          map[string]any `json:"credentials,omitempty"`
	Extra                map[string]any `json:"extra,omitempty"`
	ProxyID              *int64         `json:"proxy_id,omitempty"`
	Concurrency          *int           `json:"concurrency,omitempty"`
	Priority             *int           `json:"priority,omitempty"`
	RateMultiplierMicros *int64         `json:"rate_multiplier_micros,omitempty"`
	LoadFactor           *int           `json:"load_factor,omitempty"`
	Status               *string        `json:"status,omitempty"`
	GroupIDs             *[]int64       `json:"group_ids,omitempty"`
	ExpiresAt            *int64         `json:"expires_at,omitempty"`
	AutoPauseOnExpired   *bool          `json:"auto_pause_on_expired,omitempty"`
	ProbeEnabled         *bool          `json:"upstream_billing_probe_enabled,omitempty"`
	GroupSyncEnabled     *bool          `json:"upstream_billing_group_sync_enabled,omitempty"`
	RateSyncEnabled      *bool          `json:"upstream_billing_rate_sync_enabled,omitempty"`
}

type officialAccountWire struct {
	ID             int64        `json:"id"`
	Name           string       `json:"name"`
	Platform       string       `json:"platform"`
	Type           string       `json:"type"`
	Status         string       `json:"status"`
	Schedulable    bool         `json:"schedulable"`
	Priority       int          `json:"priority"`
	Concurrency    int          `json:"concurrency"`
	RateMultiplier *json.Number `json:"rate_multiplier,omitempty"`
}

type accountActionResult struct {
	Action               string   `json:"action"`
	AccountID            int64    `json:"account_id"`
	Name                 string   `json:"name,omitempty"`
	Platform             string   `json:"platform,omitempty"`
	Type                 string   `json:"type,omitempty"`
	Status               string   `json:"status,omitempty"`
	Schedulable          *bool    `json:"schedulable,omitempty"`
	Priority             *int     `json:"priority,omitempty"`
	Concurrency          *int     `json:"concurrency,omitempty"`
	RateMultiplierMicros *int64   `json:"rate_multiplier_micros,omitempty"`
	Deleted              bool     `json:"deleted,omitempty"`
	Passed               *bool    `json:"passed,omitempty"`
	ElapsedMS            *int64   `json:"elapsed_ms,omitempty"`
	Models               []string `json:"models,omitempty"`
}

func (rt *runtime) handleAccountAction(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, json.RawMessage, error) {
	var in accountActionPayload
	if err := decodeStrict(cmd.Payload, &in); err != nil {
		return nil, nil, err
	}
	switch in.Action {
	case accountActionCreate:
		return rt.execAccountCreate(ctx, cmd.OpID, in.Patch)
	case accountActionUpdate:
		return rt.execAccountUpdate(ctx, cmd.OpID, in.AccountID, in.Patch)
	case accountActionEnable:
		return rt.execAccountSchedulable(ctx, cmd.OpID, in.AccountID, true)
	case accountActionDisable:
		return rt.execAccountSchedulable(ctx, cmd.OpID, in.AccountID, false)
	case accountActionDelete:
		return rt.execAccountDelete(ctx, cmd.OpID, in.AccountID)
	case accountActionTest:
		return rt.execAccountTest(ctx, cmd.OpID, in.AccountID, in.ModelID)
	case accountActionSyncModels:
		return rt.execAccountSyncModels(ctx, cmd.OpID, in.AccountID)
	default:
		return nil, nil, newCmdError(errCodeInvalidInput, "unsupported account action", false)
	}
}

func (rt *runtime) execAccountCreate(ctx context.Context, opID string, p *accountPatchInput) (json.RawMessage, json.RawMessage, error) {
	if p == nil || p.Name == nil || strings.TrimSpace(*p.Name) == "" ||
		p.Platform == nil || strings.TrimSpace(*p.Platform) == "" ||
		p.Type == nil || !allowedAccountTypes[strings.TrimSpace(*p.Type)] ||
		len(p.Credentials) == 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "create requires name, platform, valid type, and credentials", false)
	}
	body, err := buildAccountBody(p, true)
	if err != nil {
		return nil, nil, err
	}
	var out officialAccountWire
	if err := rt.official.doJSON(ctx, http.MethodPost, "/admin/accounts", opID, body, &out); err != nil {
		return nil, nil, err
	}
	raw, err := marshalJSON(projectAccountResult(accountActionCreate, out))
	return raw, raw, err
}

func (rt *runtime) execAccountUpdate(ctx context.Context, opID string, accountID int64, p *accountPatchInput) (json.RawMessage, json.RawMessage, error) {
	if accountID <= 0 || p == nil {
		return nil, nil, newCmdError(errCodeInvalidInput, "update requires positive account_id and patch", false)
	}
	body, err := buildAccountBody(p, false)
	if err != nil {
		return nil, nil, err
	}
	if len(body) == 0 && len(p.Credentials) == 0 && p.Extra == nil {
		return nil, nil, newCmdError(errCodeInvalidInput, "patch must contain at least one field", false)
	}
	path := fmt.Sprintf("/admin/accounts/%d", accountID)
	if len(p.Credentials) > 0 || p.Extra != nil {
		var current struct {
			ID          int64                      `json:"id"`
			Credentials map[string]json.RawMessage `json:"credentials"`
			Extra       map[string]json.RawMessage `json:"extra"`
		}
		if err := rt.official.doJSON(ctx, http.MethodGet, path, "", nil, &current); err != nil {
			return nil, nil, err
		}
		if current.ID != accountID {
			return nil, nil, newCmdError(errCodeInvalidResponse, "official returned mismatched account id", false)
		}
		if len(p.Credentials) > 0 {
			body["credentials"] = mergeCredentials(current.Credentials, p.Credentials)
		}
		if p.Extra != nil {
			merged := make(map[string]any, len(current.Extra)+len(p.Extra))
			for k, v := range current.Extra {
				merged[k] = v
			}
			for k, v := range p.Extra {
				if v == nil {
					delete(merged, k)
				} else {
					merged[k] = v
				}
			}
			body["extra"] = merged
		}
	}
	var out officialAccountWire
	if err := rt.official.doJSON(ctx, http.MethodPut, path, opID, body, &out); err != nil {
		return nil, nil, err
	}
	raw, err := marshalJSON(projectAccountResult(accountActionUpdate, out))
	return raw, raw, err
}

func (rt *runtime) execAccountSchedulable(ctx context.Context, opID string, accountID int64, on bool) (json.RawMessage, json.RawMessage, error) {
	if accountID <= 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "positive account_id is required", false)
	}
	action := accountActionDisable
	if on {
		action = accountActionEnable
	}
	path := fmt.Sprintf("/admin/accounts/%d/schedulable", accountID)
	var out officialAccountWire
	if err := rt.official.doJSON(ctx, http.MethodPost, path, opID, map[string]bool{"schedulable": on}, &out); err != nil {
		return nil, nil, err
	}
	if out.ID == 0 {
		out.ID = accountID
		out.Schedulable = on
	}
	raw, err := marshalJSON(projectAccountResult(action, out))
	return raw, raw, err
}

func (rt *runtime) execAccountDelete(ctx context.Context, opID string, accountID int64) (json.RawMessage, json.RawMessage, error) {
	if accountID <= 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "positive account_id is required", false)
	}
	path := fmt.Sprintf("/admin/accounts/%d", accountID)
	if err := rt.official.doJSON(ctx, http.MethodDelete, path, opID, nil, nil); err != nil {
		return nil, nil, err
	}
	raw, err := marshalJSON(accountActionResult{Action: accountActionDelete, AccountID: accountID, Deleted: true})
	return raw, raw, err
}

func (rt *runtime) execAccountTest(ctx context.Context, opID string, accountID int64, modelID string) (json.RawMessage, json.RawMessage, error) {
	if accountID <= 0 || len(modelID) > 128 {
		return nil, nil, newCmdError(errCodeInvalidInput, "invalid account_id or model_id", false)
	}
	body := map[string]string{}
	if strings.TrimSpace(modelID) != "" {
		body["model_id"] = strings.TrimSpace(modelID)
	}
	start := rt.now()
	resp, err := rt.official.withTimeout(70*time.Second).open(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/test", accountID), opID, body)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		rt.log.Warn("account test returned error status",
			"account_id", accountID,
			"op_id", opID,
			"status", resp.StatusCode,
		)
		return nil, nil, mapOfficialStatus(resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return nil, nil, newCmdError(errCodeInvalidResponse, "expected event-stream from account test", false)
	}

	passed := false
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 2048), 256<<10)
	for scanner.Scan() {
		line := scanner.Text()
		frame, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		var evt struct {
			Type    string `json:"type"`
			Success bool   `json:"success"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(frame)), &evt) == nil {
			if evt.Type == "test_complete" {
				passed = evt.Success
				break
			}
			if evt.Type == "error" {
				passed = false
				break
			}
		}
	}
	if err := scanner.Err(); err != nil {
		rt.log.Warn("account test sse read error",
			"account_id", accountID,
			"op_id", opID,
			"error", gate.RedactSecret(err.Error(), rt.official.adminKey),
		)
	}
	elapsed := rt.now().Sub(start).Milliseconds()
	raw, err := marshalJSON(accountActionResult{
		Action:    accountActionTest,
		AccountID: accountID,
		Passed:    &passed,
		ElapsedMS: &elapsed,
	})
	return raw, raw, err
}

func (rt *runtime) execAccountSyncModels(ctx context.Context, opID string, accountID int64) (json.RawMessage, json.RawMessage, error) {
	if accountID <= 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "positive account_id is required", false)
	}
	path := fmt.Sprintf("/admin/accounts/%d/models/sync-upstream", accountID)
	var out struct {
		Models []string `json:"models"`
	}
	if err := rt.official.doJSON(ctx, http.MethodPost, path, opID, map[string]any{}, &out); err != nil {
		return nil, nil, err
	}
	if out.Models == nil {
		out.Models = []string{}
	}
	raw, err := marshalJSON(accountActionResult{
		Action:    accountActionSyncModels,
		AccountID: accountID,
		Models:    out.Models,
	})
	return raw, raw, err
}

func buildAccountBody(p *accountPatchInput, isCreate bool) (map[string]any, error) {
	body := make(map[string]any)
	if p.Name != nil {
		name := strings.TrimSpace(*p.Name)
		if name == "" || len(name) > 120 {
			return nil, newCmdError(errCodeInvalidInput, "invalid account name", false)
		}
		body["name"] = name
	}
	if p.Notes != nil {
		if len(*p.Notes) > 2000 {
			return nil, newCmdError(errCodeInvalidInput, "notes too long", false)
		}
		body["notes"] = *p.Notes
	}
	if p.Platform != nil && isCreate {
		plat := strings.TrimSpace(*p.Platform)
		if plat == "" || len(plat) > 64 {
			return nil, newCmdError(errCodeInvalidInput, "invalid platform", false)
		}
		body["platform"] = plat
	}
	if p.Type != nil {
		typ := strings.TrimSpace(*p.Type)
		if !allowedAccountTypes[typ] {
			return nil, newCmdError(errCodeInvalidInput, "invalid account type", false)
		}
		body["type"] = typ
	}
	if p.Status != nil && !isCreate {
		st := strings.TrimSpace(*p.Status)
		if !allowedAccountStatuses[st] {
			return nil, newCmdError(errCodeInvalidInput, "invalid account status", false)
		}
		body["status"] = st
	}
	if p.ProxyID != nil {
		if *p.ProxyID < 0 {
			return nil, newCmdError(errCodeInvalidInput, "invalid proxy_id", false)
		}
		body["proxy_id"] = *p.ProxyID
	}
	if p.Concurrency != nil {
		if *p.Concurrency < 0 || *p.Concurrency > 100_000 {
			return nil, newCmdError(errCodeInvalidInput, "invalid concurrency", false)
		}
		body["concurrency"] = *p.Concurrency
	}
	if p.Priority != nil {
		if *p.Priority < -1000 || *p.Priority > 100_000 {
			return nil, newCmdError(errCodeInvalidInput, "invalid priority", false)
		}
		body["priority"] = *p.Priority
	}
	if p.RateMultiplierMicros != nil {
		if *p.RateMultiplierMicros < 0 || *p.RateMultiplierMicros > maxRateMultiplierMicros {
			return nil, newCmdError(errCodeInvalidInput, "invalid rate_multiplier_micros", false)
		}
		body["rate_multiplier"] = microsToDecimal(*p.RateMultiplierMicros)
	}
	if p.LoadFactor != nil {
		if *p.LoadFactor < 0 || *p.LoadFactor > 10_000 {
			return nil, newCmdError(errCodeInvalidInput, "invalid load_factor", false)
		}
		body["load_factor"] = *p.LoadFactor
	}
	if p.GroupIDs != nil {
		if len(*p.GroupIDs) > 100 {
			return nil, newCmdError(errCodeInvalidInput, "too many group_ids", false)
		}
		for _, gid := range *p.GroupIDs {
			if gid <= 0 {
				return nil, newCmdError(errCodeInvalidInput, "invalid group_id", false)
			}
		}
		body["group_ids"] = *p.GroupIDs
	}
	if p.ExpiresAt != nil {
		body["expires_at"] = *p.ExpiresAt
	}
	if p.AutoPauseOnExpired != nil {
		body["auto_pause_on_expired"] = *p.AutoPauseOnExpired
	}
	if p.ProbeEnabled != nil {
		body["upstream_billing_probe_enabled"] = *p.ProbeEnabled
	}
	if p.GroupSyncEnabled != nil {
		body["upstream_billing_group_sync_enabled"] = *p.GroupSyncEnabled
	}
	if p.RateSyncEnabled != nil && !isCreate {
		body["upstream_billing_rate_sync_enabled"] = *p.RateSyncEnabled
	}
	if isCreate && len(p.Credentials) > 0 {
		body["credentials"] = p.Credentials
	}
	if isCreate && len(p.Extra) > 0 {
		body["extra"] = p.Extra
	}
	return body, nil
}

func mergeCredentials(current map[string]json.RawMessage, patch map[string]any) map[string]any {
	secretKeys := map[string]bool{
		"api_key": true, "secret_access_key": true, "session_token": true,
		"service_account_json": true, "refresh_token": true, "access_token": true,
	}
	merged := make(map[string]any, len(current)+len(patch))
	for k, v := range current {
		merged[k] = v
	}
	for k, v := range patch {
		if secretKeys[k] {
			if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
				continue
			}
		}
		merged[k] = v
	}
	return merged
}

func projectAccountResult(action string, out officialAccountWire) accountActionResult {
	sched := out.Schedulable
	prio := out.Priority
	conc := out.Concurrency
	res := accountActionResult{
		Action:      action,
		AccountID:   out.ID,
		Name:        out.Name,
		Platform:    out.Platform,
		Type:        out.Type,
		Status:      out.Status,
		Schedulable: &sched,
		Priority:    &prio,
		Concurrency: &conc,
	}
	if out.RateMultiplier != nil {
		if micros, err := parseNumberToMicros(*out.RateMultiplier); err == nil {
			res.RateMultiplierMicros = &micros
		}
	}
	return res
}

type accountProbeSyncPayload struct {
	AccountID      int64 `json:"account_id"`
	EnableRateSync *bool `json:"enable_rate_sync,omitempty"`
}

type accountProbeSyncResult struct {
	AccountID            int64  `json:"account_id"`
	ProbeStatus          string `json:"probe_status"`
	UpstreamRateMicros   *int64 `json:"upstream_rate_micros,omitempty"`
	EffectiveRateMicros  *int64 `json:"effective_rate_micros,omitempty"`
	SyncedRateMicros     *int64 `json:"synced_rate_micros,omitempty"`
	HTTPStatus           int    `json:"http_status,omitempty"`
	RateSyncEnabledInput *bool  `json:"rate_sync_enabled,omitempty"`
}

func (rt *runtime) handleAccountProbeSync(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, json.RawMessage, error) {
	var in accountProbeSyncPayload
	if err := decodeStrict(cmd.Payload, &in); err != nil {
		return nil, nil, err
	}
	if in.AccountID <= 0 {
		return nil, nil, newCmdError(errCodeInvalidInput, "positive account_id is required", false)
	}
	if in.EnableRateSync != nil {
		updPath := fmt.Sprintf("/admin/accounts/%d", in.AccountID)
		updBody := map[string]bool{"upstream_billing_rate_sync_enabled": *in.EnableRateSync}
		if err := rt.official.doJSON(ctx, http.MethodPut, updPath, cmd.OpID+":sync-flag", updBody, nil); err != nil {
			return nil, nil, err
		}
	}
	var out struct {
		AccountID int64 `json:"account_id"`
		Snapshot  *struct {
			Status               string         `json:"status"`
			HTTPStatus           int            `json:"http_status"`
			SyncedRateMultiplier *json.Number   `json:"synced_rate_multiplier"`
			Data                 map[string]any `json:"data"`
		} `json:"snapshot"`
	}
	path := fmt.Sprintf("/admin/accounts/%d/upstream-billing-probe", in.AccountID)
	if err := rt.official.doJSON(ctx, http.MethodPost, path, cmd.OpID, map[string]any{}, &out); err != nil {
		return nil, nil, err
	}
	res := accountProbeSyncResult{
		AccountID:            in.AccountID,
		ProbeStatus:          "unknown",
		RateSyncEnabledInput: in.EnableRateSync,
	}
	if out.Snapshot != nil {
		res.ProbeStatus = out.Snapshot.Status
		res.HTTPStatus = out.Snapshot.HTTPStatus
		if out.Snapshot.SyncedRateMultiplier != nil {
			if m, err := parseNumberToMicros(*out.Snapshot.SyncedRateMultiplier); err == nil {
				res.SyncedRateMicros = &m
			}
		}
		res.UpstreamRateMicros = extractMicrosFromAny(out.Snapshot.Data["resolved_rate_multiplier"])
		res.EffectiveRateMicros = extractMicrosFromAny(out.Snapshot.Data["effective_rate_multiplier"])
	}
	raw, err := marshalJSON(res)
	return raw, raw, err
}

func extractMicrosFromAny(v any) *int64 {
	if v == nil {
		return nil
	}
	var num json.Number
	switch x := v.(type) {
	case json.Number:
		num = x
	case float64:
		if m, err := fleetproto.FloatToMicros(x); err == nil {
			return &m
		}
		return nil
	default:
		return nil
	}
	m, err := parseNumberToMicros(num)
	if err != nil {
		return nil
	}
	return &m
}
