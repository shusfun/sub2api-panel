package billing

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/grant"
	"sub2api-panel/ent/issue"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/platform"
)

func emptyGrantWire() platform.GrantWire {
	return platform.GrantWire{Invites: 0, Budget: 0, Amounts: []int64{}}
}

func grantToWire(g *ent.Grant) platform.GrantWire {
	if g == nil {
		return emptyGrantWire()
	}
	amounts := g.Amounts
	if amounts == nil {
		amounts = []int64{}
	}
	return platform.GrantWire{
		Invites: g.Invites,
		Budget:  g.Budget,
		Amounts: amounts,
	}
}

func normalizeGrantAmounts(raw []int64) ([]int64, bool) {
	if len(raw) > maxGrantAmounts {
		return nil, false
	}
	out := make([]int64, 0, len(raw))
	for _, v := range raw {
		if v <= 0 || v > maxRedeemIssueCents {
			return nil, false
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

func (h *handler) reserveIssueQuota(ctx context.Context, actorID, siteID int64, isOwner bool, input platform.IssueInput, traceID string, nowUnix int64) (int64, error) {
	tx, err := h.s.Database.Tx(ctx)
	if err != nil {
		return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	rollback := func() { _ = tx.Rollback() }

	exists, err := tx.Issue.Query().Where(issue.OpEQ(input.Operation)).Exist(ctx)
	if err != nil {
		rollback()
		return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if exists {
		rollback()
		return 0, platform.Fail(http.StatusConflict, "duplicate_operation")
	}

	var grantEpoch int64
	if !isOwner {
		g, err := tx.Grant.Query().Where(grant.UserIDEQ(actorID)).Only(ctx)
		if ent.IsNotFound(err) {
			rollback()
			return 0, platform.Fail(http.StatusForbidden, "grant_exhausted")
		}
		if err != nil {
			rollback()
			return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		grantEpoch = g.Epoch
		switch input.Kind {
		case "invitation":
			if g.Invites < 1 {
				rollback()
				return 0, platform.Fail(http.StatusForbidden, "grant_exhausted")
			}
			if _, err := tx.Grant.UpdateOneID(g.ID).SetInvites(g.Invites - 1).Save(ctx); err != nil {
				rollback()
				return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
		case "balance":
			if !slices.Contains(g.Amounts, input.Amount) || g.Budget < input.Amount {
				rollback()
				return 0, platform.Fail(http.StatusForbidden, "grant_exhausted")
			}
			if _, err := tx.Grant.UpdateOneID(g.ID).SetBudget(g.Budget - input.Amount).Save(ctx); err != nil {
				rollback()
				return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
		}
	}

	create := tx.Issue.Create().
		SetOp(input.Operation).
		SetActor(actorID).
		SetKind(input.Kind).
		SetAmount(input.Amount).
		SetGrantEpoch(grantEpoch).
		SetState(issueStatePending).
		SetCreated(nowUnix).
		SetTrace(traceID).
		SetRefunded(false)
	if siteID > 0 {
		create.SetSiteID(siteID)
	}
	if input.Kind == "balance" {
		create.
			SetFaceValueMicros(input.Amount * 10_000).
			SetBatchType(input.BatchType)
		if input.UnitReceivedMicros != nil {
			create.SetUnitReceivedMicros(*input.UnitReceivedMicros)
		}
	} else if input.Kind == "invitation" && input.BonusMicros != nil && *input.BonusMicros > 0 {
		create.
			SetBonusMicros(*input.BonusMicros).
			SetBonusStatus(fleetstore.BonusStatusInactive)
	}
	if err := create.Exec(ctx); err != nil {
		rollback()
		if ent.IsConstraintError(err) {
			return 0, platform.Fail(http.StatusConflict, "duplicate_operation")
		}
		return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	if err := tx.Commit(); err != nil {
		return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	return grantEpoch, nil
}

func (h *handler) settleIssueCallError(ctx context.Context, actorID int64, input platform.IssueInput, grantEpoch int64, callErr error) error {
	var ce *gatehub.CallError
	if errors.As(callErr, &ce) {
		code := ce.Code
		if code == "" || code == "command_failed" {
			code = ce.Message
		}
		switch code {
		case "invalid_input", "not_allowed", "upstream_bad_request", "upstream_forbidden", "upstream_not_found", "upstream_conflict":
			_ = h.refundAndMarkRejected(ctx, input.Operation, actorID, grantEpoch, input.Kind, input.Amount)
			if code == "not_allowed" || code == "upstream_forbidden" {
				return platform.Fail(http.StatusForbidden, "not_allowed")
			}
			return platform.Fail(http.StatusBadRequest, "issue_rejected")
		case "code_mismatch":
			_ = h.markIssueState(ctx, input.Operation, issueStateUnknown, nil)
			return platform.Fail(http.StatusBadGateway, "code_mismatch")
		}
	}
	if errors.Is(callErr, gatehub.ErrSiteNotFound) {
		_ = h.refundAndMarkRejected(ctx, input.Operation, actorID, grantEpoch, input.Kind, input.Amount)
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	if errors.Is(callErr, gatehub.ErrGateOffline) {
		_ = h.refundAndMarkRejected(ctx, input.Operation, actorID, grantEpoch, input.Kind, input.Amount)
		return platform.Fail(http.StatusServiceUnavailable, "issue_service_unavailable")
	}
	// Timeout or unknown transport state: do NOT auto-refund; owner reconciles via resolve.
	_ = h.markIssueState(ctx, input.Operation, issueStateUnknown, nil)
	return platform.Fail(http.StatusGatewayTimeout, "issue_unknown")
}

func (h *handler) markIssueState(ctx context.Context, op, state string, codeID *int64) error {
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	upd := h.s.Database.Issue.Update().Where(issue.OpEQ(op)).SetState(state)
	if codeID != nil && *codeID > 0 {
		upd.SetCodeID(*codeID)
	}
	_, err := upd.Save(dbCtx)
	return err
}

func (h *handler) refundAndMarkRejected(ctx context.Context, op string, actorID, grantEpoch int64, kind string, amount int64) error {
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := h.s.Database.Tx(dbCtx)
	if err != nil {
		return err
	}
	rollback := func() { _ = tx.Rollback() }

	row, err := tx.Issue.Query().Where(issue.OpEQ(op)).Only(dbCtx)
	if err != nil {
		rollback()
		return err
	}
	if row.Refunded {
		rollback()
		return nil
	}
	if err := refundGrantTx(dbCtx, tx, actorID, grantEpoch, kind, amount); err != nil {
		rollback()
		return err
	}
	if err := tx.Issue.UpdateOneID(row.ID).SetState(issueStateRejected).SetRefunded(true).Exec(dbCtx); err != nil {
		rollback()
		return err
	}
	return tx.Commit()
}

func refundGrantTx(ctx context.Context, tx *ent.Tx, actorID, grantEpoch int64, kind string, amount int64) error {
	if grantEpoch <= 0 {
		return nil
	}
	g, err := tx.Grant.Query().Where(grant.UserIDEQ(actorID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// Only refund when the grant epoch still matches so revoked grants are never re-credited.
	if g.Epoch != grantEpoch {
		return nil
	}
	switch kind {
	case "invitation":
		return tx.Grant.UpdateOneID(g.ID).SetInvites(g.Invites + 1).Exec(ctx)
	case "balance":
		return tx.Grant.UpdateOneID(g.ID).SetBudget(g.Budget + amount).Exec(ctx)
	default:
		return nil
	}
}
