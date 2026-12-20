package platform

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"sub2api-panel/ent"
)

const (
	MaxBody              = 32 << 10
	CookieName           = "sub2api_panel_session"
	DefaultSessionTTL    = 7 * 24 * time.Hour
	RememberSessionTTL   = 14 * 24 * time.Hour
	AbsoluteSessionTTL   = 30 * 24 * time.Hour
	SessionTouchInterval = 1 * time.Minute
	CookieRenewThreshold = 1 * time.Hour
	sessionDBCheckWindow = 30 * time.Second
	challengeTTL         = 5 * time.Minute
)

type Credentials struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}

type Identity struct {
	ID       int64  `json:"id"`
	Role     string `json:"role"`
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"`
}

type SessionMeta struct {
	IP          string
	UserAgent   string
	DeviceLabel string
	Remember    bool
}

type SessionDevice struct {
	ID                int64  `json:"id"`
	DeviceLabel       string `json:"device_label"`
	IP                string `json:"ip"`
	Remember          bool   `json:"remember"`
	Current           bool   `json:"current"`
	CreatedAt         string `json:"created_at"`
	LastSeenAt        string `json:"last_seen_at"`
	ExpiresAt         string `json:"expires_at"`
	AbsoluteExpiresAt string `json:"absolute_expires_at"`
}

func CurrentUser(ctx context.Context, upstreamAPI ServiceClient, token string) (Identity, error) {
	user, err := Upstream[Identity](ctx, upstreamAPI, "GET", "/auth/me", token, "", "", nil)
	if err == nil && (user.ID < 1 || user.Role != "user" && user.Role != "admin") {
		err = Fail(502, "invalid_upstream")
	}
	return user, err
}

type loginChallenge struct {
	expires time.Time
	otp     string
}

type Session struct {
	mu           sync.Mutex
	dbID         int64
	hash         [32]byte
	hashHex      string
	userID       int64
	CSRF         string
	deviceLabel  string
	ip           string
	userAgent    string
	remember     bool
	ttl          time.Duration
	created      time.Time
	last         time.Time
	expiresAt    time.Time
	absExpiresAt time.Time
	lastSaved    time.Time
	lastChecked  time.Time
	encrypted    []byte
	revoked      bool
}

func (s *Session) DBID() int64             { return s.dbID }
func (s *Session) UserID() int64           { return s.userID }
func (s *Session) Remember() bool          { return s.remember }
func (s *Session) ExpiresAt() time.Time    { return s.expiresAt }
func (s *Session) AbsExpiresAt() time.Time { return s.absExpiresAt }

func (s *Session) valid(now time.Time) bool {
	return !s.revoked && now.Before(s.expiresAt) && now.Before(s.absExpiresAt)
}

type Sessions struct {
	mu         sync.Mutex
	active     map[[32]byte]*Session
	challenges map[string]loginChallenge
	vault      cipher.AEAD
	db         *ent.Client
	kv         KV
}

func NewSessions() *Sessions {
	return NewSessionsWithStores(nil, nil, "")
}

// NewSessionsWithStores creates a Sessions manager backed by PostgreSQL (Ent) as
// the authoritative persistent store and optional Redis KV for shared short-lived
// 2FA login challenges. Upstream credentials are always encrypted with AES-256-GCM.
func NewSessionsWithStores(db *ent.Client, kv KV, secret string) *Sessions {
	var rawKey []byte
	if secret != "" {
		sum := sha256.Sum256([]byte("sub2api-panel:session-vault:v2:" + secret))
		rawKey = sum[:]
	} else {
		rawKey = RandomBytes(32)
	}
	block, _ := aes.NewCipher(rawKey)
	vault, _ := cipher.NewGCM(block)
	return &Sessions{
		active:     make(map[[32]byte]*Session),
		challenges: make(map[string]loginChallenge),
		vault:      vault,
		db:         db,
		kv:         kv,
	}
}

