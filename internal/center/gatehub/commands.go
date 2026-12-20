package gatehub

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

// EnqueueCommand creates and signs a command for deviceID with idempotency key opID.
// If a command with opID already exists, it returns the existing record and created=false.
func (h *Hub) EnqueueCommand(ctx context.Context, deviceID, opID string, kind fleetproto.CommandKind, payload any, ttl time.Duration) (*CommandRecord, bool, error) {
	if !fleetproto.ValidCommandKind(kind) {
		return nil, false, errors.New("unknown command kind")
	}
	opID = strings.TrimSpace(opID)
	if len(opID) < 8 || len(opID) > 128 {
		return nil, false, errors.New("invalid op_id")
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	dev, err := h.store.GetDevice(ctx, strings.TrimSpace(deviceID))
	if err != nil {
		return nil, false, err
	}
	if dev.Status == "revoked" {
		return nil, false, errors.New(fleetproto.ErrCodeGateRevoked)
	}
	var rawPayload json.RawMessage
	if payload == nil {
		rawPayload = json.RawMessage(`{}`)
	} else if existing, ok := payload.(json.RawMessage); ok {
		if len(existing) == 0 {
			rawPayload = json.RawMessage(`{}`)
		} else {
			rawPayload = existing
		}
	} else {
		var merr error
		rawPayload, merr = json.Marshal(payload)
		if merr != nil {
			return nil, false, merr
		}
	}
	if len(rawPayload) > fleetproto.MaxPayloadBytes || !json.Valid(rawPayload) {
		return nil, false, errors.New("invalid command payload")
	}

	now := h.nowFn().Unix()
	env := fleetproto.CommandEnvelope{
		CommandID: "cmd_" + randomHexToken(12),
		OpID:      opID,
		DeviceID:  dev.DeviceID,
		SiteKey:   dev.SiteKey,
		Kind:      kind,
		Version:   1,
		Payload:   rawPayload,
		IssuedAt:  now,
		ExpiresAt: now + int64(ttl.Seconds()),
	}
	if err := fleetproto.SignCommand(&env, h.cmdPriv, h.cmdKeyID); err != nil {
		return nil, false, err
	}
	payloadSHA, err := fleetproto.PayloadSHA256(env.Payload)
	if err != nil {
		return nil, false, err
	}
	rec := CommandRecord{
		CommandID:     env.CommandID,
		OpID:          env.OpID,
		DeviceID:      env.DeviceID,
		SiteKey:       env.SiteKey,
		Kind:          env.Kind,
		Version:       env.Version,
		PayloadEnc:    h.sealCommandPayload(env.CommandID, env.OpID, env.Payload),
		PayloadSHA256: payloadSHA,
		KeyID:         env.KeyID,
		Signature:     env.Signature,
		IssuedAt:      env.IssuedAt,
		ExpiresAt:     env.ExpiresAt,
		Status:        fleetproto.CommandStatusPending,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	stored, created, err := h.store.CreateCommand(ctx, rec)
	if err != nil {
		return nil, false, err
	}
	if created {
		h.waiters.notify(dev.DeviceID)
	}
	return stored, created, nil
}

// GetCommand returns a command record by commandID from the underlying store.
func (h *Hub) GetCommand(ctx context.Context, commandID string) (*CommandRecord, error) {
	return h.store.GetCommand(ctx, strings.TrimSpace(commandID))
}

// RevokeDevice marks a Gate device revoked, clears cached observation/auth state,
// and wakes any active long-poll waiters for immediate disconnect.
func (h *Hub) RevokeDevice(ctx context.Context, deviceID string) error {
	now := h.nowFn().Unix()
	if err := h.store.RevokeDevice(ctx, strings.TrimSpace(deviceID), now); err != nil {
		return err
	}
	_ = h.kv.Del(ctx, "gate:obs:"+deviceID)
	h.waiters.notify(deviceID)
	return nil
}

// HandlePoll long-polls for leaseable signed commands bound to the authenticated Gate.
func (h *Hub) HandlePoll(w http.ResponseWriter, r *http.Request) {
	dev, ok := DeviceFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
		return
	}
	var req fleetproto.PollRequest
	if err := decodeStrictJSON(r, &req, fleetproto.MaxAuthBodyBytes); err != nil || req.Protocol != fleetproto.ProtocolVersion {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidCommand))
		return
	}
	limit := req.Concurrency
	if limit <= 0 || limit > 8 {
		limit = 4
	}
	inFlight := make(map[string]struct{}, len(req.InFlight))
	for _, id := range req.InFlight {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			inFlight[trimmed] = struct{}{}
		}
	}
	available := limit - len(inFlight)
	if available < 0 {
		available = 0
	}
	deadline := time.NewTimer(h.pollWait)
	defer deadline.Stop()

	for {
		// Register wait channel before querying leaseable commands so a concurrent
		// EnqueueCommand notification cannot be lost between check and wait.
		waitCh := h.waiters.wait(dev.DeviceID)
		if available > 0 {
			cmds, err := h.leaseCommands(r.Context(), dev.DeviceID, available)
			if err != nil {
				platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "poll_failed"))
				return
			}
			if len(cmds) > 0 {
				platform.WriteJSON(w, http.StatusOK, fleetproto.PollResponse{
					Protocol:          fleetproto.ProtocolVersion,
					HeartbeatProtocol: fleetproto.HeartbeatProtocol,
					Commands:          cmds,
					PayloadEncodings:  []string{"gzip"},
				})
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			platform.WriteJSON(w, http.StatusOK, fleetproto.PollResponse{
				Protocol:          fleetproto.ProtocolVersion,
				HeartbeatProtocol: fleetproto.HeartbeatProtocol,
				PayloadEncodings:  []string{"gzip"},
			})
			return
		case <-waitCh:
			cur, err := h.store.GetDevice(r.Context(), dev.DeviceID)
			if err != nil || cur.Status == "revoked" {
				platform.WriteError(w, r, platform.Fail(http.StatusForbidden, fleetproto.ErrCodeGateRevoked))
				return
			}
		}
	}
}

