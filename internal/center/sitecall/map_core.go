package sitecall

import (
	"bytes"
	"encoding/json"
)

func init() {
	RegisterCore(DefaultRegistry())
}

// SiteSettingsView is the strictly allowlisted panel view for "settings.get".
// Sensitive credentials (SMTP, captcha secrets, OAuth secrets, admin keys) and
// any unregistered official fields are never included.
type SiteSettingsView struct {
	SiteName              string `json:"site_name"`
	SiteSubtitle          string `json:"site_subtitle"`
	SiteLogo              string `json:"site_logo"`
	RegistrationEnabled   bool   `json:"registration_enabled"`
	EmailVerifyEnabled    bool   `json:"email_verify_enabled"`
	PromoCodeEnabled      bool   `json:"promo_code_enabled"`
	PasswordResetEnabled  bool   `json:"password_reset_enabled"`
	InvitationCodeEnabled bool   `json:"invitation_code_enabled"`
	TotpEnabled           bool   `json:"totp_enabled"`
	PasskeyEnabled        bool   `json:"passkey_enabled"`
	StepUpEnabled         bool   `json:"step_up_enabled"`
	DefaultConcurrency    int    `json:"default_concurrency"`
	DefaultBalanceMicros  *int64 `json:"default_balance_micros"`
	FrontendURL           string `json:"frontend_url"`
	AuditLogRetentionDays int    `json:"audit_log_retention_days"`
}

// SiteHealthView is the strictly allowlisted panel view for "health.get".
type SiteHealthView struct {
	Status string `json:"status"`
}

// AckView represents a sanitized acknowledgement response from a mutating endpoint.
type AckView struct {
	OK bool `json:"ok"`
}

// DeletedCountView wraps an integer deletion count.
type DeletedCountView struct {
	Deleted int64 `json:"deleted"`
}

func mapAck(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) {
		return AckView{OK: true}, nil
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, ErrInvalidPayload
	}
	if env.Code != nil && *env.Code != 0 {
		return nil, ErrUpstreamEnvelope
	}
	return AckView{OK: true}, nil
}

type officialSettingsPayload struct {
	SiteName              string       `json:"site_name"`
	SiteSubtitle          string       `json:"site_subtitle"`
	SiteLogo              string       `json:"site_logo"`
	RegistrationEnabled   bool         `json:"registration_enabled"`
	EmailVerifyEnabled    bool         `json:"email_verify_enabled"`
	PromoCodeEnabled      bool         `json:"promo_code_enabled"`
	PasswordResetEnabled  bool         `json:"password_reset_enabled"`
	InvitationCodeEnabled bool         `json:"invitation_code_enabled"`
	TotpEnabled           bool         `json:"totp_enabled"`
	PasskeyEnabled        bool         `json:"passkey_enabled"`
	StepUpEnabled         bool         `json:"step_up_enabled"`
	DefaultConcurrency    int          `json:"default_concurrency"`
	DefaultBalance        *json.Number `json:"default_balance"`
	FrontendURL           string       `json:"frontend_url"`
	AuditLogRetentionDays int          `json:"audit_log_retention_days"`
}

// RegisterCore installs the built-in mappers for core endpoints ("settings.get", "health.get").
func RegisterCore(r *Registry) {
	if r == nil {
		return
	}
	r.MustRegister("settings.get", mapSettings)
	r.MustRegister("health.get", mapHealth)
}

func mapSettings(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[officialSettingsPayload](raw)
	if err != nil {
		return nil, err
	}
	var balanceMicros *int64
	if src.DefaultBalance != nil {
		balanceMicros, err = DecimalToMicros(*src.DefaultBalance)
		if err != nil {
			return nil, err
		}
	}
	return SiteSettingsView{
		SiteName:              src.SiteName,
		SiteSubtitle:          src.SiteSubtitle,
		SiteLogo:              src.SiteLogo,
		RegistrationEnabled:   src.RegistrationEnabled,
		EmailVerifyEnabled:    src.EmailVerifyEnabled,
		PromoCodeEnabled:      src.PromoCodeEnabled,
		PasswordResetEnabled:  src.PasswordResetEnabled,
		InvitationCodeEnabled: src.InvitationCodeEnabled,
		TotpEnabled:           src.TotpEnabled,
		PasskeyEnabled:        src.PasskeyEnabled,
		StepUpEnabled:         src.StepUpEnabled,
		DefaultConcurrency:    src.DefaultConcurrency,
		DefaultBalanceMicros:  balanceMicros,
		FrontendURL:           src.FrontendURL,
		AuditLogRetentionDays: src.AuditLogRetentionDays,
	}, nil
}

func mapHealth(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, ErrInvalidPayload
	}
	var src struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(trimmed, &src); err != nil || src.Status == "" {
		return nil, ErrInvalidPayload
	}
	return SiteHealthView{Status: src.Status}, nil
}
