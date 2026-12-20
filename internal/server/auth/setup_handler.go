package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/ent/operator"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	pendingSetupTTL         = 10 * time.Minute
	maxPendingSetups        = 16
	maxPendingSetupAttempts = 5
	totpIssuerName          = "Sub2API-Console"
)

func (h *handler) setupStatus(w http.ResponseWriter, r *http.Request) error {
	required, err := h.needsSetup(r.Context())
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Required bool `json:"required"`
	}{Required: required})
	return nil
}

// setupInit validates the single-use 30-minute bootstrap token, hashes the first
// owner's password with argon2id, and prepares mandatory TOTP enrollment.
// The Owner row is NOT persisted until setupConfirm verifies a valid TOTP code.
func (h *handler) setupInit(w http.ResponseWriter, r *http.Request) error {
	required, err := h.needsSetup(r.Context())
	if err != nil {
		return err
	}
	if !required {
		return platform.Fail(http.StatusConflict, "already_initialized")
	}
	input, err := platform.DecodeBody[struct {
		InitToken   string `json:"init_token"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name,omitempty"`
		Password    string `json:"password"`
	}](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(input.Email)
	if !platform.ValidEmail(email) {
		return platform.FailField("email", "请输入有效的邮箱地址。")
	}
	passwordHash, err := platform.HashPassword(input.Password)
	if err != nil {
		return platform.FailField("password", "密码长度需在 12 到 256 个字符之间。")
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if len(displayName) > 64 {
		return platform.FailField("display_name", "显示名最多 64 个字符。")
	}
	now := time.Now()
	if err := h.s.EnsureInitTokens().Consume(r.Context(), input.InitToken, now); err != nil {
		h.s.AuditRequest(r, platform.OperatorPrincipal{Email: email}, core.AuditTarget{
			Action:     "operator.bootstrap",
			TargetType: "operator",
			TargetKey:  email,
		}, err)
		return err
	}
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		return platform.Fail(500, "service_unavailable")
	}
	secretEnc := h.s.EnsureSecretBox().Seal(platform.OperatorTOTPAAD(email), []byte(secret))
	pendingID := platform.RandomToken()

	h.setupMu.Lock()
	for k, v := range h.pendingSetup {
		if !v.expiresAt.After(now) {
			delete(h.pendingSetup, k)
		}
	}
	if len(h.pendingSetup) >= maxPendingSetups {
		h.setupMu.Unlock()
		return platform.Fail(429, "rate_limited")
	}
	h.pendingSetup[pendingID] = pendingBootstrap{
		email:         email,
		displayName:   displayName,
		passwordHash:  passwordHash,
		totpSecretEnc: secretEnc,
		expiresAt:     now.Add(pendingSetupTTL),
	}
	h.setupMu.Unlock()

	platform.WriteJSON(w, http.StatusOK, struct {
		Pending    string `json:"pending"`
		TOTPSecret string `json:"totp_secret"`
		OTPAuthURI string `json:"otpauth_uri"`
	}{
		Pending:    pendingID,
		TOTPSecret: secret,
		OTPAuthURI: platform.TOTPProvisioningURI(totpIssuerName, email, secret),
	})
	return nil
}

// setupConfirm verifies the mandatory TOTP code for the first owner account,
// persists the Owner + default OperatorRole rows, audits bootstrap, and signs in.
func (h *handler) setupConfirm(w http.ResponseWriter, r *http.Request) error {
	if h.s.Database == nil {
		return platform.Fail(503, "service_unavailable")
	}
	required, err := h.needsSetup(r.Context())
	if err != nil {
		return err
	}
	if !required {
		return platform.Fail(http.StatusConflict, "already_initialized")
	}
	input, err := platform.DecodeBody[struct {
		Pending  string `json:"pending"`
		TOTP     string `json:"totp"`
		Remember bool   `json:"remember"`
	}](r)
	if err != nil {
		return err
	}
	pendingID := strings.TrimSpace(input.Pending)
	code := strings.TrimSpace(input.TOTP)
	if pendingID == "" || !platform.OTPPattern.MatchString(code) {
		return platform.Fail(400, "invalid_input")
	}
	now := time.Now()
	h.setupMu.Lock()
	entry, ok := h.pendingSetup[pendingID]
	if !ok || !entry.expiresAt.After(now) {
		delete(h.pendingSetup, pendingID)
		h.setupMu.Unlock()
		return platform.Fail(401, "login_expired")
	}
	if entry.attempts >= maxPendingSetupAttempts {
		delete(h.pendingSetup, pendingID)
		h.setupMu.Unlock()
		return platform.Fail(429, "rate_limited")
	}
	secretBytes, decErr := h.s.EnsureSecretBox().Open(platform.OperatorTOTPAAD(entry.email), entry.totpSecretEnc)
	step, valid := int64(0), false
	if decErr == nil {
		step, valid = platform.VerifyTOTP(string(secretBytes), code, now, 0)
	}
	if !valid {
		entry.attempts++
		h.pendingSetup[pendingID] = entry
		h.setupMu.Unlock()
		deny := platform.Fail(403, "totp_required")
		h.s.AuditRequest(r, platform.OperatorPrincipal{Email: entry.email}, core.AuditTarget{
			Action:     "operator.bootstrap",
			TargetType: "operator",
			TargetKey:  entry.email,
		}, deny)
		return deny
	}
	delete(h.pendingSetup, pendingID)
	h.setupMu.Unlock()

	dbCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := platform.EnsureDefaultRoles(dbCtx, h.s.Database, now); err != nil {
		return platform.Fail(503, "service_unavailable")
	}
	// Re-check zero operators right before creating the first owner.
	if count, err := h.s.Database.Operator.Query().Count(dbCtx); err != nil {
		return platform.Fail(503, "service_unavailable")
	} else if count > 0 {
		return platform.Fail(http.StatusConflict, "already_initialized")
	}
	ts := now.Unix()
	created, err := h.s.Database.Operator.Create().
		SetEmail(entry.email).
		SetDisplayName(entry.displayName).
		SetPasswordHash(entry.passwordHash).
		SetTotpSecretEnc(entry.totpSecretEnc).
		SetTotpEnabled(true).
		SetTotpConfirmedAt(ts).
		SetTotpLastStep(step).
		SetStatus(operator.StatusActive).
		SetRoleCode(operator.RoleCodeOwner).
		SetCreatedAt(ts).
		SetUpdatedAt(ts).
		Save(dbCtx)
	if err != nil {
		return platform.Fail(503, "service_unavailable")
	}
	h.s.EnsureInitTokens().RevokeAll()
	h.setupMu.Lock()
	clear(h.pendingSetup)
	h.setupMu.Unlock()
	h.s.RuntimeMu.Lock()
	h.s.Setup = false
	h.s.RuntimeMu.Unlock()

	owner := platform.OperatorPrincipal{
		ID:          int64(created.ID),
		Email:       created.Email,
		DisplayName: created.DisplayName,
		RoleCode:    platform.RoleOwner,
		Status:      platform.OperatorStatusActive,
		TOTPEnabled: true,
	}
	h.s.AuditRequest(r, owner, core.AuditTarget{
		Action:     "operator.bootstrap",
		TargetType: "operator",
		TargetKey:  created.Email,
	}, nil)
	return h.startSession(w, r, owner, input.Remember, now)
}
