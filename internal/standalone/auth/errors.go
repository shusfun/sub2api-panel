package auth

import (
	"net/http"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone/official"
)

// reasonMap translates structured official Sub2API error reason codes into the
// whitelisted contract error codes defined in sb2-contract.md.
// Unknown reasons fall back strictly by HTTP status class (4xx -> invalid_request,
// 5xx/other -> official_unavailable) without ever leaking raw upstream messages.
var reasonMap = map[string]struct {
	status int
	code   string
}{
	// Credentials & account state
	"INVALID_CREDENTIALS":    {http.StatusUnauthorized, "invalid_credentials"},
	"USER_NOT_ACTIVE":        {http.StatusForbidden, "account_disabled"},
	"ACCOUNT_DISABLED":       {http.StatusForbidden, "account_disabled"},
	"INVALID_USER":           {http.StatusUnauthorized, "invalid_credentials"},
	"BACKEND_MODE_ADMIN_ONLY": {http.StatusForbidden, "account_disabled"},
	"EMAIL_NOT_VERIFIED":     {http.StatusForbidden, "email_not_verified"},
	"EMAIL_VERIFY_REQUIRED":  {http.StatusForbidden, "email_not_verified"},

	// Captcha
	"CAPTCHA_REQUIRED":          {http.StatusBadRequest, "captcha_required"},
	"CAPTCHA_INVALID":           {http.StatusBadRequest, "captcha_invalid"},
	"CAPTCHA_FAILED":            {http.StatusBadRequest, "captcha_invalid"},
	"CAPTCHA_PROVIDER_CONFLICT": {http.StatusBadRequest, "captcha_invalid"},
	"TURNSTILE_REQUIRED":        {http.StatusBadRequest, "captcha_required"},
	"TURNSTILE_INVALID":         {http.StatusBadRequest, "captcha_invalid"},
	"TURNSTILE_FAILED":          {http.StatusBadRequest, "captcha_invalid"},

	// TOTP & challenge tokens
	"INVALID_TOTP_CODE":       {http.StatusUnauthorized, "totp_invalid"},
	"TOTP_INVALID":            {http.StatusUnauthorized, "totp_invalid"},
	"INVALID_2FA_SESSION":     {http.StatusUnauthorized, "challenge_expired"},
	"INVALID_TOKEN":           {http.StatusUnauthorized, "challenge_expired"},
	"TOKEN_EXPIRED":           {http.StatusUnauthorized, "challenge_expired"},
	"ACCESS_TOKEN_EXPIRED":    {http.StatusUnauthorized, "sign_in_required"},
	"TOKEN_REVOKED":           {http.StatusUnauthorized, "sign_in_required"},
	"TOKEN_TOO_LARGE":         {http.StatusUnauthorized, "challenge_expired"},
	"REFRESH_TOKEN_INVALID":   {http.StatusUnauthorized, "sign_in_required"},
	"REFRESH_TOKEN_EXPIRED":   {http.StatusUnauthorized, "sign_in_required"},
	"REFRESH_TOKEN_REUSED":    {http.StatusUnauthorized, "sign_in_required"},

	// Registration & verification
	"REGISTRATION_DISABLED":           {http.StatusForbidden, "registration_disabled"},
	"EMAIL_EXISTS":                    {http.StatusConflict, "email_taken"},
	"EMAIL_RESERVED":                  {http.StatusConflict, "email_taken"},
	"EMAIL_SUFFIX_NOT_ALLOWED":        {http.StatusBadRequest, "invalid_request"},
	"EMAIL_DOMAIN_REGISTRATION_LIMIT": {http.StatusTooManyRequests, "rate_limited"},
	"INVALID_VERIFY_CODE":             {http.StatusBadRequest, "verify_code_invalid"},
	"VERIFY_CODE_TOO_FREQUENT":        {http.StatusTooManyRequests, "rate_limited"},
	"VERIFY_CODE_MAX_ATTEMPTS":        {http.StatusTooManyRequests, "rate_limited"},
	"INVITATION_CODE_REQUIRED":        {http.StatusBadRequest, "invitation_code_invalid"},
	"INVITATION_CODE_INVALID":         {http.StatusBadRequest, "invitation_code_invalid"},
	"OAUTH_INVITATION_REQUIRED":       {http.StatusBadRequest, "invitation_code_invalid"},
	"PROMO_CODE_INVALID":              {http.StatusBadRequest, "promo_code_invalid"},
	"INVALID_PROMO_CODE":              {http.StatusBadRequest, "promo_code_invalid"},

	// Password reset
	"PASSWORD_RESET_DISABLED": {http.StatusForbidden, "password_reset_disabled"},
	"INVALID_RESET_TOKEN":     {http.StatusBadRequest, "reset_token_invalid"},
	"RESET_TOKEN_EXPIRED":     {http.StatusBadRequest, "reset_token_invalid"},
	"EMAIL_NOT_CONFIGURED":    {http.StatusServiceUnavailable, "official_unavailable"},

	// Passkey
	"PASSKEYS_DISABLED": {http.StatusNotFound, "passkey_disabled"},
	"PASSKEY_DISABLED":  {http.StatusNotFound, "passkey_disabled"},
	"PASSKEY_FAILED":    {http.StatusUnauthorized, "passkey_failed"},

	// OAuth
	"OAUTH_DISABLED":                     {http.StatusNotFound, "oauth_disabled"},
	"OAUTH_STATE_GEN_FAILED":             {http.StatusServiceUnavailable, "official_unavailable"},
	"OAUTH_BUILD_URL_FAILED":             {http.StatusBadGateway, "oauth_failed"},
	"PENDING_AUTH_NOT_READY":             {http.StatusUnauthorized, "oauth_failed"},
	"PENDING_AUTH_SESSION_CREATE_FAILED": {http.StatusBadGateway, "oauth_failed"},
	"AUTH_IDENTITY_EMAIL_MISMATCH":       {http.StatusConflict, "oauth_failed"},
	"provider_error":                     {http.StatusBadRequest, "oauth_failed"},
	"missing_params":                     {http.StatusBadRequest, "oauth_failed"},
	"invalid_state":                      {http.StatusBadRequest, "oauth_failed"},
	"token_exchange_failed":              {http.StatusBadGateway, "oauth_failed"},
	"userinfo_failed":                    {http.StatusBadGateway, "oauth_failed"},

	// Rate limit & upstream unavailability
	"RATE_LIMITED":        {http.StatusTooManyRequests, "rate_limited"},
	"TOO_MANY_REQUESTS":   {http.StatusTooManyRequests, "rate_limited"},
	"SERVICE_UNAVAILABLE": {http.StatusServiceUnavailable, "official_unavailable"},
}

