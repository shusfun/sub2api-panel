package gatehub

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatecommand"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
)

const (
	commandMaintenanceBatchSize  = 200
	commandMaintenanceMaxBatches = 500
	transientResultTTL           = 60 * time.Second
	transientResultKeyPrefix     = "gate:cmdres:"
	redactedResultJSON           = `{"redacted":true}`
)

// oneTimeSecretEndpoints lists sitecall endpoints whose successful response
// carries a one-time creation plaintext secret (admin key, promo code, redeem code).
// Their plaintext is never persisted to gate_commands.result and their transient
// encrypted handoff entry is deleted immediately on first consume.
var oneTimeSecretEndpoints = map[string]bool{
	"system.admin_key.rotate":   true,
	"system.access_keys.create": true,
	"system.access_keys.rotate": true,
	"system.promo_codes.create": true,
	"redeem.generate":           true,
}

// CommandMaintainer performs bounded, cursor-based expiry and payload-clearing
// maintenance on gate_commands without breaking external Store implementations.
// Implemented by entStore and gatehub's test memStore.
type CommandMaintainer interface {
	ExpireCommandsBatch(ctx context.Context, nowUnix int64, afterID int, limit int) (nextAfterID int, updated int, err error)
	PurgeTerminalPayloadsBatch(ctx context.Context, afterID int, limit int) (nextAfterID int, updated int, err error)
}

func commandPayloadAAD(commandID, opID string) string {
	return "gate-command-payload:v1:" + commandID + ":" + opID
}

func commandResultAAD(commandID, opID string) string {
	return "gate-command-result:v1:" + commandID + ":" + opID
}

func isTerminalCommandStatus(status string) bool {
	switch status {
	case fleetproto.CommandStatusSucceeded,
		fleetproto.CommandStatusFailed,
		fleetproto.CommandStatusExpired,
		fleetproto.CommandStatusCancelled:
		return true
	default:
		return false
	}
}

func isOneTimeRedactedResult(rec *CommandRecord) bool {
	if rec == nil {
		return false
	}
	if rec.Kind == fleetproto.CommandRedeemIssue {
		return true
	}
	return bytes.Equal(bytes.TrimSpace(rec.Result), []byte(redactedResultJSON))
}

func (h *Hub) sealCommandPayload(commandID, opID string, plain json.RawMessage) string {
	return h.secretBox.Seal(commandPayloadAAD(commandID, opID), plain)
}

func (h *Hub) openCommandPayload(commandID, opID, encoded string) (json.RawMessage, error) {
	plain, err := h.secretBox.Open(commandPayloadAAD(commandID, opID), encoded)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(plain), nil
}

func (h *Hub) stashTransientResult(ctx context.Context, cmd *CommandRecord, raw json.RawMessage) {
	if len(raw) == 0 || cmd == nil {
		return
	}
	sealed := h.secretBox.Seal(commandResultAAD(cmd.CommandID, cmd.OpID), raw)
	_ = h.kv.Set(ctx, transientResultKeyPrefix+cmd.CommandID, sealed, transientResultTTL)
}

func (h *Hub) takeTransientResult(ctx context.Context, cmd *CommandRecord, consume bool) (json.RawMessage, bool) {
	if cmd == nil {
		return nil, false
	}
	key := transientResultKeyPrefix + cmd.CommandID
	sealed, ok, err := h.kv.Get(ctx, key)
	if err != nil || !ok || sealed == "" {
		return nil, false
	}
	plain, decErr := h.secretBox.Open(commandResultAAD(cmd.CommandID, cmd.OpID), sealed)
	if decErr != nil {
		_ = h.kv.Del(ctx, key)
		return nil, false
	}
	if consume {
		_ = h.kv.Del(ctx, key)
	}
	return json.RawMessage(plain), true
}

