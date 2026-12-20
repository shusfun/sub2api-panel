package platform

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"sort"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/panelsession"
)

type persistedChallenge struct {
	Expires int64  `json:"exp"`
	OTP     string `json:"otp,omitempty"`
}

func sessionAAD(hashHex string) string {
	return "sess:" + hashHex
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

func (s *Sessions) insertSessionDB(ctx context.Context, sess *Session) error {
	if s.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := s.db.PanelSession.Create().
		SetTokenHash(sess.hashHex).
		SetUserID(sess.userID).
		SetCsrfToken(sess.CSRF).
		SetCredsEnc(base64.RawStdEncoding.EncodeToString(sess.encrypted)).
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
	sess.dbID = int64(row.ID)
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
	enc, decErr := base64.RawStdEncoding.DecodeString(row.CredsEnc)
	if decErr != nil {
		return nil, nil
	}
	// Verify ciphertext AAD integrity on load.
	if _, openErr := s.openCreds(hashHex, enc); openErr != nil {
		return nil, nil
	}
	loaded := &Session{
		dbID:         int64(row.ID),
		hash:         hash,
		hashHex:      hashHex,
		userID:       row.UserID,
		CSRF:         row.CsrfToken,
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
		encrypted:    enc,
	}
	if !loaded.valid(now) {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing := s.active[hash]; existing != nil {
		return existing, nil
	}
	s.active[hash] = loaded
	return loaded, nil
}

func (s *Sessions) syncSessionFromDBLocked(ctx context.Context, active *Session, now time.Time) (bool, error) {
	if s.db == nil {
		return true, nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	row, err := s.db.PanelSession.Query().
		Where(panelsession.TokenHashEQ(active.hashHex)).
		Only(dbCtx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	active.lastChecked = now
	if row.RevokedAt > 0 {
		return false, nil
	}
	exp := time.Unix(row.ExpiresAt, 0)
	if exp.After(active.expiresAt) {
		active.expiresAt = exp
	}
	return true, nil
}

func (s *Sessions) touchSessionDB(ctx context.Context, active *Session, now time.Time) error {
	if s.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := s.db.PanelSession.Update().
		Where(
			panelsession.TokenHashEQ(active.hashHex),
			panelsession.RevokedAtEQ(0),
		).
		SetLastSeenAt(now.Unix()).
		SetExpiresAt(active.expiresAt.Unix()).
		Save(dbCtx)
	return err
}

func (s *Sessions) updateCredsDB(ctx context.Context, active *Session, now time.Time) error {
	if s.db == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := s.db.PanelSession.Update().
		Where(
			panelsession.TokenHashEQ(active.hashHex),
			panelsession.RevokedAtEQ(0),
		).
		SetCredsEnc(base64.RawStdEncoding.EncodeToString(active.encrypted)).
		SetLastSeenAt(now.Unix()).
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

func (s *Sessions) ListUserSessions(ctx context.Context, userID int64, current *Session, now time.Time) ([]SessionDevice, error) {
	if s.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		rows, err := s.db.PanelSession.Query().
			Where(
				panelsession.UserIDEQ(userID),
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
				Current:           current != nil && current.hashHex == row.TokenHash,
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
		if sess.userID == userID && sess.valid(now) {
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
				Current:           current != nil && current.hash == sess.hash,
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

func (s *Sessions) RevokeUserSessionByID(ctx context.Context, userID, targetID int64, now time.Time) error {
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
		if row.UserID != userID {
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
				active.encrypted = nil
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
		if sess.dbID == targetID {
			if sess.userID != userID {
				return Fail(403, "not_allowed")
			}
			sess.mu.Lock()
			sess.revoked = true
			sess.encrypted = nil
			sess.mu.Unlock()
			delete(s.active, hash)
			return nil
		}
	}
	return Fail(404, "not_found")
}

func (s *Sessions) RevokeOtherUserSessions(ctx context.Context, userID int64, keep *Session, now time.Time) (int, error) {
	if s.db != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		q := s.db.PanelSession.Update().
			Where(
				panelsession.UserIDEQ(userID),
				panelsession.RevokedAtEQ(0),
			)
		if keep != nil {
			q = q.Where(panelsession.TokenHashNEQ(keep.hashHex))
		}
		n, err := q.SetRevokedAt(now.Unix()).Save(dbCtx)
		if err != nil {
			return 0, Fail(503, "service_unavailable")
		}
		s.mu.Lock()
		for hash, sess := range s.active {
			if sess.userID == userID && (keep == nil || sess.hash != keep.hash) {
				sess.mu.Lock()
				sess.revoked = true
				sess.encrypted = nil
				sess.mu.Unlock()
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
		if sess.userID == userID && (keep == nil || sess.hash != keep.hash) {
			sess.mu.Lock()
			sess.revoked = true
			sess.encrypted = nil
			sess.mu.Unlock()
			delete(s.active, hash)
			count++
		}
	}
	return count, nil
}
