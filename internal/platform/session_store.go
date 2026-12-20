package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/panelsession"
)

type persistedChallenge struct {
	Expires int64            `json:"exp"`
	Payload ChallengePayload `json:"pl"`
}

func (s *Sessions) sealAAD(aad string, plain []byte) []byte {
	nonce := RandomBytes(s.vault.NonceSize())
	return s.vault.Seal(nonce, nonce, plain, []byte(aad))
}

func (s *Sessions) openAAD(aad string, data []byte) ([]byte, error) {
	size := s.vault.NonceSize()
	if len(data) < size {
		return nil, Fail(401, "sign_in_required")
	}
	return s.vault.Open(nil, data[:size], data[size:], []byte(aad))
}

// cacheInsertLocked inserts sess into s.active while enforcing maxActiveSessions.
// Caller must hold s.mu. Expired/revoked entries are purged first; if still full,
// the least-recently-seen entry is evicted.
func (s *Sessions) cacheInsertLocked(sess *Session, now time.Time) {
	if existing := s.active[sess.hash]; existing != nil {
		return
	}
	var oldestKey [32]byte
	var oldestSeen time.Time
	hasOldest := false
	for sid, active := range s.active {
		active.mu.Lock()
		expired := !active.validLocked(now)
		seen := active.last
		active.mu.Unlock()
		if expired {
			delete(s.active, sid)
			continue
		}
		if !hasOldest || seen.Before(oldestSeen) {
			oldestKey = sid
			oldestSeen = seen
			hasOldest = true
		}
	}
	if len(s.active) >= maxActiveSessions && hasOldest {
		delete(s.active, oldestKey)
	}
	s.active[sess.hash] = sess
}

func (s *Sessions) insertSessionDB(ctx context.Context, sess *Session) error {
	if s.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := s.db.PanelSession.Create().
		SetTokenHash(sess.hashHex).
		SetOperatorID(sess.operatorID).
		SetCsrfToken(sess.csrf).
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
		return Fail(503, "service_unavailable")
	}
	sess.mu.Lock()
	sess.dbID = int64(row.ID)
	sess.mu.Unlock()
	// Best-effort purge of records expired or revoked more than 30 days ago.
	cutoff := sess.created.Add(-30 * 24 * time.Hour).Unix()
	_, _ = s.db.PanelSession.Delete().
		Where(
			panelsession.Or(
				panelsession.And(panelsession.RevokedAtGT(0), panelsession.RevokedAtLT(cutoff)),
				panelsession.ExpiresAtLT(cutoff),
			),
		).
		Exec(dbCtx)
	return nil
}