func (h *Hub) leaseCommands(ctx context.Context, deviceID string, limit int) ([]fleetproto.CommandEnvelope, error) {
	now := h.nowFn().Unix()
	rows, err := h.store.ListLeaseableCommands(ctx, deviceID, now, limit)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	leaseTTL := int64(fleetproto.DefaultCommandLeaseTTL.Seconds())
	out := make([]fleetproto.CommandEnvelope, 0, len(rows))
	for _, row := range rows {
		if row.PayloadEnc == "" {
			h.expireUnreadableCommand(ctx, &row, now, "payload_missing")
			continue
		}
		plainPayload, decErr := h.openCommandPayload(row.CommandID, row.OpID, row.PayloadEnc)
		if decErr != nil {
			slog.Warn("gatehub failed to decrypt command payload", "command_id", row.CommandID, "op_id", row.OpID)
			h.expireUnreadableCommand(ctx, &row, now, "payload_decrypt_failed")
			continue
		}
		if row.PayloadSHA256 != "" {
			if gotSHA, shaErr := fleetproto.PayloadSHA256(plainPayload); shaErr != nil || gotSHA != row.PayloadSHA256 {
				slog.Warn("gatehub command payload hash mismatch", "command_id", row.CommandID, "op_id", row.OpID)
				h.expireUnreadableCommand(ctx, &row, now, "payload_hash_mismatch")
				continue
			}
		}
		token := randomHexToken(24)
		row.Attempt++
		row.Status = fleetproto.CommandStatusLeased
		row.LeaseTokenHash = sha256Hex(token)
		row.LeaseUntil = now + leaseTTL
		if row.ExpiresAt < row.LeaseUntil {
			row.LeaseUntil = row.ExpiresAt
		}
		row.UpdatedAt = now
		if err := h.store.UpdateCommand(ctx, row); err != nil {
			continue
		}
		out = append(out, fleetproto.CommandEnvelope{
			CommandID:  row.CommandID,
			OpID:       row.OpID,
			DeviceID:   row.DeviceID,
			SiteKey:    row.SiteKey,
			Kind:       row.Kind,
			Version:    row.Version,
			Payload:    plainPayload,
			IssuedAt:   row.IssuedAt,
			ExpiresAt:  row.ExpiresAt,
			KeyID:      row.KeyID,
			Signature:  row.Signature,
			Attempt:    row.Attempt,
			LeaseToken: token,
			LeaseUntil: row.LeaseUntil,
		})
	}
	return out, nil
}

// HandleCommandRenew extends an active command lease for the owning Gate.
func (h *Hub) HandleCommandRenew(w http.ResponseWriter, r *http.Request) {
	dev, ok := DeviceFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
		return
	}
	commandID := r.PathValue("id")
	var req fleetproto.CommandLeaseRequest
	if err := decodeStrictJSON(r, &req, fleetproto.MaxAuthBodyBytes); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidCommand))
		return
	}
	cmd, err := h.verifyCommandLease(r.Context(), dev.DeviceID, commandID, req.Attempt, req.LeaseToken)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	now := h.nowFn().Unix()
	if now >= cmd.ExpiresAt {
		cmd.Status = fleetproto.CommandStatusExpired
		cmd.PayloadEnc = ""
		cmd.LeaseTokenHash = ""
		cmd.LeaseUntil = 0
		cmd.ErrorCode = fleetproto.ErrCodeCommandExpired
		cmd.CompletedAt = now
		cmd.UpdatedAt = now
		_ = h.store.UpdateCommand(r.Context(), *cmd)
		platform.WriteError(w, r, platform.Fail(http.StatusConflict, fleetproto.ErrCodeCommandExpired))
		return
	}
	nextUntil := now + int64(fleetproto.DefaultCommandLeaseTTL.Seconds())
	if nextUntil > cmd.ExpiresAt {
		nextUntil = cmd.ExpiresAt
	}
	cmd.LeaseUntil = nextUntil
	cmd.UpdatedAt = now
	if err := h.store.UpdateCommand(r.Context(), *cmd); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "renew_failed"))
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"lease_until": nextUntil})
}

