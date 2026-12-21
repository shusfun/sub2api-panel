// Package sitecall executes allowlisted local Sub2API admin API calls on behalf
// of signed center "site.query" and "site.mutate" commands. Arbitrary paths are
// rejected, path parameters are strictly validated, query/body fields are filtered
// against per-endpoint allowlists, responses are strictly size-bounded, and raw
// upstream errors are logged locally only and mapped to controlled error codes.
package sitecall

import "encoding/json"

// Controlled error codes returned to the center. Raw upstream error bodies,
// URLs, and credentials must never be placed in Error values.
const (
	ErrCodeUnknownEndpoint  = "sitecall_unknown_endpoint"
	ErrCodeKindMismatch     = "sitecall_kind_mismatch"
	ErrCodeInvalidParams    = "sitecall_invalid_params"
	ErrCodeInvalidPathParam = "sitecall_invalid_path_param"
	ErrCodeInvalidBody      = "sitecall_invalid_body"
	ErrCodeConfigInvalid    = "sitecall_config_invalid"
	ErrCodeAdminKeyMissing  = "sitecall_admin_key_missing"
	ErrCodeResponseTooLarge = "sitecall_response_too_large"
	ErrCodeInvalidResponse  = "sitecall_invalid_response"

	ErrCodeSiteStepUpRequired     = "site_step_up_required"
	ErrCodeChannelMonitorDisabled = "channel_monitor_disabled"

	ErrCodeBadRequest        = "upstream_bad_request"
	ErrCodeUnauthorized      = "upstream_unauthorized"
	ErrCodeForbidden         = "upstream_forbidden"
	ErrCodeNotFound          = "upstream_not_found"
	ErrCodeConflict          = "upstream_conflict"
	ErrCodeRateLimited       = "upstream_rate_limited"
	ErrCodeTimeout           = "upstream_timeout"
	ErrCodeUnavailable       = "upstream_unavailable"
	ErrCodeUpstreamErr       = "upstream_error"
	ErrCodeStageUnavailable  = "plugin_stage_unavailable"
	ErrCodeStageHashMismatch = "plugin_stage_hash_mismatch"
)

// Error carries only a controlled error code so worker error reporting cannot
// accidentally forward raw upstream response bodies, URLs, or secrets to center.
type Error struct {
	Code string
}

func (e *Error) Error() string {
	return e.Code
}

func newErr(code string) *Error {
	return &Error{Code: code}
}

// isOfficialStepUpMachineForbidden reports whether an official HTTP 403 error
// body matches one of the machine-credential rejections emitted by official
// Sub2API middleware.MachineCredentialReason (backend/internal/server/middleware/step_up.go):
//   - STEP_UP_ADMIN_API_KEY_FORBIDDEN
//   - STEP_UP_MCP_OAUTH_FORBIDDEN
//   - STEP_UP_MACHINE_CREDENTIAL_FORBIDDEN
func isOfficialStepUpMachineForbidden(status int, body []byte) bool {
	if status != 403 || len(body) == 0 {
		return false
	}
	// Middleware rejections send a string code; PUT /admin/settings sends
	// response.ErrorWithDetails with a numeric code and the reason field.
	var env struct {
		Code   any    `json:"code"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return false
	}
	reason, _ := env.Code.(string)
	if reason == "" {
		reason = env.Reason
	}
	switch reason {
	case "STEP_UP_ADMIN_API_KEY_FORBIDDEN",
		"STEP_UP_MCP_OAUTH_FORBIDDEN",
		"STEP_UP_MACHINE_CREDENTIAL_FORBIDDEN":
		return true
	default:
		return false
	}
}

func isOfficialChannelMonitorDisabled(status int, body []byte) bool {
	if status != 403 || len(body) == 0 {
		return false
	}
	var env struct {
		Code   any    `json:"code"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return false
	}
	reason, _ := env.Code.(string)
	if reason == "" {
		reason = env.Reason
	}
	return reason == "CHANNEL_MONITOR_DISABLED"
}

func mapUpstreamError(status int, body []byte) string {
	if isOfficialStepUpMachineForbidden(status, body) {
		return ErrCodeSiteStepUpRequired
	}
	if isOfficialChannelMonitorDisabled(status, body) {
		return ErrCodeChannelMonitorDisabled
	}
	return mapHTTPStatus(status)
}

func mapHTTPStatus(status int) string {
	switch status {
	case 400, 422:
		return ErrCodeBadRequest
	case 401:
		return ErrCodeUnauthorized
	case 403:
		return ErrCodeForbidden
	case 404:
		return ErrCodeNotFound
	case 409:
		return ErrCodeConflict
	case 429:
		return ErrCodeRateLimited
	case 408, 504:
		return ErrCodeTimeout
	case 502, 503:
		return ErrCodeUnavailable
	default:
		return ErrCodeUpstreamErr
	}
}
