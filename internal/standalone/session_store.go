package standalone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/standalonesession"
	"sub2api-panel/internal/platform"
)

// sealedOfficialTokens is the internal plaintext envelope sealed into standalone_sessions.creds_enc.
// It is never returned in any HTTP response.
type sealedOfficialTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func standaloneSessionAAD(hashHex string) string {
	return "standalone-session:v1:" + hashHex
}

func (m *SessionManager) sealCreds(hashHex string, c sealedOfficialTokens) string {
	raw, _ := json.Marshal(c)
	return m.box.Seal(standaloneSessionAAD(hashHex), raw)
}

func (m *SessionManager) openCreds(hashHex, encoded string) (sealedOfficialTokens, error) {
	var c sealedOfficialTokens
	plain, err := m.box.Open(standaloneSessionAAD(hashHex), encoded)
	if err != nil {
		return c, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if err := json.Unmarshal(plain, &c); err != nil {
		return c, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	return c, nil
}

// cacheInsertLocked inserts sess into m.active while enforcing m.maxActive.
// Caller must hold m.mu. Expired/revoked entries are purged first; if still full,
// the least-recently-seen entry is evicted.
func (m *SessionManager) cacheInsertLocked(sess *Session, now time.Time) {
	if existing := m.active[sess.hash]; existing != nil {
		return
	}
	var oldestKey [32]byte
	var oldestSeen time.Time
	hasOldest := false
	for sid, active := range m.active {
		active.mu.Lock()
		expired := !active.validLocked(now)
		seen := active.last
		active.mu.Unlock()
		if expired {
			delete(m.active, sid)
			continue
		}
		if !hasOldest || seen.Before(oldestSeen) {
			oldestKey = sid
			oldestSeen = seen
			hasOldest = true
		}
	}
	if len(m.active) >= m.maxActive && hasOldest {
		delete(m.active, oldestKey)
	}
	m.active[sess.hash] = sess
}

func (m *SessionManager) insertSessionDB(ctx context.Context, sess *Session) error {
	if m.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var accessExpUnix int64
	if !sess.accessExpiresAt.IsZero() {
		accessExpUnix = sess.accessExpiresAt.Unix()
	}
	row, err := m.db.StandaloneSession.Create().
		SetTokenHash(sess.hashHex).
		SetOfficialUserID(sess.officialUserID).
		SetOfficialRole(standalonesession.OfficialRole(sess.officialRole)).
		SetEmail(sess.email).
		SetUsername(sess.username).
		SetDisplayName(sess.displayName).
		SetCsrfToken(sess.csrf).
		SetCredsEnc(sess.credsEnc).
		SetAccessExpiresAt(accessExpUnix).
		SetDeviceLabel(sess.deviceLabel).
		SetIP(sess.ip).
		SetUserAgent(sess.userAgent).
		SetRemember(sess.remember).
		SetTTLSeconds(int(sess.ttl.Seconds())).
		SetCreatedAt(sess.created.Unix()).
		SetLastSeenAt(sess.last.Unix()).
		SetExpiresAt(sess.expiresAt.Unix()).
		SetAbsoluteExpiresAt(sess.absExpiresAt.Unix()).
		SetRevokedAt(0).
		Save(dbCtx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	sess.mu.Lock()
	sess.dbID = int64(row.ID)
	sess.mu.Unlock()

	// Best-effort purge of records expired or revoked more than 30 days ago.
	cutoff := sess.created.Add(-30 * 24 * time.Hour).Unix()
	_, _ = m.db.StandaloneSession.Delete().
		Where(
			standalonesession.Or(
				standalonesession.And(standalonesession.RevokedAtGT(0), standalonesession.RevokedAtLT(cutoff)),
				standalonesession.ExpiresAtLT(cutoff),
			),
		).
		Exec(dbCtx)
	return nil
}

func (m *SessionManager) lookup(ctx context.Context, rawToken string, now time.Time) (*Session, error) {
	hash := sha256.Sum256([]byte(rawToken))
	m.mu.Lock()
	active := m.active[hash]
	m.mu.Unlock()
	if active != nil {
		return active, nil
	}
	if m.db == nil {
		return nil, nil
	}
	hashHex := hex.EncodeToString(hash[:])
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := m.db.StandaloneSession.Query().
		Where(standalonesession.TokenHashEQ(hashHex)).
		Only(dbCtx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if row.RevokedAt > 0 {
		return nil, nil
	}
	var accessExp time.Time
	if row.AccessExpiresAt > 0 {
		accessExp = time.Unix(row.AccessExpiresAt, 0)
	}
	loaded := &Session{
		dbID:            int64(row.ID),
		hash:            hash,
		hashHex:         hashHex,
		officialUserID:  row.OfficialUserID,
		officialRole:    string(row.OfficialRole),
		email:           row.Email,
		username:        row.Username,
		displayName:     row.DisplayName,
		csrf:            row.CsrfToken,
		credsEnc:        row.CredsEnc,
		accessExpiresAt: accessExp,
		deviceLabel:     row.DeviceLabel,
		ip:              row.IP,
		userAgent:       row.UserAgent,
		remember:        row.Remember,
		ttl:             time.Duration(row.TTLSeconds) * time.Second,
		created:         time.Unix(row.CreatedAt, 0),
		last:            time.Unix(row.LastSeenAt, 0),
		expiresAt:       time.Unix(row.ExpiresAt, 0),
		absExpiresAt:    time.Unix(row.AbsoluteExpiresAt, 0),
		lastSaved:       time.Unix(row.LastSeenAt, 0),
		lastChecked:     now,
	}
	if !loaded.validLocked(now) {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing := m.active[hash]; existing != nil {
		return existing, nil
	}
	m.cacheInsertLocked(loaded, now)
	return loaded, nil
}

func (m *SessionManager) fetchSessionStatusDB(ctx context.Context, hashHex string) (bool, time.Time, string, time.Time, error) {
	if m.db == nil {
		return true, time.Time{}, "", time.Time{}, nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	row, err := m.db.StandaloneSession.Query().
		Where(standalonesession.TokenHashEQ(hashHex)).
		Select(
			standalonesession.FieldRevokedAt,
			standalonesession.FieldExpiresAt,
			standalonesession.FieldCredsEnc,
			standalonesession.FieldAccessExpiresAt,
		).
		Only(dbCtx)
	if ent.IsNotFound(err) {
		return false, time.Time{}, "", time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, "", time.Time{}, err
	}
	if row.RevokedAt > 0 {
		return false, time.Time{}, "", time.Time{}, nil
	}
	var accessExp time.Time
	if row.AccessExpiresAt > 0 {
		accessExp = time.Unix(row.AccessExpiresAt, 0)
	}
	return true, time.Unix(row.ExpiresAt, 0), row.CredsEnc, accessExp, nil
}

func (m *SessionManager) touchSessionDB(ctx context.Context, hashHex string, now, expiresAt time.Time) error {
	if m.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := m.db.StandaloneSession.Update().
		Where(
			standalonesession.TokenHashEQ(hashHex),
			standalonesession.RevokedAtEQ(0),
		).
		SetLastSeenAt(now.Unix()).
		SetExpiresAt(expiresAt.Unix()).
		Save(dbCtx)
	return err
}

func (m *SessionManager) updateCredsDB(ctx context.Context, hashHex, credsEnc string, accessExp time.Time) error {
	if m.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var accessExpUnix int64
	if !accessExp.IsZero() {
		accessExpUnix = accessExp.Unix()
	}
	_, err := m.db.StandaloneSession.Update().
		Where(
			standalonesession.TokenHashEQ(hashHex),
			standalonesession.RevokedAtEQ(0),
		).
		SetCredsEnc(credsEnc).
		SetAccessExpiresAt(accessExpUnix).
		Save(dbCtx)
	if err != nil {
		slog.Error("failed to persist rotated standalone session credentials", "error", err)
	}
	return err
}

func (m *SessionManager) revokeSessionDB(ctx context.Context, hashHex string, now time.Time) error {
	if m.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := m.db.StandaloneSession.Update().
		Where(
			standalonesession.TokenHashEQ(hashHex),
			standalonesession.RevokedAtEQ(0),
		).
		SetRevokedAt(now.Unix()).
		Save(dbCtx)
	return err
}

// StreamKey returns a deterministic, non-secret session identifier suitable for
// internal SSE sampling scope keys. It never exposes the raw session cookie or DB token_hash.
func (s *Session) StreamKey() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	hashHex := s.hashHex
	s.mu.Unlock()
	if hashHex == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("standalone-stream:" + hashHex))
	return hex.EncodeToString(sum[:])
}

// Verify checks whether an already-authenticated standalone session is still valid
// (not revoked and not expired) without writing last_seen_at or extending expiry.
// When DB backing is configured, revocation status is re-read once sessionDBCheckWindow elapses.
func (m *SessionManager) Verify(ctx context.Context, active *Session, now time.Time) error {
	if m == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if active == nil {
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	active.mu.Lock()
	snapHash := active.hash
	snapHashHex := active.hashHex
	snapValid := active.validLocked(now)
	needDBCheck := m.db != nil && now.Sub(active.lastChecked) >= sessionDBCheckWindow
	active.mu.Unlock()

	if !snapValid {
		m.evict(snapHash)
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if needDBCheck {
		ok, dbExp, dbCreds, dbAccessExp, dbErr := m.fetchSessionStatusDB(ctx, snapHashHex)
		if dbErr != nil {
			return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		if !ok {
			active.mu.Lock()
			active.revoked = true
			active.credsEnc = ""
			active.mu.Unlock()
			m.evict(snapHash)
			return platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		active.mu.Lock()
		if active.revoked {
			active.mu.Unlock()
			m.evict(snapHash)
			return platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		active.lastChecked = now
		if dbExp.After(active.expiresAt) {
			active.expiresAt = dbExp
		}
		if dbCreds != "" && dbCreds != active.credsEnc && dbAccessExp.After(active.accessExpiresAt) {
			active.credsEnc = dbCreds
			active.accessExpiresAt = dbAccessExp
		}
		active.mu.Unlock()
	}

	active.mu.Lock()
	stillValid := active.validLocked(now)
	active.mu.Unlock()
	if !stillValid {
		m.evict(snapHash)
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	return nil
}

// ListUserSessions returns active browser devices for the given official user ID.
func (m *SessionManager) ListUserSessions(ctx context.Context, officialUserID int64, current *Session, now time.Time) ([]platform.SessionDevice, error) {
	var currentHashHex string
	var currentHash [32]byte
	if current != nil {
		current.mu.Lock()
		currentHashHex = current.hashHex
		currentHash = current.hash
		current.mu.Unlock()
	}
	if m.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		rows, err := m.db.StandaloneSession.Query().
			Where(
				standalonesession.OfficialUserIDEQ(officialUserID),
				standalonesession.RevokedAtEQ(0),
				standalonesession.ExpiresAtGT(now.Unix()),
				standalonesession.AbsoluteExpiresAtGT(now.Unix()),
			).
			Order(ent.Desc(standalonesession.FieldLastSeenAt), ent.Desc(standalonesession.FieldID)).
			All(dbCtx)
		if err != nil {
			return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		out := make([]platform.SessionDevice, 0, len(rows))
		for _, row := range rows {
			out = append(out, platform.SessionDevice{
				ID:                int64(row.ID),
				DeviceLabel:       row.DeviceLabel,
				IP:                row.IP,
				Remember:          row.Remember,
				Current:           current != nil && currentHashHex == row.TokenHash,
				CreatedAt:         time.Unix(row.CreatedAt, 0).UTC().Format(time.RFC3339),
				LastSeenAt:        time.Unix(row.LastSeenAt, 0).UTC().Format(time.RFC3339),
				ExpiresAt:         time.Unix(row.ExpiresAt, 0).UTC().Format(time.RFC3339),
				AbsoluteExpiresAt: time.Unix(row.AbsoluteExpiresAt, 0).UTC().Format(time.RFC3339),
			})
		}
		return out, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]platform.SessionDevice, 0)
	var seq int64 = 1
	for _, sess := range m.active {
		sess.mu.Lock()
		if sess.officialUserID == officialUserID && sess.validLocked(now) {
			id := sess.dbID
			if id == 0 {
				id = seq
				seq++
			}
			out = append(out, platform.SessionDevice{
				ID:                id,
				DeviceLabel:       sess.deviceLabel,
				IP:                sess.ip,
				Remember:          sess.remember,
				Current:           current != nil && currentHash == sess.hash,
				CreatedAt:         sess.created.UTC().Format(time.RFC3339),
				LastSeenAt:        sess.last.UTC().Format(time.RFC3339),
				ExpiresAt:         sess.expiresAt.UTC().Format(time.RFC3339),
				AbsoluteExpiresAt: sess.absExpiresAt.UTC().Format(time.RFC3339),
			})
		}
		sess.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeenAt > out[j].LastSeenAt })
	return out, nil
}

// RevokeUserSessionByID revokes one standalone session owned by officialUserID.
func (m *SessionManager) RevokeUserSessionByID(ctx context.Context, officialUserID, targetID int64, now time.Time) error {
	if targetID < 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if m.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		row, err := m.db.StandaloneSession.Get(dbCtx, int(targetID))
		if ent.IsNotFound(err) {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		if err != nil {
			return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		if row.OfficialUserID != officialUserID {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		if row.RevokedAt == 0 {
			if _, err := m.db.StandaloneSession.UpdateOneID(row.ID).SetRevokedAt(now.Unix()).Save(dbCtx); err != nil {
				return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
		}
		if rawHash, err := hex.DecodeString(row.TokenHash); err == nil && len(rawHash) == 32 {
			var hash [32]byte
			copy(hash[:], rawHash)
			m.mu.Lock()
			if active := m.active[hash]; active != nil {
				active.mu.Lock()
				active.revoked = true
				active.credsEnc = ""
				active.mu.Unlock()
				delete(m.active, hash)
			}
			m.mu.Unlock()
		}
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, sess := range m.active {
		sess.mu.Lock()
		match := sess.dbID == targetID
		owner := sess.officialUserID
		if match && owner == officialUserID {
			sess.revoked = true
			sess.credsEnc = ""
			sess.mu.Unlock()
			delete(m.active, hash)
			return nil
		}
		sess.mu.Unlock()
		if match {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
	}
	return platform.Fail(http.StatusNotFound, "not_found")
}

// RevokeOtherUserSessions revokes all active standalone sessions for officialUserID except keep.
func (m *SessionManager) RevokeOtherUserSessions(ctx context.Context, officialUserID int64, keep *Session, now time.Time) (int, error) {
	var keepHashHex string
	var keepHash [32]byte
	if keep != nil {
		keep.mu.Lock()
		keepHashHex = keep.hashHex
		keepHash = keep.hash
		keep.mu.Unlock()
	}
	if m.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		q := m.db.StandaloneSession.Update().
			Where(
				standalonesession.OfficialUserIDEQ(officialUserID),
				standalonesession.RevokedAtEQ(0),
			)
		if keep != nil {
			q = q.Where(standalonesession.TokenHashNEQ(keepHashHex))
		}
		n, err := q.SetRevokedAt(now.Unix()).Save(dbCtx)
		if err != nil {
			return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		m.mu.Lock()
		for hash, sess := range m.active {
			sess.mu.Lock()
			shouldEvict := sess.officialUserID == officialUserID && (keep == nil || sess.hash != keepHash)
			if shouldEvict {
				sess.revoked = true
				sess.credsEnc = ""
			}
			sess.mu.Unlock()
			if shouldEvict {
				delete(m.active, hash)
			}
		}
		m.mu.Unlock()
		return n, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for hash, sess := range m.active {
		sess.mu.Lock()
		shouldEvict := sess.officialUserID == officialUserID && (keep == nil || sess.hash != keepHash)
		if shouldEvict {
			sess.revoked = true
			sess.credsEnc = ""
		}
		sess.mu.Unlock()
		if shouldEvict {
			delete(m.active, hash)
			count++
		}
	}
	return count, nil
}
