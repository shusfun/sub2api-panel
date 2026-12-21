package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/balancesourceledger"
	"sub2api-panel/ent/gatecommand"
	"sub2api-panel/ent/issue"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const inviteBonusCallTimeout = 20 * time.Second

// InviteBonusCreditor executes idempotent bonus balance credits on target sites
// when invitation codes with attached bonus_micros are activated.
type InviteBonusCreditor struct {
	db      *ent.Client
	gateHub *gatehub.Hub
	nowFn   func() time.Time
}

// NewInviteBonusCreditor creates a creditor backed by the center DB and GateHub.
func NewInviteBonusCreditor(db *ent.Client, hub *gatehub.Hub) *InviteBonusCreditor {
	return &InviteBonusCreditor{
		db:      db,
		gateHub: hub,
		nowFn:   time.Now,
	}
}

type inviteBonusActionPayload struct {
	Action       string `json:"action"`
	UserID       int64  `json:"user_id"`
	Operation    string `json:"operation"`
	AmountMicros int64  `json:"amount_micros"`
	Notes        string `json:"notes"`
}

// Credit attempts to credit the attached invitation bonus for issueOp.
// It is strictly idempotent: already-credited bonuses return nil without calling Gate,
// and the Gate command op_id is fixed to invite-bonus:<site_key>:<code_id>.
// Failed credits move to bonus_status="failed" and can be retried safely.
func (c *InviteBonusCreditor) Credit(ctx context.Context, siteID int64, issueOp string) error {
	if c == nil || c.db == nil || c.gateHub == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if siteID <= 0 || issueOp == "" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}

	row, err := c.db.Issue.Query().Where(issue.OpEQ(issueOp)).Only(ctx)
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	if err != nil {
		return err
	}
	if row.Kind != "invitation" || row.BonusMicros <= 0 || row.CodeID == nil || *row.CodeID <= 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if row.SiteID != nil && *row.SiteID != siteID {
		return platform.Fail(http.StatusConflict, "site_mismatch")
	}
	if row.BonusStatus == fleetstore.BonusStatusCredited {
		return nil
	}
	if row.BonusUsedBy == nil || *row.BonusUsedBy <= 0 {
		return platform.Fail(http.StatusConflict, "invite_not_activated")
	}

	siteKeys, err := platform.LookupSiteKeysByIDs(ctx, c.db, []int64{siteID})
	if err != nil {
		return err
	}
	siteKey := siteKeys[siteID]
	if siteKey == "" {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	bonusOpID := row.BonusOpID
	if bonusOpID == "" {
		bonusOpID = fleetstore.InviteBonusOpID(siteKey, *row.CodeID)
	}

	nowUnix := c.nowFn().UTC().Unix()
	occurred := nowUnix
	if row.BonusUsedAt != nil && *row.BonusUsedAt > 0 {
		occurred = *row.BonusUsedAt
	}

	// If ledger row already exists, finalize status to credited without re-calling Gate.
	hasLedger, err := c.db.BalanceSourceLedger.Query().
		Where(balancesourceledger.EventKeyEQ(bonusOpID)).
		Exist(ctx)
	if err != nil {
		return err
	}
	if hasLedger {
		_, err = c.db.Issue.UpdateOneID(row.ID).
			SetBonusStatus(fleetstore.BonusStatusCredited).
			SetBonusOpID(bonusOpID).
			SetBonusError("").
			SetBonusCreditedAt(nowUnix).
			Save(ctx)
		return err
	}

	// Atomically claim transition from pending/failed/inactive -> pending for retry safety.
	if row.BonusStatus == fleetstore.BonusStatusFailed || row.BonusStatus == fleetstore.BonusStatusInactive {
		n, updErr := c.db.Issue.Update().
			Where(
				issue.IDEQ(row.ID),
				issue.BonusStatusIn(fleetstore.BonusStatusFailed, fleetstore.BonusStatusInactive),
			).
			SetBonusStatus(fleetstore.BonusStatusPending).
			SetBonusOpID(bonusOpID).
			SetBonusError("").
			Save(ctx)
		if updErr != nil {
			return updErr
		}
		if n == 0 {
			// Concurrent transition occurred; re-check status.
			latest, getErr := c.db.Issue.Get(ctx, row.ID)
			if getErr == nil && latest.BonusStatus == fleetstore.BonusStatusCredited {
				return nil
			}
		}
	}

	// Resolve command attempt op_id while keeping bonusOpID canonical for Issue and ledger:
	// - Any succeeded attempt: finalize locally without calling Gate again.
	// - Any active (pending/leased/running) attempt: attach to that op_id to avoid duplicate credits.
	// - Only terminal failures (failed/expired/cancelled): advance to ":r<N>" so retry actually executes.
	callOpID, alreadySucceeded, err := c.resolveInviteBonusAttemptOpID(ctx, bonusOpID, nowUnix)
	if err != nil {
		return err
	}
	if !alreadySucceeded {
		callCtx := gatehub.WithCallOpID(ctx, callOpID)
		_, callErr := c.gateHub.Call(callCtx, siteID, fleetproto.CommandUserAction, inviteBonusActionPayload{
			Action:       "adjust_balance",
			UserID:       *row.BonusUsedBy,
			Operation:    "add",
			AmountMicros: row.BonusMicros,
			Notes:        "邀请码附带余额",
		}, inviteBonusCallTimeout)
		if callErr != nil {
			errCode := sanitizeBonusError(callErr)
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = c.db.Issue.UpdateOneID(row.ID).
				SetBonusStatus(fleetstore.BonusStatusFailed).
				SetBonusOpID(bonusOpID).
				SetBonusError(errCode).
				Exec(saveCtx)
			return callErr
		}
	}

	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := c.db.Tx(saveCtx)
	if err != nil {
		return err
	}
	rollback := func() { _ = tx.Rollback() }

	if err := tx.Issue.UpdateOneID(row.ID).
		SetBonusStatus(fleetstore.BonusStatusCredited).
		SetBonusOpID(bonusOpID).
		SetBonusError("").
		SetBonusCreditedAt(nowUnix).
		Exec(saveCtx); err != nil {
		rollback()
		return err
	}
	exists, err := tx.BalanceSourceLedger.Query().
		Where(balancesourceledger.EventKeyEQ(bonusOpID)).
		Exist(saveCtx)
	if err != nil {
		rollback()
		return err
	}
	if !exists {
		create := tx.BalanceSourceLedger.Create().
			SetEventKey(bonusOpID).
			SetSiteID(siteID).
			SetSourceKind(fleetstore.SourceKindInviteBonus).
			SetEntryType(fleetstore.EntryTypeInvite).
			SetRefTable(fleetstore.RefTableRedeemCodes).
			SetOpID(bonusOpID).
			SetTargetUserID(*row.BonusUsedBy).
			SetFaceValueMicros(row.BonusMicros).
			SetReceivedMicros(0).
			SetConcessionMicros(row.BonusMicros).
			SetUnregistered(false).
			SetNotes("邀请码附带余额").
			SetOccurredAt(occurred).
			SetCreatedAt(nowUnix)
		if err := create.Exec(saveCtx); err != nil && !ent.IsConstraintError(err) {
			rollback()
			return err
		}
	}
	return tx.Commit()
}

