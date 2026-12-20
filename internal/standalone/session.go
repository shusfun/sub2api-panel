package standalone

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone/official"
)

const (
	// CookieName is the HttpOnly session cookie storing only the opaque standalone session ID.
	CookieName = "sub2api_standalone_session"

	// RoleAdmin and RoleUser mirror official Sub2API user roles.
	RoleAdmin = "admin"
	RoleUser  = "user"

	DefaultSessionTTL    = platform.DefaultSessionTTL
	RememberSessionTTL   = platform.RememberSessionTTL
	AbsoluteSessionTTL   = platform.AbsoluteSessionTTL
	SessionTouchInterval = platform.SessionTouchInterval
	CookieRenewThreshold = platform.CookieRenewThreshold
	DefaultMaxActive     = 8192
	DefaultRefreshLeeway = 2 * time.Minute
	sessionDBCheckWindow = 30 * time.Second
)

// Identity captures the non-secret official user attributes stored on a standalone session.
type Identity struct {
	UserID      int64
	Role        string
	Email       string
	Username    string
	DisplayName string
}

// SessionMeta captures browser/device context captured at login time.
type SessionMeta struct {
	IP          string
	UserAgent   string
	DeviceLabel string
	Remember    bool
}

// Tokens holds official access and refresh tokens strictly for sealing into a standalone session.
// It must never be logged or serialized into HTTP responses.
type Tokens struct {
	Access    string
	Refresh   string
	ExpiresAt time.Time
}

func (Tokens) String() string   { return "[REDACTED]" }
func (Tokens) GoString() string { return "[REDACTED]" }

// MarshalJSON refuses to serialize official tokens into JSON payloads.
func (Tokens) MarshalJSON() ([]byte, error) {
	return nil, errors.New("standalone: refusing to serialize official tokens")
}

// Session represents one authenticated standalone browser session.
//
// Lock hierarchy:
//   - s.refreshMu serializes singleflight official token refreshes for this session.
//     It may acquire s.mu briefly, unlock s.mu before any DB/HTTP I/O, and never holds s.mu during I/O.
//   - m.mu guards m.active map only and may briefly acquire s.mu during cache eviction (no I/O).
//   - s.mu never acquires m.mu or s.refreshMu.
type Session struct {
	refreshMu       sync.Mutex
	mu              sync.Mutex
	dbID            int64
	hash            [32]byte
	hashHex         string
	officialUserID  int64
	officialRole    string
	email           string
	username        string
	displayName     string
	csrf            string
	credsEnc        string
	accessExpiresAt time.Time
	deviceLabel     string
	ip              string
	userAgent       string
	remember        bool
	ttl             time.Duration
	created         time.Time
	last            time.Time
	expiresAt       time.Time
	absExpiresAt    time.Time
	lastSaved       time.Time
	lastChecked     time.Time
	revoked         bool
}

func (s *Session) DBID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dbID
}

func (s *Session) OfficialUserID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.officialUserID
}

func (s *Session) OfficialRole() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.officialRole
}

func (s *Session) IsAdmin() bool {
	return s.OfficialRole() == RoleAdmin
}

func (s *Session) Email() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.email
}

func (s *Session) Username() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.username
}

func (s *Session) DisplayName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.displayName
}

func (s *Session) CSRFToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.csrf
}

func (s *Session) Remember() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remember
}

func (s *Session) ExpiresAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expiresAt
}

func (s *Session) AbsExpiresAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.absExpiresAt
}

func (s *Session) AccessExpiresAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accessExpiresAt
}

func (s *Session) validLocked(now time.Time) bool {
	return !s.revoked && s.credsEnc != "" && now.Before(s.expiresAt) && now.Before(s.absExpiresAt)
}

// ManagerOption configures a SessionManager.
type ManagerOption func(*SessionManager)

