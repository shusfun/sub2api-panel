package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

// ConfigFieldKind classifies whitelisted official Sub2API configuration fields.
type ConfigFieldKind int

const (
	configFieldBool ConfigFieldKind = iota + 1
	configFieldInt64
	configFieldString
	configFieldObject
	configFieldArray
)

type configFieldSpec struct {
	kind    ConfigFieldKind
	subpath string // empty means /api/v1/admin/settings root payload
}

// whitelistedConfigFields is the single Gate-side allowlist of template fields
// aligned with official Sub2API admin settings DTOs.
var whitelistedConfigFields = map[string]configFieldSpec{
	"registration_enabled":       {kind: configFieldBool},
	"email_verify_enabled":       {kind: configFieldBool},
	"password_reset_enabled":     {kind: configFieldBool},
	"invitation_code_enabled":    {kind: configFieldBool},
	"promo_code_enabled":         {kind: configFieldBool},
	"default_proxy":              {kind: configFieldString},
	"tls_fingerprint_enabled":    {kind: configFieldBool},
	"tls_fingerprint_profile_id": {kind: configFieldInt64},
	"panel_rate_limit":           {kind: configFieldObject, subpath: "/panel-rate-limit"},
	"overload_cooldown":          {kind: configFieldObject, subpath: "/overload-cooldown"},
	"rate_limit_429_cooldown":    {kind: configFieldObject, subpath: "/rate-limit-429-cooldown"},
	"stream_timeout":             {kind: configFieldObject, subpath: "/stream-timeout"},
	"error_passthrough_rules":    {kind: configFieldArray, subpath: "/error-passthrough-rules"},
}

// ConfigDrift represents a single mismatch between template desired value and actual site setting.
type ConfigDrift struct {
	Field         string          `json:"field"`
	TemplateValue json.RawMessage `json:"template_value"`
	ActualValue   json.RawMessage `json:"actual_value"`
}

// ConfigCheckPayload is the command payload for site.config_check.
type ConfigCheckPayload struct {
	TemplateID      int64          `json:"template_id,omitempty"`
	TemplateVersion int            `json:"template_version,omitempty"`
	Desired         map[string]any `json:"desired"`
}

// ConfigCheckResult is returned by site.config_check.
type ConfigCheckResult struct {
	TemplateID      int64         `json:"template_id,omitempty"`
	TemplateVersion int           `json:"template_version,omitempty"`
	Matches         bool          `json:"matches"`
	Drift           []ConfigDrift `json:"drift"`
	CheckedAt       int64         `json:"checked_at"`
}

// ConfigApplyPayload is the command payload for site.config_apply.
type ConfigApplyPayload struct {
	TemplateID      int64          `json:"template_id,omitempty"`
	TemplateVersion int            `json:"template_version,omitempty"`
	Desired         map[string]any `json:"desired"`
}

// ConfigApplyResult is returned by site.config_apply.
type ConfigApplyResult struct {
	AppliedFields  []string `json:"applied_fields"`
	SkippedFields  []string `json:"skipped_fields"`
	RolledBack     bool     `json:"rolled_back"`
	RollbackErrors []string `json:"rollback_errors,omitempty"`
	Error          string   `json:"error,omitempty"`
}

// AdminSettingsClient talks strictly to the co-located official Sub2API admin API.
type AdminSettingsClient interface {
	GetSettings(ctx context.Context) (map[string]any, error)
	UpdateSettings(ctx context.Context, patch map[string]any) error
	GetSubSetting(ctx context.Context, subpath string) (any, error)
	UpdateSubSetting(ctx context.Context, subpath string, body any) error
}