// mapOfficialError maps an official.UpstreamError to a controlled contract *platform.Problem.
// Optional defaultCode overrides the generic 4xx fallback for endpoint-specific flows
// (e.g. "passkey_failed" or "oauth_failed").
func mapOfficialError(err *official.UpstreamError, default4xxCode string) error {
	if err == nil {
		return nil
	}
	if err.Reason != "" {
		if mapped, ok := reasonMap[err.Reason]; ok {
			return platform.Fail(mapped.status, mapped.code)
		}
		if mapped, ok := reasonMap[strings.ToUpper(err.Reason)]; ok {
			return platform.Fail(mapped.status, mapped.code)
		}
	}
	switch {
	case err.Status == http.StatusTooManyRequests:
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	case err.Status == http.StatusNotFound:
		return platform.Fail(http.StatusNotFound, "not_found")
	case err.Status == http.StatusUnauthorized:
		if default4xxCode != "" {
			return platform.Fail(http.StatusUnauthorized, default4xxCode)
		}
		return platform.Fail(http.StatusUnauthorized, "invalid_credentials")
	case err.Status >= 400 && err.Status < 500:
		if default4xxCode != "" {
			return platform.Fail(err.Status, default4xxCode)
		}
		return platform.Fail(err.Status, "invalid_request")
	case err.Status == http.StatusGatewayTimeout:
		return platform.Fail(http.StatusGatewayTimeout, "official_unavailable")
	default:
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
}