func (s *Sessions) lookup(ctx context.Context, rawToken string, now time.Time) (*Session, error) {
	hash := sha256.Sum256([]byte(rawToken))
	s.mu.Lock()
	active := s.active[hash]
	s.mu.Unlock()
	if active != nil {
		return active, nil
	}
	if s.db == nil {
		return nil, nil
	}
	hashHex := hex.EncodeToString(hash[:])
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := s.db.PanelSession.Query().
		Where(panelsession.TokenHashEQ(hashHex)).
		Only(dbCtx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, Fail(503, "service_unavailable")
	}
	if row.RevokedAt > 0 {
		return nil, nil
	}
	loaded := &Session{
		dbID:         int64(row.ID),
		hash:         hash,
		hashHex:      hashHex,
		operatorID:   row.OperatorID,
		csrf:         row.CsrfToken,
		deviceLabel:  row.DeviceLabel,
		ip:           row.IP,
		userAgent:    row.UserAgent,
		remember:     row.Remember,
		ttl:          time.Duration(row.TTLSeconds) * time.Second,
		created:      time.Unix(row.CreatedAt, 0),
		last:         time.Unix(row.LastSeenAt, 0),
		expiresAt:    time.Unix(row.ExpiresAt, 0),
		absExpiresAt: time.Unix(row.AbsoluteExpiresAt, 0),
		lastSaved:    time.Unix(row.LastSeenAt, 0),
		lastChecked:  now,
	}
	if !loaded.validLocked(now) {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing := s.active[hash]; existing != nil {
		return existing, nil
	}
	s.cacheInsertLocked(loaded, now)
	return loaded, nil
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
	sum := sha256.Sum256([]byte("center-stream:" + hashHex))
	return hex.EncodeToString(sum[:])
}

// Verify checks whether an already-authenticated center session is still valid
// (not revoked and not expired) without writing last_seen_at or extending expiry.
// When DB backing is configured, revocation status is re-read once sessionDBCheckWindow elapses.
func (s *Sessions) Verify(ctx context.Context, active *Session, now time.Time) error {
	if s == nil {
		return Fail(503, "service_unavailable")
	}
	if active == nil {
		return Fail(401, "sign_in_required")
	}
	active.mu.Lock()
	snapHash := active.hash
	snapHashHex := active.hashHex
	snapValid := active.validLocked(now)
	needDBCheck := s.db != nil && now.Sub(active.lastChecked) >= sessionDBCheckWindow
	active.mu.Unlock()

	if !snapValid {
		s.evict(snapHash)
		return Fail(401, "sign_in_required")
	}
	if needDBCheck {
		ok, dbExp, dbErr := s.fetchSessionStatusDB(ctx, snapHashHex)
		if dbErr != nil {
			return Fail(503, "service_unavailable")
		}
		if !ok {
			active.mu.Lock()
			active.revoked = true
			active.mu.Unlock()
			s.evict(snapHash)
			return Fail(401, "sign_in_required")
		}
		active.mu.Lock()
		if active.revoked {
			active.mu.Unlock()
			s.evict(snapHash)
			return Fail(401, "sign_in_required")
		}
		active.lastChecked = now
		if dbExp.After(active.expiresAt) {
			active.expiresAt = dbExp
		}
		active.mu.Unlock()
	}

	active.mu.Lock()
	stillValid := active.validLocked(now)
	active.mu.Unlock()
	if !stillValid {
		s.evict(snapHash)
		return Fail(401, "sign_in_required")
	}
	return nil
}

// fetchSessionStatusDB checks revocation and expiry without holding any mutex.
func (s *Sessions) fetchSessionStatusDB(ctx context.Context, hashHex string) (bool, time.Time, error) {
	if s.db == nil {
		return true, time.Time{}, nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	row, err := s.db.PanelSession.Query().
		Where(panelsession.TokenHashEQ(hashHex)).
		Only(dbCtx)
	if ent.IsNotFound(err) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	if row.RevokedAt > 0 {
		return false, time.Time{}, nil
	}
	return true, time.Unix(row.ExpiresAt, 0), nil
}

func (s *Sessions) touchSessionDB(ctx context.Context, hashHex string, now, expiresAt time.Time) error {
	if s.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := s.db.PanelSession.Update().
		Where(
			panelsession.TokenHashEQ(hashHex),
			panelsession.RevokedAtEQ(0),
		).
		SetLastSeenAt(now.Unix()).
		SetExpiresAt(expiresAt.Unix()).
		Save(dbCtx)
	return err
}

func (s *Sessions) revokeSessionDB(ctx context.Context, hashHex string, now time.Time) error {
	if s.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := s.db.PanelSession.Update().
		Where(
			panelsession.TokenHashEQ(hashHex),
			panelsession.RevokedAtEQ(0),
		).
		SetRevokedAt(now.Unix()).
		Save(dbCtx)
	return err
}

func (s *Sessions) ListOperatorSessions(ctx context.Context, operatorID int64, current *Session, now time.Time) ([]SessionDevice, error) {
	var currentHashHex string
	var currentHash [32]byte
	if current != nil {
		current.mu.Lock()
		currentHashHex = current.hashHex
		currentHash = current.hash
		current.mu.Unlock()
	}
	if s.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		rows, err := s.db.PanelSession.Query().
			Where(
				panelsession.OperatorIDEQ(operatorID),
				panelsession.RevokedAtEQ(0),
				panelsession.ExpiresAtGT(now.Unix()),
				panelsession.AbsoluteExpiresAtGT(now.Unix()),
			).
			Order(ent.Desc(panelsession.FieldLastSeenAt), ent.Desc(panelsession.FieldID)).
			All(dbCtx)
		if err != nil {
			return nil, Fail(503, "service_unavailable")
		}
		out := make([]SessionDevice, 0, len(rows))
		for _, row := range rows {
			out = append(out, SessionDevice{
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
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SessionDevice, 0)
	var seq int64 = 1
	for _, sess := range s.active {
		sess.mu.Lock()
		if sess.operatorID == operatorID && sess.validLocked(now) {
			id := sess.dbID
			if id == 0 {
				id = seq
				seq++
			}
			out = append(out, SessionDevice{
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

func (s *Sessions) RevokeOperatorSessionByID(ctx context.Context, operatorID, targetID int64, now time.Time) error {
	if targetID < 1 {
		return Fail(400, "invalid_input")
	}
	if s.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		row, err := s.db.PanelSession.Get(dbCtx, int(targetID))
		if ent.IsNotFound(err) {
			return Fail(404, "not_found")
		}
		if err != nil {
			return Fail(503, "service_unavailable")
		}
		if row.OperatorID != operatorID {
			return Fail(403, "not_allowed")
		}
		if row.RevokedAt == 0 {
			if _, err := s.db.PanelSession.UpdateOneID(row.ID).SetRevokedAt(now.Unix()).Save(dbCtx); err != nil {
				return Fail(503, "service_unavailable")
			}
		}
		if rawHash, err := hex.DecodeString(row.TokenHash); err == nil && len(rawHash) == 32 {
			var hash [32]byte
			copy(hash[:], rawHash)
			s.mu.Lock()
			if active := s.active[hash]; active != nil {
				active.mu.Lock()
				active.revoked = true
				active.mu.Unlock()
				delete(s.active, hash)
			}
			s.mu.Unlock()
		}
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, sess := range s.active {
		sess.mu.Lock()
		match := sess.dbID == targetID
		owner := sess.operatorID
		if match && owner == operatorID {
			sess.revoked = true
			sess.mu.Unlock()
			delete(s.active, hash)
			return nil
		}
		sess.mu.Unlock()
		if match {
			return Fail(403, "not_allowed")
		}
	}
	return Fail(404, "not_found")
}

func (s *Sessions) RevokeOtherOperatorSessions(ctx context.Context, operatorID int64, keep *Session, now time.Time) (int, error) {
	var keepHashHex string
	var keepHash [32]byte
	if keep != nil {
		keep.mu.Lock()
		keepHashHex = keep.hashHex
		keepHash = keep.hash
		keep.mu.Unlock()
	}
	if s.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		q := s.db.PanelSession.Update().
			Where(
				panelsession.OperatorIDEQ(operatorID),
				panelsession.RevokedAtEQ(0),
			)
		if keep != nil {
			q = q.Where(panelsession.TokenHashNEQ(keepHashHex))
		}
		n, err := q.SetRevokedAt(now.Unix()).Save(dbCtx)
		if err != nil {
			return 0, Fail(503, "service_unavailable")
		}
		s.mu.Lock()
		for hash, sess := range s.active {
			sess.mu.Lock()
			shouldEvict := sess.operatorID == operatorID && (keep == nil || sess.hash != keepHash)
			if shouldEvict {
				sess.revoked = true
			}
			sess.mu.Unlock()
			if shouldEvict {
				delete(s.active, hash)
			}
		}
		s.mu.Unlock()
		return n, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for hash, sess := range s.active {
		sess.mu.Lock()
		shouldEvict := sess.operatorID == operatorID && (keep == nil || sess.hash != keepHash)
		if shouldEvict {
			sess.revoked = true
		}
		sess.mu.Unlock()
		if shouldEvict {
			delete(s.active, hash)
			count++
		}
	}
	return count, nil
}