// HandleCommandProgress marks a leased command as running.
func (h *Hub) HandleCommandProgress(w http.ResponseWriter, r *http.Request) {
	dev, ok := DeviceFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
		return
	}
	commandID := r.PathValue("id")
	var req fleetproto.CommandProgressRequest
	if err := decodeStrictJSON(r, &req, fleetproto.MaxAuthBodyBytes); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidCommand))
		return
	}
	cmd, err := h.verifyCommandLease(r.Context(), dev.DeviceID, commandID, req.Attempt, req.LeaseToken)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	cmd.Status = fleetproto.CommandStatusRunning
	cmd.UpdatedAt = h.nowFn().Unix()
	if err := h.store.UpdateCommand(r.Context(), *cmd); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "progress_failed"))
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// HandleCommandResult records the terminal command execution result.
func (h *Hub) HandleCommandResult(w http.ResponseWriter, r *http.Request) {
	dev, ok := DeviceFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
		return
	}
	commandID := r.PathValue("id")
	var req fleetproto.CommandResultRequest
	if err := decodeMaybeGzipJSON(r, &req, fleetproto.MaxPayloadBytes); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidCommand))
		return
	}
	cmd, err := h.verifyCommandLease(r.Context(), dev.DeviceID, commandID, req.Attempt, req.LeaseToken)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	now := h.nowFn().Unix()
	var payloadPlain json.RawMessage
	if req.OK && cmd.PayloadEnc != "" {
		if plain, decErr := h.openCommandPayload(cmd.CommandID, cmd.OpID, cmd.PayloadEnc); decErr == nil {
			payloadPlain = plain
		}
	}
	cmd.UpdatedAt = now
	cmd.CompletedAt = now
	cmd.LeaseTokenHash = ""
	cmd.LeaseUntil = 0
	cmd.PayloadEnc = ""
	if req.OK {
		cmd.Status = fleetproto.CommandStatusSucceeded
		sanitized, useTransient := h.sanitizePersistedResult(cmd.Kind, payloadPlain, req.Result)
		cmd.Result = sanitized
		if useTransient && len(req.Result) > 0 {
			h.stashTransientResult(r.Context(), cmd, req.Result)
		}
		cmd.ErrorCode = ""
		cmd.ErrorMessage = ""
	} else {
		cmd.Status = fleetproto.CommandStatusFailed
		cmd.Result = nil
		if req.Error != nil {
			cmd.ErrorCode = trimStr(req.Error.Code, 80)
			cmd.ErrorMessage = trimStr(req.Error.Message, 512)
		} else {
			cmd.ErrorCode = "command_failed"
		}
	}
	if err := h.store.UpdateCommand(r.Context(), *cmd); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "result_save_failed"))
		return
	}
	h.notifyCommandResult(r.Context(), commandID)
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Hub) verifyCommandLease(ctx context.Context, deviceID, commandID string, attempt int, token string) (*CommandRecord, error) {
	cmd, err := h.store.GetCommand(ctx, commandID)
	if err != nil {
		return nil, platform.Fail(http.StatusNotFound, "not_found")
	}
	if cmd.DeviceID != deviceID {
		return nil, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	if cmd.Status != fleetproto.CommandStatusLeased && cmd.Status != fleetproto.CommandStatusRunning {
		return nil, platform.Fail(http.StatusConflict, fleetproto.ErrCodeLeaseInvalid)
	}
	if cmd.Attempt != attempt || token == "" {
		return nil, platform.Fail(http.StatusConflict, fleetproto.ErrCodeLeaseInvalid)
	}
	actualHash := sha256Hex(token)
	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(cmd.LeaseTokenHash)) != 1 {
		return nil, platform.Fail(http.StatusConflict, fleetproto.ErrCodeLeaseInvalid)
	}
	if h.nowFn().Unix() > cmd.LeaseUntil {
		return nil, platform.Fail(http.StatusConflict, fleetproto.ErrCodeLeaseInvalid)
	}
	return cmd, nil
}

func trimStr(s string, max int) string {
	if len(s) > max {
		return s[:max]
	}
	return s
}
