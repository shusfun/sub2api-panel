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
	"fmt"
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
	maxActiveSessions    = 8192
	maxPendingChallenges = 4096
)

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

// ChallengePayload holds the encrypted single-use second-factor login state.
type ChallengePayload struct {
	OperatorID int64 `json:"op_id"`
	Remember   bool  `json:"rem,omitempty"`
}

type loginChallenge struct {
	expires time.Time
	payload ChallengePayload
}

type Session struct {
	mu           sync.Mutex
	dbID         int64
	hash         [32]byte
	hashHex      string
	operatorID   int64
	csrf         string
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
	revoked      bool
}

func (s *Session) DBID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dbID
}

func (s *Session) OperatorID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.operatorID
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

func (s *Session) validLocked(now time.Time) bool {
	return !s.revoked && now.Before(s.expiresAt) && now.Before(s.absExpiresAt)
}

// Sessions manages console operator sessions backed by PostgreSQL (Ent) as the
// authoritative store and optional Redis KV for short-lived 2FA login challenges.
// Lock hierarchy: s.mu may acquire active.mu; active.mu must never acquire s.mu.
// Neither mutex is ever held during DB or network I/O.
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

func NewSessionsWithStores(db *ent.Client, kv KV, secret string) *Sessions {
	var rawKey []byte
	if secret != "" {
		sum := sha256.Sum256([]byte("sub2api-panel:session-vault:v3:" + secret))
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

func (s *Sessions) Challenge(now time.Time, payload ChallengePayload) (string, error) {
	if payload.OperatorID <= 0 {
		return "", Fail(400, "invalid_input")
	}
	id := RandomToken()
	if s.kv != nil {
		rk := "chal:" + id
		raw, err := json.Marshal(persistedChallenge{
			Expires: now.Add(challengeTTL).UnixNano(),
			Payload: payload,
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
	if len(s.challenges) >= maxPendingChallenges {
		return "", Fail(429, "rate_limited")
	}
	s.challenges[id] = loginChallenge{expires: now.Add(challengeTTL), payload: payload}
	return id, nil
}

func (s *Sessions) TakeChallenge(id string, now time.Time) (ChallengePayload, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || len(trimmed) > 128 {
		return ChallengePayload{}, Fail(401, "login_expired")
	}
	if s.kv != nil {
		rk := "chal:" + trimmed
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		encoded, ok, err := s.kv.GetDel(ctx, rk)
		if err != nil {
			return ChallengePayload{}, Fail(503, "service_unavailable")
		}
		if !ok {
			return ChallengePayload{}, Fail(401, "login_expired")
		}
		cipherBytes, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			return ChallengePayload{}, Fail(401, "login_expired")
		}
		plain, err := s.openAAD(rk, cipherBytes)
		if err != nil {
			return ChallengePayload{}, Fail(401, "login_expired")
		}
		var pending persistedChallenge
		if err := json.Unmarshal(plain, &pending); err != nil {
			return ChallengePayload{}, Fail(401, "login_expired")
		}
		if !time.Unix(0, pending.Expires).After(now) || pending.Payload.OperatorID <= 0 {
			return ChallengePayload{}, Fail(401, "login_expired")
		}
		return pending.Payload, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.challenges[trimmed]
	if !ok || !pending.expires.After(now) || pending.payload.OperatorID <= 0 {
		delete(s.challenges, trimmed)
		return ChallengePayload{}, Fail(401, "login_expired")
	}
	delete(s.challenges, trimmed)
	return pending.payload, nil
}

func (s *Sessions) Create(ctx context.Context, now time.Time, operatorID int64, meta SessionMeta) (string, *Session, error) {
	if operatorID <= 0 {
		return "", nil, Fail(400, "invalid_input")
	}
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
		operatorID:   operatorID,
		csrf:         RandomToken(),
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
	}
	if err := s.insertSessionDB(ctx, created); err != nil {
		return "", nil, err
	}
	s.mu.Lock()
	s.cacheInsertLocked(created, now)
	s.mu.Unlock()
	return id, created, nil
}

func (s *Sessions) Revoke(ctx context.Context, active *Session) {
	if active == nil {
		return
	}
	active.mu.Lock()
	active.revoked = true
	hash := active.hash
	hashHex := active.hashHex
	active.mu.Unlock()

	s.evict(hash)
	_ = s.revokeSessionDB(ctx, hashHex, time.Now())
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

	// Snapshot fields under active.mu without performing any DB I/O while locked.
	active.mu.Lock()
	snapHash := active.hash
	snapHashHex := active.hashHex
	snapCSRF := active.csrf
	snapValid := active.validLocked(now)
	needDBCheck := s.db != nil && now.Sub(active.lastChecked) >= sessionDBCheckWindow
	active.mu.Unlock()

	if !snapValid {
		s.evict(snapHash)
		return nil, Fail(401, "sign_in_required")
	}

	if needDBCheck {
		ok, dbExp, dbErr := s.fetchSessionStatusDB(r.Context(), snapHashHex)
		if dbErr != nil {
			return nil, Fail(503, "service_unavailable")
		}
		if !ok {
			active.mu.Lock()
			active.revoked = true
			active.mu.Unlock()
			s.evict(snapHash)
			return nil, Fail(401, "sign_in_required")
		}
		active.mu.Lock()
		if active.revoked {
			active.mu.Unlock()
			s.evict(snapHash)
			return nil, Fail(401, "sign_in_required")
		}
		active.lastChecked = now
		if dbExp.After(active.expiresAt) {
			active.expiresAt = dbExp
		}
		active.mu.Unlock()
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if r.Header.Get("Origin") != origin ||
			subtle.ConstantTimeCompare([]byte(snapCSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
			return nil, Fail(403, "csrf_rejected")
		}
	}

	// Compute sliding renewal and update in-memory state under active.mu, then unlock before DB write.
	active.mu.Lock()
	if !active.validLocked(now) {
		active.mu.Unlock()
		s.evict(snapHash)
		return nil, Fail(401, "sign_in_required")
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
	needTouch := s.db != nil && (shouldSlide || now.Sub(active.lastSaved) >= SessionTouchInterval)
	active.mu.Unlock()

	if needTouch {
		if err := s.touchSessionDB(r.Context(), snapHashHex, now, writeExp); err == nil {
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

func (s *Sessions) evict(hash [32]byte) {
	s.mu.Lock()
	delete(s.active, hash)
	s.mu.Unlock()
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

// ParseTrustedProxies parses a comma-separated list of CIDR blocks or single IP addresses.
func ParseTrustedProxies(raw string) ([]*net.IPNet, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	nets := make([]*net.IPNet, 0, len(parts))
	for _, item := range parts {
		entry := strings.TrimSpace(item)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			_, ipNet, err := net.ParseCIDR(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy CIDR %q", entry)
			}
			nets = append(nets, ipNet)
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			return nil, fmt.Errorf("invalid trusted proxy IP %q", entry)
		}
		if v4 := ip.To4(); v4 != nil {
			nets = append(nets, &net.IPNet{IP: v4, Mask: net.CIDRMask(32, 32)})
		} else {
			nets = append(nets, &net.IPNet{IP: ip.To16(), Mask: net.CIDRMask(128, 128)})
		}
	}
	return nets, nil
}

func isTrustedIP(ip net.IP, trusted []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	for _, n := range trusted {
		if n != nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

// ClientIP returns the client IP address while honoring forwarding headers ONLY
// when the direct peer IP belongs to trusted proxy CIDRs.
func ClientIP(r *http.Request, trusted []*net.IPNet) string {
	remote := strings.TrimSpace(r.RemoteAddr)
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	peer := net.ParseIP(host)
	if peer == nil {
		return host
	}
	if len(trusted) == 0 || !isTrustedIP(peer, trusted) {
		return peer.String()
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		segments := strings.Split(xff, ",")
		var leftmostValid net.IP
		for i := len(segments) - 1; i >= 0; i-- {
			cand := net.ParseIP(strings.Trim(strings.TrimSpace(segments[i]), "[]"))
			if cand == nil {
				continue
			}
			leftmostValid = cand
			if !isTrustedIP(cand, trusted) {
				return cand.String()
			}
		}
		if leftmostValid != nil {
			return leftmostValid.String()
		}
	}
	if xri := strings.Trim(strings.TrimSpace(r.Header.Get("X-Real-IP")), "[]"); xri != "" {
		if cand := net.ParseIP(xri); cand != nil {
			return cand.String()
		}
	}
	return peer.String()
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