func (c *InviteBonusCreditor) resolveInviteBonusAttemptOpID(ctx context.Context, bonusOpID string, nowUnix int64) (string, bool, error) {
	attempts, err := c.db.GateCommand.Query().
		Where(
			gatecommand.Or(
				gatecommand.OpIDEQ(bonusOpID),
				gatecommand.OpIDHasPrefix(bonusOpID+":r"),
			),
		).
		Limit(64).
		All(ctx)
	if err != nil {
		return "", false, err
	}
	if len(attempts) == 0 {
		return bonusOpID, false, nil
	}
	for _, cmd := range attempts {
		if cmd.Status == gatecommand.StatusSucceeded {
			return cmd.OpID, true, nil
		}
	}
	for _, cmd := range attempts {
		switch cmd.Status {
		case gatecommand.StatusPending, gatecommand.StatusLeased, gatecommand.StatusRunning:
			if cmd.ExpiresAt > nowUnix {
				return cmd.OpID, false, nil
			}
		}
	}
	if len(attempts) >= 64 {
		return "", false, platform.Fail(http.StatusConflict, "retry_limit_exceeded")
	}
	nextOpID := fmt.Sprintf("%s:r%d", bonusOpID, len(attempts)+1)
	if len(nextOpID) > 128 {
		return "", false, platform.Fail(http.StatusConflict, "retry_limit_exceeded")
	}
	return nextOpID, false, nil
}

func sanitizeBonusError(err error) string {
	var ce *gatehub.CallError
	if errors.As(err, &ce) && ce.Code != "" {
		return ce.Code
	}
	if errors.Is(err, gatehub.ErrGateOffline) {
		return "gate_offline"
	}
	if errors.Is(err, gatehub.ErrSiteNotFound) {
		return "site_not_found"
	}
	return "credit_failed"
}

func (h *handler) retryInviteBonus(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if err := platform.CheckAccess(a.Operator, platform.ActionGrantManage, 0); err != nil {
		return err
	}
	if h.s == nil || h.s.Database == nil || h.s.GateHub == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	op := r.PathValue("operation")
	if !platform.OperationPattern.MatchString(op) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	var input struct {
		TOTP string `json:"totp,omitempty"`
	}
	if r.Body != nil && r.Body != http.NoBody && r.ContentLength > 0 {
		decoded, err := platform.DecodeBody[struct {
			TOTP string `json:"totp,omitempty"`
		}](r)
		if err != nil {
			return err
		}
		input = decoded
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "issue.retry_bonus", 0, "redeem_issue", op, err)
		return err
	}
	row, err := h.s.Database.Issue.Query().Where(issue.OpEQ(op)).Only(r.Context())
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	if err != nil {
		return err
	}
	if row.Kind != "invitation" || row.BonusMicros <= 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if row.BonusStatus == fleetstore.BonusStatusCredited {
		return platform.Send(w, http.StatusOK, struct {
			BonusStatus string `json:"bonus_status"`
		}{BonusStatus: fleetstore.BonusStatusCredited}, nil)
	}
	if row.BonusStatus != fleetstore.BonusStatusFailed && row.BonusStatus != fleetstore.BonusStatusPending {
		return platform.Fail(http.StatusConflict, "operation_unavailable")
	}
	if row.SiteID == nil || *row.SiteID <= 0 {
		return platform.Fail(http.StatusConflict, "site_unavailable")
	}
	creditor := NewInviteBonusCreditor(h.s.Database, h.s.GateHub)
	err = creditor.Credit(r.Context(), *row.SiteID, op)
	h.auditWrite(r, a, "issue.retry_bonus", *row.SiteID, "redeem_issue", op, err)
	if err != nil {
		return err
	}
	return platform.Send(w, http.StatusOK, struct {
		BonusStatus string `json:"bonus_status"`
	}{BonusStatus: fleetstore.BonusStatusCredited}, nil)
}