// HTTPAdminSettingsClient calls the local official Sub2API instance over loopback.
type HTTPAdminSettingsClient struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// NewHTTPAdminSettingsClient enforces loopback-only access to the local official API.
func NewHTTPAdminSettingsClient(baseURL, apiKey string) (*HTTPAdminSettingsClient, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !fleetproto.IsLoopbackURL(trimmed) {
		return nil, errors.New("local official settings client requires loopback url")
	}
	return &HTTPAdminSettingsClient{
		BaseURL: trimmed,
		APIKey:  strings.TrimSpace(apiKey),
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *HTTPAdminSettingsClient) endpoint(subpath string) string {
	if subpath == "/error-passthrough-rules" {
		return c.BaseURL + "/api/v1/admin/error-passthrough-rules"
	}
	return c.BaseURL + "/api/v1/admin/settings" + subpath
}

func (c *HTTPAdminSettingsClient) doJSON(ctx context.Context, method, fullURL string, in any, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("X-API-Key", c.APIKey)
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("official settings http %d", resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &env); err == nil && env.Code != nil {
		if *env.Code != 0 {
			return fmt.Errorf("official settings rejected code %d", *env.Code)
		}
		return json.Unmarshal(env.Data, out)
	}
	return json.Unmarshal(raw, out)
}

func (c *HTTPAdminSettingsClient) GetSettings(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodGet, c.endpoint(""), nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func (c *HTTPAdminSettingsClient) UpdateSettings(ctx context.Context, patch map[string]any) error {
	return c.doJSON(ctx, http.MethodPut, c.endpoint(""), patch, nil)
}

func (c *HTTPAdminSettingsClient) GetSubSetting(ctx context.Context, subpath string) (any, error) {
	var out any
	if err := c.doJSON(ctx, http.MethodGet, c.endpoint(subpath), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *HTTPAdminSettingsClient) UpdateSubSetting(ctx context.Context, subpath string, body any) error {
	return c.doJSON(ctx, http.MethodPut, c.endpoint(subpath), body, nil)
}

// ValidateConfigWhitelist ensures every field in cfg is whitelisted and well-typed.
func ValidateConfigWhitelist(cfg map[string]any) error {
	if len(cfg) == 0 {
		return errors.New("config desired map is empty")
	}
	for k, v := range cfg {
		spec, ok := whitelistedConfigFields[k]
		if !ok {
			return fmt.Errorf("disallowed config field %q", k)
		}
		if err := validateFieldValue(k, spec.kind, v); err != nil {
			return err
		}
	}
	return nil
}

func validateFieldValue(field string, kind ConfigFieldKind, v any) error {
	if v == nil {
		return fmt.Errorf("config field %q must not be null", field)
	}
	switch kind {
	case configFieldBool:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("config field %q must be boolean", field)
		}
	case configFieldInt64:
		n, ok := toInt64Exact(v)
		if !ok || n < 0 {
			return fmt.Errorf("config field %q must be non-negative integer", field)
		}
	case configFieldString:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("config field %q must be string", field)
		}
		if strings.ContainsAny(s, "\r\n\t\x00") {
			return fmt.Errorf("config field %q contains control characters", field)
		}
		if field == "default_proxy" && s != "" {
			u, err := url.Parse(s)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h") {
				return errors.New("default_proxy must be empty or a valid http/https/socks5 url")
			}
		}
	case configFieldObject:
		if _, ok := v.(map[string]any); !ok {
			return fmt.Errorf("config field %q must be object", field)
		}
	case configFieldArray:
		if _, ok := v.([]any); !ok {
			return fmt.Errorf("config field %q must be array", field)
		}
	}
	return nil
}

func toInt64Exact(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int64:
		return x, true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x || x < float64(math.MinInt64) || x > float64(math.MaxInt64) {
			return 0, false
		}
		return int64(x), true
	default:
		return 0, false
	}
}

func readCurrentFields(ctx context.Context, client AdminSettingsClient, fields []string) (map[string]any, error) {
	needRoot := false
	subFields := make([]string, 0)
	for _, f := range fields {
		spec := whitelistedConfigFields[f]
		if spec.subpath == "" {
			needRoot = true
		} else {
			subFields = append(subFields, f)
		}
	}
	actual := make(map[string]any, len(fields))
	if needRoot {
		root, err := client.GetSettings(ctx)
		if err != nil {
			return nil, fmt.Errorf("read official settings: %w", err)
		}
		for _, f := range fields {
			if whitelistedConfigFields[f].subpath == "" {
				if val, exists := root[f]; exists {
					actual[f] = val
				} else {
					actual[f] = nil
				}
			}
		}
	}
	for _, f := range subFields {
		spec := whitelistedConfigFields[f]
		val, err := client.GetSubSetting(ctx, spec.subpath)
		if err != nil {
			return nil, fmt.Errorf("read official setting %s: %w", f, err)
		}
		actual[f] = val
	}
	return actual, nil
}

func canonicalEqual(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return bytes.Equal(ja, jb)
}