// sanitizePersistedResult ensures raw upstream credentials, API keys, passwords,
// OAuth tokens, and one-time creation plaintext codes/keys are never persisted
// into gate_commands.result.
func (h *Hub) sanitizePersistedResult(kind fleetproto.CommandKind, payloadPlain, raw json.RawMessage) (sanitized json.RawMessage, useTransient bool) {
	if len(raw) == 0 {
		return nil, false
	}
	switch kind {
	case fleetproto.CommandRedeemIssue:
		var parsed struct {
			CodeID      int64  `json:"code_id"`
			Kind        string `json:"kind"`
			AmountCents int64  `json:"amount_cents"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, true
		}
		cleaned, err := json.Marshal(struct {
			CodeID      int64  `json:"code_id"`
			Kind        string `json:"kind"`
			AmountCents int64  `json:"amount_cents"`
			Replayed    bool   `json:"replayed"`
		}{
			CodeID:      parsed.CodeID,
			Kind:        parsed.Kind,
			AmountCents: parsed.AmountCents,
			Replayed:    true,
		})
		if err != nil {
			return nil, true
		}
		return cleaned, true

	case fleetproto.CommandSiteQuery, fleetproto.CommandSiteMutate:
		var params fleetproto.SiteCallParams
		if len(payloadPlain) == 0 || json.Unmarshal(payloadPlain, &params) != nil || params.EndpointID == "" {
			// Fail closed: never persist unattributed raw upstream JSON.
			return nil, true
		}
		if oneTimeSecretEndpoints[params.EndpointID] {
			return json.RawMessage(redactedResultJSON), true
		}
		mapped, err := sitecall.Map(params.EndpointID, raw)
		if err != nil {
			// Fail closed: never persist raw upstream JSON if mapper is absent or fails.
			return nil, true
		}
		encoded, err := json.Marshal(mapped)
		if err != nil {
			return nil, true
		}
		return encoded, true

	default:
		return raw, false
	}
}

func (h *Hub) expireUnreadableCommand(ctx context.Context, row *CommandRecord, now int64, code string) {
	row.Status = fleetproto.CommandStatusExpired
	row.PayloadEnc = ""
	row.LeaseTokenHash = ""
	row.LeaseUntil = 0
	row.ErrorCode = code
	row.UpdatedAt = now
	row.CompletedAt = now
	_ = h.store.UpdateCommand(ctx, *row)
	h.notifyCommandResult(ctx, row.CommandID)
}

// ExpireCommands transitions expired non-terminal commands to expired and clears
// their encrypted payload in bounded cursor batches. Idle runs perform zero writes.
func (h *Hub) ExpireCommands(ctx context.Context, now time.Time) (int, error) {
	maint, ok := h.store.(CommandMaintainer)
	if !ok {
		return 0, nil
	}
	nowUnix := now.Unix()
	afterID := 0
	total := 0
	for batch := 0; batch < commandMaintenanceMaxBatches; batch++ {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		nextAfterID, updated, err := maint.ExpireCommandsBatch(ctx, nowUnix, afterID, commandMaintenanceBatchSize)
		if err != nil {
			return total, err
		}
		total += updated
		if updated == 0 || nextAfterID <= afterID {
			break
		}
		afterID = nextAfterID
	}
	return total, nil
}

// PurgeTerminalPayloads clears any remaining non-empty payload on terminal
// gate_commands rows in bounded cursor batches. Idle runs perform zero writes.
func (h *Hub) PurgeTerminalPayloads(ctx context.Context) (int, error) {
	maint, ok := h.store.(CommandMaintainer)
	if !ok {
		return 0, nil
	}
	afterID := 0
	total := 0
	for batch := 0; batch < commandMaintenanceMaxBatches; batch++ {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		nextAfterID, updated, err := maint.PurgeTerminalPayloadsBatch(ctx, afterID, commandMaintenanceBatchSize)
		if err != nil {
			return total, err
		}
		total += updated
		if updated == 0 || nextAfterID <= afterID {
			break
		}
		afterID = nextAfterID
	}
	if total > 0 {
		slog.Info("gatehub purged legacy terminal command payloads", "count", total)
	}
	return total, nil
}

func (s *entStore) ExpireCommandsBatch(ctx context.Context, nowUnix int64, afterID int, limit int) (int, int, error) {
	if limit <= 0 || limit > 500 {
		limit = commandMaintenanceBatchSize
	}
	ids, err := s.db.GateCommand.Query().
		Where(
			gatecommand.IDGT(afterID),
			gatecommand.StatusIn(
				gatecommand.StatusPending,
				gatecommand.StatusLeased,
				gatecommand.StatusRunning,
			),
			gatecommand.ExpiresAtLTE(nowUnix),
		).
		Order(ent.Asc(gatecommand.FieldID)).
		Limit(limit).
		IDs(ctx)
	if err != nil {
		return afterID, 0, err
	}
	if len(ids) == 0 {
		return afterID, 0, nil
	}
	n, err := s.db.GateCommand.Update().
		Where(
			gatecommand.IDIn(ids...),
			gatecommand.StatusIn(
				gatecommand.StatusPending,
				gatecommand.StatusLeased,
				gatecommand.StatusRunning,
			),
		).
		SetStatus(gatecommand.StatusExpired).
		SetPayload("").
		SetLeaseTokenHash("").
		SetLeaseUntil(0).
		SetErrorCode(fleetproto.ErrCodeCommandExpired).
		SetUpdatedAt(nowUnix).
		SetCompletedAt(nowUnix).
		Save(ctx)
	if err != nil {
		return afterID, 0, err
	}
	return ids[len(ids)-1], n, nil
}

func (s *entStore) PurgeTerminalPayloadsBatch(ctx context.Context, afterID int, limit int) (int, int, error) {
	if limit <= 0 || limit > 500 {
		limit = commandMaintenanceBatchSize
	}
	ids, err := s.db.GateCommand.Query().
		Where(
			gatecommand.IDGT(afterID),
			gatecommand.StatusIn(
				gatecommand.StatusSucceeded,
				gatecommand.StatusFailed,
				gatecommand.StatusExpired,
				gatecommand.StatusCancelled,
			),
			gatecommand.PayloadNEQ(""),
		).
		Order(ent.Asc(gatecommand.FieldID)).
		Limit(limit).
		IDs(ctx)
	if err != nil {
		return afterID, 0, err
	}
	if len(ids) == 0 {
		return afterID, 0, nil
	}
	n, err := s.db.GateCommand.Update().
		Where(
			gatecommand.IDIn(ids...),
			gatecommand.StatusIn(
				gatecommand.StatusSucceeded,
				gatecommand.StatusFailed,
				gatecommand.StatusExpired,
				gatecommand.StatusCancelled,
			),
			gatecommand.PayloadNEQ(""),
		).
		SetPayload("").
		Save(ctx)
	if err != nil {
		return afterID, 0, err
	}
	return ids[len(ids)-1], n, nil
}