func (s *Sessions) Challenge(now time.Time, otp string) (string, error) {
	id := RandomToken()
	if s.kv != nil {
		rk := "chal:" + id
		raw, err := json.Marshal(persistedChallenge{
			Expires: now.Add(challengeTTL).UnixNano(),
			OTP:     otp,
		})
		if err != nil {
			return "", err
		}
		encoded := base64.RawStdEncoding.EncodeToString(s.sealAAD(rk, raw))
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := s.kv.Set(ctx, rk, encoded, challengeTTL); err != nil {
			return "", Fail(503, "service_unavailable")
		}
		return id, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for cid, pending := range s.challenges {
		if !pending.expires.After(now) {
			delete(s.challenges, cid)
		}
	}
	if len(s.challenges) >= 4096 {
		return "", Fail(429, "rate_limited")
	}
	s.challenges[id] = loginChallenge{expires: now.Add(challengeTTL), otp: otp}
	return id, nil
}

func (s *Sessions) TakeChallenge(id string, now time.Time) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", Fail(401, "login_expired")
	}
	if s.kv != nil {
		rk := "chal:" + id
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		encoded, ok, err := s.kv.GetDel(ctx, rk)
		if err != nil {
			return "", Fail(503, "service_unavailable")
		}
		if !ok {
			return "", Fail(401, "login_expired")
		}
		cipherBytes, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			return "", Fail(401, "login_expired")
		}
		plain, err := s.openAAD(rk, cipherBytes)
		if err != nil {
			return "", Fail(401, "login_expired")
		}
		var pending persistedChallenge
		if err := json.Unmarshal(plain, &pending); err != nil {
			return "", Fail(401, "login_expired")
		}
		if !time.Unix(0, pending.Expires).After(now) || pending.OTP == "" {
			return "", Fail(401, "login_expired")
		}
		return pending.OTP, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.challenges[id]
	if !ok || !pending.expires.After(now) || pending.otp == "" {
		return "", Fail(401, "login_expired")
	}
	delete(s.challenges, id)
	return pending.otp, nil
}

func (s *Sessions) sealCreds(hashHex string, c Credentials) []byte {
	data, _ := json.Marshal(c)
	return s.sealAAD(sessionAAD(hashHex), data)
}

func (s *Sessions) openCreds(hashHex string, data []byte) (Credentials, error) {
	var c Credentials
	plain, err := s.openAAD(sessionAAD(hashHex), data)
	if err != nil {
		return c, Fail(401, "sign_in_required")
	}
	if err := json.Unmarshal(plain, &c); err != nil {
		return c, Fail(401, "sign_in_required")
	}
	return c, nil
}