// WithMaxActive bounds the in-memory active session cache size.
func WithMaxActive(n int) ManagerOption {
	return func(m *SessionManager) {
		if n > 0 {
			m.maxActive = n
		}
	}
}

// WithRefreshLeeway configures how early before AccessExpiresAt a proactive refresh runs.
func WithRefreshLeeway(d time.Duration) ManagerOption {
	return func(m *SessionManager) {
		if d >= 0 {
			m.refreshLeeway = d
		}
	}
}

// SessionManager persists standalone browser sessions in PostgreSQL (standalone_sessions),
// seals official access/refresh tokens via platform.SecretBox (AES-256-GCM), keeps a bounded
// in-memory cache, and performs per-session singleflight token refresh against local official.
type SessionManager struct {
	mu            sync.Mutex
	active        map[[32]byte]*Session
	maxActive     int
	refreshLeeway time.Duration
	db            *ent.Client
	box           *platform.SecretBox
	official      *official.Client
}

// NewSessionManager creates a standalone SessionManager. If box is nil, an ephemeral
// random AES-256-GCM SecretBox is created (suitable for unit tests only).
func NewSessionManager(db *ent.Client, box *platform.SecretBox, officialClient *official.Client, opts ...ManagerOption) *SessionManager {
	if box == nil {
		box = platform.NewSecretBox("")
	}
	m := &SessionManager{
		active:        make(map[[32]byte]*Session),
		maxActive:     DefaultMaxActive,
		refreshLeeway: DefaultRefreshLeeway,
		db:            db,
		box:           box,
		official:      officialClient,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	if m.maxActive <= 0 {
		m.maxActive = DefaultMaxActive
	}
	return m
}

// CacheLen returns the current number of cached active sessions.
func (m *SessionManager) CacheLen() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

// Create seals official tokens with AES-256-GCM, persists a standalone_sessions row,
// inserts the session into the bounded in-memory cache, and returns the opaque cookie value.
func (m *SessionManager) Create(ctx context.Context, now time.Time, id Identity, tokens Tokens, meta SessionMeta) (string, *Session, error) {
	if m == nil {
		return "", nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if id.UserID <= 0 || (id.Role != RoleAdmin && id.Role != RoleUser) {
		return "", nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if strings.TrimSpace(tokens.Access) == "" {
		return "", nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	rawID := platform.RandomToken()
	hash := sha256.Sum256([]byte(rawID))
	hashHex := hex.EncodeToString(hash[:])
	ttl := DefaultSessionTTL
	if meta.Remember {
		ttl = RememberSessionTTL
	}
	label := strings.TrimSpace(meta.DeviceLabel)
	if label == "" {
		label = platform.SummarizeDevice(meta.UserAgent)
	}
	ua := strings.TrimSpace(meta.UserAgent)
	if len(ua) > 256 {
		ua = ua[:256]
	}
	ip := strings.TrimSpace(meta.IP)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	sealed := m.sealCreds(hashHex, sealedOfficialTokens{
		AccessToken:  tokens.Access,
		RefreshToken: tokens.Refresh,
	})
	created := &Session{
		hash:            hash,
		hashHex:         hashHex,
		officialUserID:  id.UserID,
		officialRole:    id.Role,
		email:           strings.TrimSpace(id.Email),
		username:        strings.TrimSpace(id.Username),
		displayName:     strings.TrimSpace(id.DisplayName),
		csrf:            platform.RandomToken(),
		credsEnc:        sealed,
		accessExpiresAt: tokens.ExpiresAt,
		deviceLabel:     label,
		ip:              ip,
		userAgent:       ua,
		remember:        meta.Remember,
		ttl:             ttl,
		created:         now,
		last:            now,
		expiresAt:       now.Add(ttl),
		absExpiresAt:    now.Add(AbsoluteSessionTTL),
		lastSaved:       now,
		lastChecked:     now,
	}
	if err := m.insertSessionDB(ctx, created); err != nil {
		return "", nil, err
	}
	m.mu.Lock()
	m.cacheInsertLocked(created, now)
	m.mu.Unlock()
	return rawID, created, nil
}

// Authenticate validates the standalone HttpOnly cookie, checks DB revocation periodically,
// verifies Origin + X-CSRF-Token on mutating requests, and applies threshold-based sliding
// renewal so idle or repeated requests inside the touch window issue zero DB writes.
func (m *SessionManager) Authenticate(w http.ResponseWriter, r *http.Request, origin string, now time.Time) (*Session, error) {
	if m == nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	cookie, err := r.Cookie(CookieName)
	if err != nil || len(cookie.Value) != 43 {
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	active, err := m.lookup(r.Context(), cookie.Value, now)
	if err != nil {
		return nil, err
	}
	if active == nil {
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}

	active.mu.Lock()
	snapHash := active.hash
	snapHashHex := active.hashHex
	snapCSRF := active.csrf
	snapValid := active.validLocked(now)
	needDBCheck := m.db != nil && now.Sub(active.lastChecked) >= sessionDBCheckWindow
	active.mu.Unlock()

	if !snapValid {
		m.evict(snapHash)
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}

	if needDBCheck {
		ok, dbExp, dbCreds, dbAccessExp, dbErr := m.fetchSessionStatusDB(r.Context(), snapHashHex)
		if dbErr != nil {
			return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		if !ok {
			active.mu.Lock()
			active.revoked = true
			active.credsEnc = ""
			active.mu.Unlock()
			m.evict(snapHash)
			return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		active.mu.Lock()
		if active.revoked {
			active.mu.Unlock()
			m.evict(snapHash)
			return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		active.lastChecked = now
		if dbExp.After(active.expiresAt) {
			active.expiresAt = dbExp
		}
		// Sync refreshed credentials from another instance when newer.
		if dbCreds != "" && dbCreds != active.credsEnc && dbAccessExp.After(active.accessExpiresAt) {
			active.credsEnc = dbCreds
			active.accessExpiresAt = dbAccessExp
		}
		active.mu.Unlock()
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if r.Header.Get("Origin") != origin ||
			subtle.ConstantTimeCompare([]byte(snapCSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
			return nil, platform.Fail(http.StatusForbidden, "csrf_rejected")
		}
	}

	active.mu.Lock()
	if !active.validLocked(now) {
		active.mu.Unlock()
		m.evict(snapHash)
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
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
	writeExp := active.expiresAt
	needTouch := m.db != nil && (shouldSlide || now.Sub(active.lastSaved) >= SessionTouchInterval)
	active.mu.Unlock()

	if needTouch {
		if err := m.touchSessionDB(r.Context(), snapHashHex, now, writeExp); err == nil {
			active.mu.Lock()
			if now.After(active.lastSaved) {
				active.lastSaved = now
			}
			active.mu.Unlock()
		}
	}
	if w != nil && shouldSlide {
		remaining := int(writeExp.Sub(now).Seconds())
		if remaining < 60 {
			remaining = 60
		}
		SetSessionCookie(w, cookie.Value, writeExp, remaining, strings.HasPrefix(origin, "https://"))
	}
	return active, nil
}

// OpenAccessToken decrypts and returns the current official access token for internal
// server-to-official calls only. It must never be returned in HTTP responses.
func (m *SessionManager) OpenAccessToken(active *Session, now time.Time) (string, error) {
	if m == nil || active == nil {
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	active.mu.Lock()
	valid := active.validLocked(now)
	hashHex := active.hashHex
	credsEnc := active.credsEnc
	active.mu.Unlock()
	if !valid {
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	creds, err := m.openCreds(hashHex, credsEnc)
	if err != nil || creds.AccessToken == "" {
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	return creds.AccessToken, nil
}

// RefreshIfNeeded performs per-session singleflight token refresh against the local official
// backend (POST /api/v1/auth/refresh), rotating the refresh token and persisting sealed bytes.
//
//   - If staleAccess is non-empty and the session already holds a different access token,
//     the already-rotated access token is returned without calling official again.
//   - If staleAccess is empty and AccessExpiresAt is still outside the leeway window,
//     the current access token is returned without calling official.
//   - On any refresh failure (missing refresh token, official error, invalid response),
//     the session is immediately invalidated in memory and DB and 401 sign_in_required is returned.
func (m *SessionManager) RefreshIfNeeded(ctx context.Context, active *Session, staleAccess string, now time.Time) (string, error) {
	if m == nil || active == nil {
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	active.refreshMu.Lock()
	defer active.refreshMu.Unlock()

	active.mu.Lock()
	valid := active.validLocked(now)
	hash := active.hash
	hashHex := active.hashHex
	credsEnc := active.credsEnc
	accessExp := active.accessExpiresAt
	active.mu.Unlock()

	if !valid {
		m.evict(hash)
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	creds, err := m.openCreds(hashHex, credsEnc)
	if err != nil {
		m.invalidate(ctx, active, now)
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if staleAccess != "" && creds.AccessToken != "" && creds.AccessToken != staleAccess {
		return creds.AccessToken, nil
	}
	if staleAccess == "" && creds.AccessToken != "" && !accessExp.IsZero() && now.Before(accessExp.Add(-m.refreshLeeway)) {
		return creds.AccessToken, nil
	}
	if strings.TrimSpace(creds.RefreshToken) == "" || m.official == nil {
		m.invalidate(ctx, active, now)
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}

	pair, refreshErr := m.official.RefreshTokens(ctx, creds.RefreshToken)
	if refreshErr != nil || strings.TrimSpace(pair.AccessToken) == "" {
		m.invalidate(ctx, active, now)
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	next := sealedOfficialTokens{
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
	}
	if strings.TrimSpace(next.RefreshToken) == "" {
		next.RefreshToken = creds.RefreshToken
	}
	nextAccessExp := time.Time{}
	if pair.ExpiresIn > 0 {
		nextAccessExp = now.Add(time.Duration(pair.ExpiresIn) * time.Second)
	}
	nextEnc := m.sealCreds(hashHex, next)

	active.mu.Lock()
	if active.revoked {
		active.mu.Unlock()
		m.evict(hash)
		return "", platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	active.credsEnc = nextEnc
	active.accessExpiresAt = nextAccessExp
	active.mu.Unlock()

	_ = m.updateCredsDB(ctx, hashHex, nextEnc, nextAccessExp)
	return next.AccessToken, nil
}

// Revoke invalidates the session in memory and DB and returns the decrypted refresh token
// (when available) so logout handlers can notify the local official backend.
func (m *SessionManager) Revoke(ctx context.Context, active *Session) string {
	if m == nil || active == nil {
		return ""
	}
	active.mu.Lock()
	creds, _ := m.openCreds(active.hashHex, active.credsEnc)
	active.revoked = true
	active.credsEnc = ""
	hash := active.hash
	hashHex := active.hashHex
	active.mu.Unlock()

	m.evict(hash)
	_ = m.revokeSessionDB(ctx, hashHex, time.Now())
	return creds.RefreshToken
}

func (m *SessionManager) invalidate(ctx context.Context, active *Session, now time.Time) {
	active.mu.Lock()
	active.revoked = true
	active.credsEnc = ""
	hash := active.hash
	hashHex := active.hashHex
	active.mu.Unlock()

	m.evict(hash)
	_ = m.revokeSessionDB(ctx, hashHex, now)
}

func (m *SessionManager) evict(hash [32]byte) {
	m.mu.Lock()
	delete(m.active, hash)
	m.mu.Unlock()
}

// SetSessionCookie writes the HttpOnly standalone session cookie.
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

// ClearSessionCookie removes the standalone session cookie.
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