func mustRaw(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage(`null`)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return b
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Small allowlist (<= 13 fields): simple insertion sort avoids extra import.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func newConfigCheckExecutor(client AdminSettingsClient) gate.ExecutorFunc {
	return func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		if client == nil {
			return nil, newCmdError(errCodeCapabilityUnavailable, "local official settings client is not configured", false)
		}
		var payload ConfigCheckPayload
		if err := strictUnmarshal(cmd.Payload, &payload); err != nil {
			return nil, fmt.Errorf("invalid config_check payload: %w", err)
		}
		if err := ValidateConfigWhitelist(payload.Desired); err != nil {
			return nil, err
		}
		fields := sortedKeys(payload.Desired)
		actual, err := readCurrentFields(ctx, client, fields)
		if err != nil {
			return nil, err
		}
		drift := make([]ConfigDrift, 0)
		for _, f := range fields {
			want := payload.Desired[f]
			got := actual[f]
			if !canonicalEqual(got, want) {
				drift = append(drift, ConfigDrift{
					Field:         f,
					TemplateValue: mustRaw(want),
					ActualValue:   mustRaw(got),
				})
			}
		}
		res := ConfigCheckResult{
			TemplateID:      payload.TemplateID,
			TemplateVersion: payload.TemplateVersion,
			Matches:         len(drift) == 0,
			Drift:           drift,
			CheckedAt:       time.Now().Unix(),
		}
		return json.Marshal(res)
	}
}

type appliedUndo struct {
	subpath string
	prev    map[string]any // used when subpath == ""
	prevVal any            // used when subpath != ""
	field   string
}

func newConfigApplyExecutor(client AdminSettingsClient) gate.ExecutorFunc {
	return func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		if client == nil {
			return nil, newCmdError(errCodeCapabilityUnavailable, "local official settings client is not configured", false)
		}
		var payload ConfigApplyPayload
		if err := strictUnmarshal(cmd.Payload, &payload); err != nil {
			return nil, fmt.Errorf("invalid config_apply payload: %w", err)
		}
		if err := ValidateConfigWhitelist(payload.Desired); err != nil {
			return nil, err
		}
		fields := sortedKeys(payload.Desired)
		before, err := readCurrentFields(ctx, client, fields)
		if err != nil {
			return nil, err
		}

		rootPatch := map[string]any{}
		rootRollback := map[string]any{}
		rootFields := make([]string, 0)
		subTargets := make([]string, 0)
		skipped := make([]string, 0)

		for _, f := range fields {
			want := payload.Desired[f]
			got := before[f]
			if canonicalEqual(got, want) {
				skipped = append(skipped, f)
				continue
			}
			if whitelistedConfigFields[f].subpath == "" {
				rootPatch[f] = want
				rootRollback[f] = got
				rootFields = append(rootFields, f)
			} else {
				subTargets = append(subTargets, f)
			}
		}

		var undoStack []appliedUndo
		var applied []string
		var applyErr error

		if len(rootPatch) > 0 {
			if err := client.UpdateSettings(ctx, rootPatch); err != nil {
				applyErr = fmt.Errorf("apply root settings: %w", err)
			} else {
				applied = append(applied, rootFields...)
				undoStack = append(undoStack, appliedUndo{subpath: "", prev: rootRollback})
			}
		}

		if applyErr == nil {
			for _, f := range subTargets {
				spec := whitelistedConfigFields[f]
				if err := client.UpdateSubSetting(ctx, spec.subpath, payload.Desired[f]); err != nil {
					applyErr = fmt.Errorf("apply %s: %w", f, err)
					break
				}
				applied = append(applied, f)
				undoStack = append(undoStack, appliedUndo{
					subpath: spec.subpath,
					prevVal: before[f],
					field:   f,
				})
			}
		}

		if applyErr != nil {
			res := ConfigApplyResult{
				AppliedFields: applied,
				SkippedFields: skipped,
				Error:         applyErr.Error(),
			}
			if len(undoStack) > 0 {
				rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
				defer rbCancel()
				var rbErrs []string
				for i := len(undoStack) - 1; i >= 0; i-- {
					step := undoStack[i]
					if step.subpath == "" {
						if err := client.UpdateSettings(rbCtx, step.prev); err != nil {
							rbErrs = append(rbErrs, "rollback root settings: "+err.Error())
						}
					} else {
						if err := client.UpdateSubSetting(rbCtx, step.subpath, step.prevVal); err != nil {
							rbErrs = append(rbErrs, "rollback "+step.field+": "+err.Error())
						}
					}
				}
				res.RolledBack = len(rbErrs) == 0
				res.RollbackErrors = rbErrs
			}
			raw, _ := json.Marshal(res)
			return raw, applyErr
		}

		return json.Marshal(ConfigApplyResult{
			AppliedFields: applied,
			SkippedFields: skipped,
			RolledBack:    false,
		})
	}
}

func strictUnmarshal(raw json.RawMessage, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("trailing json data")
	}
	return nil
}
