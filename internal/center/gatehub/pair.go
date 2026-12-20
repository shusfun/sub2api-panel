package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

type pairInvite struct {
	SiteKey  string   `json:"site_key,omitempty"`
	SiteName string   `json:"site_name,omitempty"`
	Domain   string   `json:"domain,omitempty"`
	Region   string   `json:"region,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

type deviceCtxKey struct{}

// DeviceFromContext returns the authenticated Gate device attached by AuthMiddleware.
func DeviceFromContext(ctx context.Context) (*DeviceRecord, bool) {
	d, ok := ctx.Value(deviceCtxKey{}).(*DeviceRecord)
	return d, ok
}

// CreatePairToken generates a 30-minute single-use pairing token stored in Redis/KV.
func (h *Hub) CreatePairToken(ctx context.Context, siteName, domain, region string, tags []string) (string, error) {
	token := randomHexToken(24)
	inv := pairInvite{
		SiteName: strings.TrimSpace(siteName),
		Domain:   strings.TrimSpace(domain),
		Region:   strings.TrimSpace(region),
		Tags:     append([]string(nil), tags...),
	}
	raw, err := json.Marshal(inv)
	if err != nil {
		return "", err
	}
	if err := h.kv.Set(ctx, "gate:pair:"+sha256Hex(token), string(raw), fleetproto.PairTokenTTL); err != nil {
		return "", err
	}
	return token, nil
}

// EnsureLocalPairToken writes a one-time standalone pairing token hash to LocalPairFile
// and the raw token to tokenFile (both mode 0600) so the co-located Gate can auto-pair.
func (h *Hub) EnsureLocalPairToken(tokenFile string) (string, error) {
	if h.localPairFile == "" {
		return "", errors.New("local pair file not configured")
	}
	token := randomHexToken(24)
	if err := os.MkdirAll(filepath.Dir(h.localPairFile), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(h.localPairFile, []byte(sha256Hex(token)+"\n"), 0o600); err != nil {
		return "", err
	}
	if tokenFile != "" {
		if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
			return "", err
		}
	}
	return token, nil
}

func (h *Hub) consumePairToken(r *http.Request, token string) (pairInvite, bool, error) {
	if len(token) < 32 {
		return pairInvite{}, false, nil
	}
	key := "gate:pair:" + sha256Hex(token)
	raw, ok, err := h.kv.GetDel(r.Context(), key)
	if err != nil {
		return pairInvite{}, false, err
	}
	if ok {
		var inv pairInvite
		_ = json.Unmarshal([]byte(raw), &inv)
		return inv, true, nil
	}
	// Standalone fallback: accept local-pair hash file only over direct loopback requests.
	if h.localPairFile == "" || !isDirectLoopback(r) {
		return pairInvite{}, false, nil
	}
	fileRaw, err := os.ReadFile(h.localPairFile)
	if err != nil {
		return pairInvite{}, false, nil
	}
	expected := strings.ToLower(strings.TrimSpace(string(fileRaw)))
	actual := sha256Hex(token)
	if len(expected) != 64 || subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
		return pairInvite{}, false, nil
	}
	// Remove before succeeding so concurrent replays fail closed.
	if err := os.Remove(h.localPairFile); err != nil {
		return pairInvite{}, false, nil
	}
	return pairInvite{SiteName: "Local"}, true, nil
}

func isDirectLoopback(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

// HandlePair registers a Gate device public key using a one-time pairing token.
func (h *Hub) HandlePair(w http.ResponseWriter, r *http.Request) {
	var req fleetproto.PairRequest
	if err := decodeStrictJSON(r, &req, fleetproto.MaxAuthBodyBytes); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidCommand))
		return
	}
	if err := req.Validate(); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, "invalid_device"))
		return
	}
	inv, ok, err := h.consumePairToken(r, req.Token)
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "pair_unavailable"))
		return
	}
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodePairTokenInvalid))
		return
	}

	now := h.nowFn().Unix()
	siteKey := inv.SiteKey
	if siteKey == "" {
		siteKey = "site_" + randomHexToken(8)
	}
	deviceID := "gate_" + randomHexToken(8)
	siteName := firstNonEmpty(inv.SiteName, req.SiteName, req.Name, req.Hostname, "Site")
	devName := firstNonEmpty(req.Name, req.Hostname, siteName, "Gate")
	domain := firstNonEmpty(inv.Domain, req.Domain)
	region := firstNonEmpty(inv.Region, req.Region)
	tags := inv.Tags
	if len(tags) == 0 {
		tags = req.Tags
	}

	sr := SiteRecord{
		SiteKey:        siteKey,
		Name:           siteName,
		Domain:         domain,
		Region:         region,
		Tags:           tags,
		DeployMode:     strings.TrimSpace(req.DeployMode),
		Sub2APIVersion: strings.TrimSpace(req.Sub2APIVersion),
		HealthStatus:   "unknown",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	dr := DeviceRecord{
		DeviceID:       deviceID,
		SiteKey:        siteKey,
		Name:           devName,
		PublicKey:      req.PublicKey,
		Status:         "active",
		Version:        strings.TrimSpace(req.Version),
		Arch:           strings.TrimSpace(req.Arch),
		Hostname:       strings.TrimSpace(req.Hostname),
		DeployMode:     strings.TrimSpace(req.DeployMode),
		Sub2APIVersion: strings.TrimSpace(req.Sub2APIVersion),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := h.store.CreateSiteAndDevice(r.Context(), sr, dr); err != nil {
		if errors.Is(err, ErrConflict) {
			platform.WriteError(w, r, platform.Fail(http.StatusConflict, "device_already_registered"))
			return
		}
		platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "pair_failed"))
		return
	}
	origin := h.publicOrigin()
	if !isValidPublicOrigin(origin) {
		origin = ""
	}
	platform.WriteJSON(w, http.StatusCreated, fleetproto.PairResult{
		DeviceID:         deviceID,
		SiteKey:          siteKey,
		CommandPublicKey: h.cmdPubB64,
		CommandKeyID:     h.cmdKeyID,
		CenterURL:        origin,
	})
}

// HandleChallenge issues a single-use random challenge for an active device.
func (h *Hub) HandleChallenge(w http.ResponseWriter, r *http.Request) {
	var req fleetproto.ChallengeRequest
	if err := decodeStrictJSON(r, &req, fleetproto.MaxAuthBodyBytes); err != nil || strings.TrimSpace(req.DeviceID) == "" {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, "invalid_request"))
		return
	}
	dev, err := h.store.GetDevice(r.Context(), strings.TrimSpace(req.DeviceID))
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeDeviceNotActive))
		return
	}
	if dev.Status == "revoked" {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeGateRevoked))
		return
	}
	if dev.Status != "active" {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeDeviceNotActive))
		return
	}
	challenge := randomHexToken(32)
	key := "gate:challenge:" + dev.DeviceID + ":" + challenge
	if err := h.kv.Set(r.Context(), key, "1", fleetproto.ChallengeTTL); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "auth_unavailable"))
		return
	}
	platform.WriteJSON(w, http.StatusOK, fleetproto.ChallengeResponse{
		Challenge: challenge,
		ExpiresIn: int(fleetproto.ChallengeTTL.Seconds()),
	})
}

// HandleAuth verifies the Ed25519 signature over a single-use challenge and
// issues a 15-minute bearer access token.
func (h *Hub) HandleAuth(w http.ResponseWriter, r *http.Request) {
	var req fleetproto.AuthRequest
	if err := decodeStrictJSON(r, &req, fleetproto.MaxAuthBodyBytes); err != nil || req.DeviceID == "" || req.Challenge == "" || req.Signature == "" {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, "invalid_request"))
		return
	}
	key := "gate:challenge:" + req.DeviceID + ":" + req.Challenge
	if _, ok, err := h.kv.GetDel(r.Context(), key); err != nil || !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeChallengeInvalid))
		return
	}
	dev, err := h.store.GetDevice(r.Context(), req.DeviceID)
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeSignatureInvalid))
		return
	}
	pub, keyErr := base64.StdEncoding.DecodeString(dev.PublicKey)
	sig, sigErr := base64.StdEncoding.DecodeString(req.Signature)
	if keyErr != nil || sigErr != nil || len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, []byte(req.Challenge), sig) {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeSignatureInvalid))
		return
	}
	if dev.Status == "revoked" {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeGateRevoked))
		return
	}
	if dev.Status != "active" {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeDeviceNotActive))
		return
	}
	token := randomHexToken(32)
	if err := h.kv.Set(r.Context(), "gate:token:"+sha256Hex(token), dev.DeviceID, fleetproto.AccessTokenTTL); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "auth_unavailable"))
		return
	}
	platform.WriteJSON(w, http.StatusOK, fleetproto.AuthResponse{
		Token:            token,
		ExpiresIn:        int(fleetproto.AccessTokenTTL.Seconds()),
		CommandPublicKey: h.cmdPubB64,
		CommandKeyID:     h.cmdKeyID,
	})
}

// AuthMiddleware verifies the Bearer token and rejects revoked devices immediately.
func (h *Hub) AuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(auth, "Bearer ")
		token = strings.TrimSpace(token)
		if !ok || len(token) < 32 {
			platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
			return
		}
		deviceID, found, err := h.kv.Get(r.Context(), "gate:token:"+sha256Hex(token))
		if err != nil || !found || deviceID == "" {
			platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
			return
		}
		dev, err := h.store.GetDevice(r.Context(), deviceID)
		if err != nil {
			platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeDeviceNotActive))
			return
		}
		if dev.Status == "revoked" {
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeGateRevoked))
			return
		}
		if dev.Status != "active" {
			platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeDeviceNotActive))
			return
		}
		ctx := context.WithValue(r.Context(), deviceCtxKey{}, dev)
		next(w, r.WithContext(ctx))
	}
}

func decodeStrictJSON(r *http.Request, out any, maxBytes int64) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBytes+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("trailing json data")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
