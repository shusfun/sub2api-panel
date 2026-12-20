package system

import (
	"net/http"
	"sync"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	totpSetupTTL        = 5 * time.Minute
	maxPendingTOTPSetup = 1024
)

type pendingTOTPSetup struct {
	operatorID int64
	secretEnc  string
	expiresAt  time.Time
}

type totpSetupStore struct {
	mu      sync.Mutex
	entries map[string]pendingTOTPSetup
}

func newTOTPSetupStore() *totpSetupStore {
	return &totpSetupStore{entries: make(map[string]pendingTOTPSetup)}
}

var defaultTOTPSetups = newTOTPSetupStore()

func (s *totpSetupStore) put(operatorID int64, secretEnc string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for tok, item := range s.entries {
		if !item.expiresAt.After(now) || item.operatorID == operatorID {
			delete(s.entries, tok)
		}
	}
	if len(s.entries) >= maxPendingTOTPSetup {
		return "", platform.Fail(http.StatusTooManyRequests, "rate_limited")
	}
	token := platform.RandomToken()
	s.entries[token] = pendingTOTPSetup{
		operatorID: operatorID,
		secretEnc:  secretEnc,
		expiresAt:  now.Add(totpSetupTTL),
	}
	return token, nil
}

func (s *totpSetupStore) take(operatorID int64, token string, now time.Time) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.entries[token]
	if !ok {
		return "", false
	}
	if !item.expiresAt.After(now) {
		delete(s.entries, token)
		return "", false
	}
	if item.operatorID != operatorID {
		return "", false
	}
	delete(s.entries, token)
	return item.secretEnc, true
}

// TOTPIdentityProof carries the password proof required to configure operator TOTP.
type TOTPIdentityProof struct {
	Password string `json:"password"`
}

func (h *handler) settingsRoutes(mux *http.ServeMux) {
	h.personalSettingsRoutes(mux)
	h.adminSettingsRoutes(mux)
	h.s.Route(mux, "GET /api/settings/totp", false, h.totpStatus)
	h.s.Route(mux, "GET /api/settings/totp/verification-method", false, h.totpVerificationMethod)
	h.s.Route(mux, "POST /api/settings/totp/setup", false, h.totpSetup)
	h.s.Route(mux, "POST /api/settings/totp/enable", false, h.totpEnable)
	h.s.Route(mux, "POST /api/settings/totp/disable", false, h.totpDisable)
}

func (h *handler) totpStatus(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	op, err := h.s.Database.Operator.Get(r.Context(), int(a.Operator.ID))
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.WriteJSON(w, http.StatusOK, struct {
		Enabled bool `json:"enabled"`
		Feature bool `json:"feature_enabled"`
	}{Enabled: op.TotpEnabled, Feature: true})
	return nil
}

func (h *handler) totpVerificationMethod(w http.ResponseWriter, _ *http.Request, _ core.SessionAuth) error {
	platform.WriteJSON(w, http.StatusOK, struct {
		Method string `json:"method"`
	}{Method: "password"})
	return nil
}

func (h *handler) verifyOperatorPassword(r *http.Request, operatorID int64, password string) (*ent.Operator, error) {
	if h.s.Database == nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if password == "" || len(password) > 256 {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	op, err := h.s.Database.Operator.Get(r.Context(), int(operatorID))
	if ent.IsNotFound(err) {
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if !platform.VerifyPassword(password, op.PasswordHash) {
		return nil, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	return op, nil
}

func (h *handler) totpSetup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	proof, err := platform.DecodeBody[TOTPIdentityProof](r)
	if err != nil {
		return err
	}
	op, err := h.verifyOperatorPassword(r, a.Operator.ID, proof.Password)
	if err != nil {
		return err
	}
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	sealed := h.s.EnsureSecretBox().Seal(platform.OperatorTOTPAAD(op.Email), []byte(secret))
	setupToken, err := defaultTOTPSetups.put(a.Operator.ID, sealed, time.Now())
	if err != nil {
		return err
	}
	uri := platform.TOTPProvisioningURI("Sub2API Console", op.Email, secret)
	w.Header().Set("Cache-Control", "no-store")
	platform.WriteJSON(w, http.StatusOK, struct {
		URI       string `json:"qr_code_url"`
		Token     string `json:"setup_token"`
		Countdown int    `json:"countdown"`
	}{
		URI:       uri,
		Token:     setupToken,
		Countdown: int(totpSetupTTL.Seconds()),
	})
	return nil
}

func (h *handler) totpEnable(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	input, err := platform.DecodeBody[struct {
		TOTP  string `json:"totp"`
		Token string `json:"setup_token"`
	}](r)
	if err != nil {
		return err
	}
	if !platform.OTPPattern.MatchString(input.TOTP) {
		return platform.FailField("totp", "请输入 6 位数字验证码")
	}
	if len(input.Token) == 0 || len(input.Token) > 512 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	now := time.Now()
	sealed, ok := defaultTOTPSetups.take(a.Operator.ID, input.Token, now)
	if !ok {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	op, err := h.s.Database.Operator.Get(r.Context(), int(a.Operator.ID))
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	secretBytes, err := h.s.EnsureSecretBox().Open(platform.OperatorTOTPAAD(op.Email), sealed)
	if err != nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	step, valid := platform.VerifyTOTP(string(secretBytes), input.TOTP, now, 0)
	if !valid {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	ts := now.Unix()
	if _, err := h.s.Database.Operator.UpdateOneID(op.ID).
		SetTotpSecretEnc(sealed).
		SetTotpEnabled(true).
		SetTotpConfirmedAt(ts).
		SetTotpLastStep(step).
		SetUpdatedAt(ts).
		Save(r.Context()); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}

func (h *handler) totpDisable(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	proof, err := platform.DecodeBody[struct {
		Password string `json:"password"`
		TOTP     string `json:"totp,omitempty"`
	}](r)
	if err != nil {
		return err
	}
	op, err := h.verifyOperatorPassword(r, a.Operator.ID, proof.Password)
	if err != nil {
		return err
	}
	if op.TotpEnabled {
		if err := h.s.StepUp(r, a, proof.TOTP); err != nil {
			return err
		}
	}
	if _, err := h.s.Database.Operator.UpdateOneID(op.ID).
		SetTotpEnabled(false).
		SetTotpSecretEnc("").
		SetTotpLastStep(0).
		SetUpdatedAt(time.Now().Unix()).
		Save(r.Context()); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}