func (s *Sessions) Create(ctx context.Context, now time.Time, user Identity, c Credentials, meta SessionMeta) (string, *Session, error) {
	id := RandomToken()
	hash := sha256.Sum256([]byte(id))
	hashHex := hex.EncodeToString(hash[:])
	ttl := DefaultSessionTTL
	if meta.Remember {
		ttl = RememberSessionTTL
	}
	label := strings.TrimSpace(meta.DeviceLabel)
	if label == "" {
		label = SummarizeDevice(meta.UserAgent)
	}
	ua := strings.TrimSpace(meta.UserAgent)
	if len(ua) > 256 {
		ua = ua[:256]
	}
	ip := strings.TrimSpace(meta.IP)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	created := &Session{
		hash:         hash,
		hashHex:      hashHex,
		userID:       user.ID,
		CSRF:         RandomToken(),
		deviceLabel:  label,
		ip:           ip,
		userAgent:    ua,
		remember:     meta.Remember,
		ttl:          ttl,
		created:      now,
		last:         now,
		expiresAt:    now.Add(ttl),
		absExpiresAt: now.Add(AbsoluteSessionTTL),
		lastSaved:    now,
		lastChecked:  now,
		encrypted:    s.sealCreds(hashHex, c),
	}
	if err := s.insertSessionDB(ctx, created); err != nil {
		return "", nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, active := range s.active {
		active.mu.Lock()
		expired := !active.valid(now)
		active.mu.Unlock()
		if expired {
			delete(s.active, sid)
		}
	}
	if len(s.active) >= 8192 {
		s.mu.Unlock()
		_ = s.revokeSessionDB(ctx, hashHex, now)
		s.mu.Lock()
		return "", nil, Fail(429, "rate_limited")
	}
	s.active[hash] = created
	return id, created, nil
}

func (s *Sessions) Revoke(ctx context.Context, active *Session) Credentials {
	if active == nil {
		return Credentials{}
	}
	active.mu.Lock()
	tokens, _ := s.openCreds(active.hashHex, active.encrypted)
	active.revoked = true
	active.encrypted = nil
	hash := active.hash
	hashHex := active.hashHex
	active.mu.Unlock()

	s.mu.Lock()
	delete(s.active, hash)
	s.mu.Unlock()

	_ = s.revokeSessionDB(ctx, hashHex, time.Now())
	return tokens
}

func (s *Sessions) CSRFFor(ctx context.Context, id string) string {
	active, err := s.lookup(ctx, id, time.Now())
	if err != nil || active == nil {
		return ""
	}
	return active.CSRF
}

func (s *Sessions) Authenticate(w http.ResponseWriter, r *http.Request, origin string, now time.Time) (*Session, error) {
	cookie, err := r.Cookie(CookieName)
	if err != nil || len(cookie.Value) != 43 {
		return nil, Fail(401, "sign_in_required")
	}
	active, err := s.lookup(r.Context(), cookie.Value, now)
	if err != nil {
		return nil, err
	}
	if active == nil {
		return nil, Fail(401, "sign_in_required")
	}
	active.mu.Lock()
	defer active.mu.Unlock()

	if s.db != nil && now.Sub(active.lastChecked) >= sessionDBCheckWindow {
		ok, dbErr := s.syncSessionFromDBLocked(r.Context(), active, now)
		if dbErr != nil {
			return nil, Fail(503, "service_unavailable")
		}
		if !ok {
			active.revoked = true
			active.encrypted = nil
			s.evict(active.hash)
			return nil, Fail(401, "sign_in_required")
		}
	}

	if !active.valid(now) {
		s.evict(active.hash)
		return nil, Fail(401, "sign_in_required")
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if r.Header.Get("Origin") != origin ||
			subtle.ConstantTimeCompare([]byte(active.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
			return nil, Fail(403, "csrf_rejected")
		}
	}

	active.last = now
	newExp := now.Add(active.ttl)
	if newExp.After(active.absExpiresAt) {
		newExp = active.absExpiresAt
	}
	renewThreshold := CookieRenewThreshold
	if quarter := active.ttl / 4; quarter > 0 && quarter < renewThreshold {
		renewThreshold = quarter
	}
	shouldSlide := newExp.After(active.expiresAt) && (newExp.Sub(active.expiresAt) >= renewThreshold ||
		(newExp.Equal(active.absExpiresAt) && active.expiresAt.Before(active.absExpiresAt)))
	if shouldSlide {
		active.expiresAt = newExp
	}
	if s.db != nil && (shouldSlide || now.Sub(active.lastSaved) >= SessionTouchInterval) {
		if err := s.touchSessionDB(r.Context(), active, now); err == nil {
			active.lastSaved = now
		}
	}
	if w != nil && shouldSlide {
		remaining := int(active.expiresAt.Sub(now).Seconds())
		if remaining < 60 {
			remaining = 60
		}
		SetSessionCookie(w, cookie.Value, active.expiresAt, remaining, strings.HasPrefix(origin, "https://"))
	}
	return active, nil
}

func (s *Sessions) evict(hash [32]byte) {
	s.mu.Lock()
	delete(s.active, hash)
	s.mu.Unlock()
}

func (s *Sessions) Principal(ctx context.Context, c ServiceClient, active *Session) (Identity, Credentials, error) {
	active.mu.Lock()
	defer active.mu.Unlock()
	now := time.Now()
	if !active.valid(now) {
		return Identity{}, Credentials{}, Fail(401, "sign_in_required")
	}
	tokens, err := s.openCreds(active.hashHex, active.encrypted)
	if err != nil {
		return Identity{}, Credentials{}, err
	}
	user, err := CurrentUser(ctx, c, tokens.Access)
	var status UpstreamStatus
	if errors.As(err, &status) && status.Status == http.StatusUnauthorized && tokens.Refresh != "" {
		refreshed, refreshErr := s.refreshLocked(ctx, c, active, tokens, now)
		if refreshErr != nil {
			return Identity{}, Credentials{}, refreshErr
		}
		tokens = refreshed
		user, err = CurrentUser(ctx, c, tokens.Access)
	}
	if err != nil {
		return Identity{}, Credentials{}, TranslateUpstream(err)
	}
	if user.ID != active.userID {
		active.revoked = true
		active.encrypted = nil
		s.evict(active.hash)
		_ = s.revokeSessionDB(ctx, active.hashHex, now)
		return Identity{}, Credentials{}, Fail(401, "sign_in_required")
	}
	return user, tokens, nil
}

// RefreshUpstream performs singleflight upstream token refresh when a business
// endpoint encounters a mid-flight 401 after Principal succeeded.
func (s *Sessions) RefreshUpstream(ctx context.Context, c ServiceClient, active *Session, staleAccess string) (Credentials, error) {
	active.mu.Lock()
	defer active.mu.Unlock()
	now := time.Now()
	if !active.valid(now) {
		return Credentials{}, Fail(401, "sign_in_required")
	}
	tokens, err := s.openCreds(active.hashHex, active.encrypted)
	if err != nil {
		return Credentials{}, err
	}
	if tokens.Access != "" && tokens.Access != staleAccess {
		return tokens, nil
	}
	if tokens.Refresh == "" {
		return Credentials{}, Fail(401, "sign_in_required")
	}
	return s.refreshLocked(ctx, c, active, tokens, now)
}

func (s *Sessions) refreshLocked(ctx context.Context, c ServiceClient, active *Session, current Credentials, now time.Time) (Credentials, error) {
	refreshed, refreshErr := Upstream[Credentials](ctx, c, "POST", "/auth/refresh", "", "", "", struct {
		Refresh string `json:"refresh_token"`
	}{current.Refresh})
	if refreshErr != nil {
		return Credentials{}, TranslateUpstream(refreshErr)
	}
	if refreshed.Access == "" {
		return Credentials{}, Fail(502, "invalid_upstream")
	}
	if refreshed.Refresh == "" {
		refreshed.Refresh = current.Refresh
	}
	active.encrypted = s.sealCreds(active.hashHex, refreshed)
	_ = s.updateCredsDB(ctx, active, now)
	return refreshed, nil
}

func SetSessionCookie(w http.ResponseWriter, id string, expiresAt time.Time, maxAge int, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    id,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func ClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, _ := strings.Cut(xff, ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func SummarizeDevice(ua string) string {
	l := strings.ToLower(ua)
	browser := ""
	switch {
	case strings.Contains(l, "edg/"):
		browser = "Edge"
	case strings.Contains(l, "chrome/") && !strings.Contains(l, "chromium"):
		browser = "Chrome"
	case strings.Contains(l, "firefox/"):
		browser = "Firefox"
	case strings.Contains(l, "safari/") && !strings.Contains(l, "chrome"):
		browser = "Safari"
	case strings.Contains(l, "curl/"):
		browser = "curl"
	}
	osName := ""
	switch {
	case strings.Contains(l, "windows"):
		osName = "Windows"
	case strings.Contains(l, "mac os x") || strings.Contains(l, "macintosh"):
		osName = "macOS"
	case strings.Contains(l, "linux"):
		osName = "Linux"
	case strings.Contains(l, "iphone") || strings.Contains(l, "ipad"):
		osName = "iOS"
	case strings.Contains(l, "android"):
		osName = "Android"
	}
	if browser != "" && osName != "" {
		return browser + " / " + osName
	}
	if browser != "" {
		return browser
	}
	if osName != "" {
		return osName
	}
	return "Browser"
}
