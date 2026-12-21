package billing

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/grant"
	"sub2api-panel/ent/issue"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	maxRedeemIssueCents int64 = 100_000_000 // $1,000,000
	maxGrantAmounts           = 50

	issueStatePending  = "pending"
	issueStateIssued   = "issued"
	issueStateRejected = "rejected"
	issueStateUnknown  = "unknown"
)

type gateRedeemIssuePayload struct {
	Kind        string `json:"kind"`
	AmountCents int64  `json:"amount_cents"`
}

type gateRedeemIssueResult struct {
	CodeID      int64  `json:"code_id"`
	Kind        string `json:"kind"`
	AmountCents int64  `json:"amount_cents"`
	Code        string `json:"code,omitempty"`
	Replayed    bool   `json:"replayed,omitempty"`
}

func (h *handler) registerRedeemAndGrantRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/grant", false, h.getOwnGrant)
	h.s.Route(mux, "GET /api/issues", false, h.listIssues)
	h.s.Route(mux, "POST /api/issues", false, h.createIssue)
	h.s.Route(mux, "GET /api/admin/grants/{user}", false, h.getOperatorGrant)
	h.s.Route(mux, "PUT /api/admin/grants/{user}", false, h.putOperatorGrant)
	h.s.Route(mux, "DELETE /api/admin/grants/{user}", false, h.deleteOperatorGrant)
	h.s.Route(mux, "POST /api/admin/issues/{operation}/resolve", false, h.resolveIssue)
	h.s.Route(mux, "POST /api/admin/issues/{operation}/retry-bonus", false, h.retryInviteBonus)
}

func (h *handler) getOwnGrant(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s == nil || h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	row, err := h.s.Database.Grant.Query().Where(grant.UserIDEQ(a.Operator.ID)).Only(r.Context())
	if ent.IsNotFound(err) {
		return platform.Send(w, http.StatusOK, emptyGrantWire(), nil)
	}
	if err != nil {
		return err
	}
	return platform.Send(w, http.StatusOK, grantToWire(row), nil)
}

func (h *handler) listIssues(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s == nil || h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	q := h.s.Database.Issue.Query()
	canManageAll := platform.Can(a.Operator, platform.ActionGrantManage, 0)
	if !canManageAll {
		if !platform.CanAny(a.Operator, platform.ActionCodeIssue) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		q = q.Where(issue.ActorEQ(a.Operator.ID))
	}
	total, err := q.Clone().Count(r.Context())
	if err != nil {
		return err
	}
	rows, err := q.Order(ent.Desc(issue.FieldCreated), ent.Desc(issue.FieldID)).
		Offset((page - 1) * platform.PageSize).
		Limit(platform.PageSize + 1).
		All(r.Context())
	if err != nil {
		return err
	}
	more := len(rows) > platform.PageSize
	if more {
		rows = rows[:platform.PageSize]
	}
	siteIDs := make([]int64, 0, len(rows))
	actorIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.SiteID != nil && *row.SiteID > 0 {
			siteIDs = append(siteIDs, *row.SiteID)
		}
		if row.Actor > 0 {
			actorIDs = append(actorIDs, row.Actor)
		}
	}
	siteKeys, _ := platform.LookupSiteKeysByIDs(r.Context(), h.s.Database, siteIDs)
	actorLabels := core.ResolveOperatorLabels(r.Context(), h.s.Database, actorIDs)
	codeMasks := h.resolveIssueCodeMasks(r.Context(), rows)
	selfLabel := strings.TrimSpace(a.Operator.DisplayName)
	if selfLabel == "" {
		selfLabel = strings.TrimSpace(a.Operator.Email)
	}
	items := make([]platform.IssueEvent, 0, len(rows))
	for _, row := range rows {
		delta := int64(1)
		if row.Kind == "balance" {
			delta = row.Amount
		}
		if row.Refunded {
			delta = 0
		}
		sk := ""
		codeMask := ""
		if row.SiteID != nil {
			sk = siteKeys[*row.SiteID]
			if row.CodeID != nil && *row.CodeID > 0 {
				codeMask = codeMasks[codeMaskKey{siteID: *row.SiteID, codeID: *row.CodeID}]
			}
		}
		actorName := actorLabels[row.Actor]
		if actorName == "" && row.Actor > 0 && row.Actor == a.Operator.ID && selfLabel != "" {
			actorName = selfLabel
		}
		faceMicros := row.FaceValueMicros
		if faceMicros == 0 && row.Kind == "balance" && row.Amount > 0 {
			faceMicros = row.Amount * 10_000
		}
		items = append(items, platform.IssueEvent{
			Operation:          row.Op,
			SiteKey:            sk,
			Actor:              row.Actor,
			ActorName:          actorName,
			Kind:               row.Kind,
			Amount:             row.Amount,
			FaceValueMicros:    faceMicros,
			BatchType:          row.BatchType,
			UnitReceivedMicros: row.UnitReceivedMicros,
			BonusMicros:        row.BonusMicros,
			BonusStatus:        row.BonusStatus,
			BonusUsedBy:        row.BonusUsedBy,
			BonusUsedAt:        row.BonusUsedAt,
			BonusError:         row.BonusError,
			BonusCreditedAt:    row.BonusCreditedAt,
			State:              row.State,
			CodeID:             row.CodeID,
			CodeMask:           codeMask,
			Created:            row.Created,
			QuotaDelta:         delta,
			RequestID:          row.Trace,
		})
	}
	tot := int64(total)
	pages := (total + platform.PageSize - 1) / platform.PageSize
	return platform.Send(w, http.StatusOK, platform.PageResult[platform.IssueEvent]{
		Items: items,
		More:  more,
		Pages: pages,
		Total: &tot,
	}, nil)
}

func (h *handler) createIssue(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionCodeIssue)
	if err != nil {
		return err
	}
	if h.s == nil || h.s.Database == nil || h.s.GateHub == nil {
		return platform.Fail(http.StatusServiceUnavailable, "issue_service_unavailable")
	}
	input, err := platform.DecodeBody[platform.IssueInput](r)
	if err != nil {
		return err
	}
	validBalance := input.Kind == "balance" && input.Amount > 0 && input.Amount <= maxRedeemIssueCents
	validInvite := input.Kind == "invitation" && input.Amount == 0
	if !platform.OperationPattern.MatchString(input.Operation) || (!validBalance && !validInvite) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Kind == "balance" {
		faceMicros := input.Amount * 10_000
		rec, ok := fleetstore.ValidateBatchReceived(input.BatchType, input.UnitReceivedMicros, faceMicros)
		if !ok || (input.BonusMicros != nil && *input.BonusMicros != 0) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		input.UnitReceivedMicros = &rec
	} else {
		if input.BatchType != "" || input.UnitReceivedMicros != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if input.BonusMicros != nil && (*input.BonusMicros < 0 || *input.BonusMicros > fleetstore.MaxBalanceMicros) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}

	ctx := r.Context()
	traceID := platform.Meta(ctx).Trace
	nowUnix := time.Now().Unix()
	isOwner := a.Operator.RoleCode == platform.RoleOwner

	grantEpoch, err := h.reserveIssueQuota(ctx, a.Operator.ID, siteID, isOwner, input, traceID, nowUnix)
	if err != nil {
		h.auditWrite(r, a, platform.ActionCodeIssue, siteID, "redeem_issue", input.Operation, err)
		return err
	}

	// Dispatch signed redeem.issue command to the target site's Gate.
	callCtx := gatehub.WithCallOpID(ctx, input.Operation)
	rawRes, callErr := h.s.GateHub.Call(callCtx, siteID, fleetproto.CommandRedeemIssue, gateRedeemIssuePayload{
		Kind:        input.Kind,
		AmountCents: input.Amount,
	}, redeemCallTimeout)
	if callErr != nil {
		prob := h.settleIssueCallError(ctx, a.Operator.ID, input, grantEpoch, callErr)
		h.auditWrite(r, a, platform.ActionCodeIssue, siteID, "redeem_issue", input.Operation, prob)
		return prob
	}

	var issued gateRedeemIssueResult
	if err := json.Unmarshal(rawRes, &issued); err != nil || issued.CodeID <= 0 {
		_ = h.markIssueState(ctx, input.Operation, issueStateUnknown, nil)
		prob := platform.Fail(http.StatusBadGateway, "issue_unknown")
		h.auditWrite(r, a, platform.ActionCodeIssue, siteID, "redeem_issue", input.Operation, prob)
		return prob
	}
	if issued.Kind != input.Kind || issued.AmountCents != input.Amount {
		codeID := issued.CodeID
		_ = h.markIssueState(ctx, input.Operation, issueStateUnknown, &codeID)
		prob := platform.Fail(http.StatusBadGateway, "code_mismatch")
		h.auditWrite(r, a, platform.ActionCodeIssue, siteID, "redeem_issue", input.Operation, prob)
		return prob
	}
	codeID := issued.CodeID
	_ = h.markIssueState(ctx, input.Operation, issueStateIssued, &codeID)
	if issued.Code == "" || issued.Replayed {
		prob := platform.Fail(http.StatusConflict, "duplicate_operation")
		h.auditWrite(r, a, platform.ActionCodeIssue, siteID, "redeem_issue", input.Operation, prob)
		return prob
	}
	h.codeMasks.set(siteID, codeID, sitecall.MaskRedeemCode(issued.Code), time.Now())

	h.auditWrite(r, a, platform.ActionCodeIssue, siteID, "redeem_issue", input.Operation, nil)
	// Return plaintext code strictly once in this response; never persist or log it.
	return platform.Send(w, http.StatusCreated, platform.IssueResult{Code: issued.Code}, nil)
}

func (h *handler) getOperatorGrant(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if err := platform.CheckAccess(a.Operator, platform.ActionGrantManage, 0); err != nil {
		return err
	}
	if h.s == nil || h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	targetID, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	row, err := h.s.Database.Grant.Query().Where(grant.UserIDEQ(targetID)).Only(r.Context())
	if ent.IsNotFound(err) {
		return platform.Send(w, http.StatusOK, emptyGrantWire(), nil)
	}
	if err != nil {
		return err
	}
	return platform.Send(w, http.StatusOK, grantToWire(row), nil)
}

func (h *handler) putOperatorGrant(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if err := platform.CheckAccess(a.Operator, platform.ActionGrantManage, 0); err != nil {
		return err
	}
	if h.s == nil || h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	targetID, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[platform.GrantChange](r)
	if err != nil {
		return err
	}
	amounts, ok := normalizeGrantAmounts(input.Amounts)
	if !ok || input.Invites < 0 || input.Budget < 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_grant")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, platform.ActionGrantManage, 0, "grant", strconv.FormatInt(targetID, 10), err)
		return err
	}

	ctx := r.Context()
	tx, err := h.s.Database.Tx(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	rollback := func() { _ = tx.Rollback() }

	var invDelta, budDelta int64
	existing, err := tx.Grant.Query().Where(grant.UserIDEQ(targetID)).Only(ctx)
	if ent.IsNotFound(err) {
		invDelta = input.Invites
		budDelta = input.Budget
		if err := tx.Grant.Create().
			SetUserID(targetID).
			SetInvites(input.Invites).
			SetBudget(input.Budget).
			SetAmounts(amounts).
			SetEpoch(1).
			Exec(ctx); err != nil {
			rollback()
			return err
		}
	} else if err != nil {
		rollback()
		return err
	} else {
		invDelta = input.Invites - existing.Invites
		budDelta = input.Budget - existing.Budget
		if err := tx.Grant.UpdateOneID(existing.ID).
			SetInvites(input.Invites).
			SetBudget(input.Budget).
			SetAmounts(amounts).
			SetEpoch(existing.Epoch + 1).
			Exec(ctx); err != nil {
			rollback()
			return err
		}
	}

	if err := tx.GrantAudit.Create().
		SetActor(a.Operator.ID).
		SetTarget(targetID).
		SetInviteDelta(invDelta).
		SetBudgetDelta(budDelta).
		SetAction("set").
		SetTrace(platform.Meta(ctx).Trace).
		SetCreated(time.Now().Unix()).
		Exec(ctx); err != nil {
		rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.auditWrite(r, a, platform.ActionGrantManage, 0, "grant", strconv.FormatInt(targetID, 10), nil)
	return platform.Send(w, http.StatusOK, struct{}{}, nil)
}

func (h *handler) deleteOperatorGrant(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if err := platform.CheckAccess(a.Operator, platform.ActionGrantManage, 0); err != nil {
		return err
	}
	if h.s == nil || h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	targetID, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, "")); err != nil {
		h.auditWrite(r, a, platform.ActionGrantManage, 0, "grant", strconv.FormatInt(targetID, 10), err)
		return err
	}

	ctx := r.Context()
	tx, err := h.s.Database.Tx(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	rollback := func() { _ = tx.Rollback() }

	existing, err := tx.Grant.Query().Where(grant.UserIDEQ(targetID)).Only(ctx)
	if ent.IsNotFound(err) {
		rollback()
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	if err != nil {
		rollback()
		return err
	}
	if err := tx.Grant.UpdateOneID(existing.ID).
		SetInvites(0).
		SetBudget(0).
		SetAmounts([]int64{}).
		SetEpoch(existing.Epoch + 1).
		Exec(ctx); err != nil {
		rollback()
		return err
	}
	if err := tx.GrantAudit.Create().
		SetActor(a.Operator.ID).
		SetTarget(targetID).
		SetInviteDelta(-existing.Invites).
		SetBudgetDelta(-existing.Budget).
		SetAction("revoke").
		SetTrace(platform.Meta(ctx).Trace).
		SetCreated(time.Now().Unix()).
		Exec(ctx); err != nil {
		rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.auditWrite(r, a, platform.ActionGrantManage, 0, "grant", strconv.FormatInt(targetID, 10), nil)
	return platform.Send(w, http.StatusOK, struct{}{}, nil)
}

func (h *handler) resolveIssue(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if err := platform.CheckAccess(a.Operator, platform.ActionGrantManage, 0); err != nil {
		return err
	}
	if h.s == nil || h.s.Database == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	op := r.PathValue("operation")
	if !platform.OperationPattern.MatchString(op) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	input, err := platform.DecodeBody[platform.Reconciliation](r)
	if err != nil {
		return err
	}
	if input.CodeID != nil && *input.CodeID <= 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "issue.resolve", 0, "redeem_issue", op, err)
		return err
	}

	ctx := r.Context()
	tx, err := h.s.Database.Tx(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	rollback := func() { _ = tx.Rollback() }

	row, err := tx.Issue.Query().Where(issue.OpEQ(op)).Only(ctx)
	if ent.IsNotFound(err) {
		rollback()
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	if err != nil {
		rollback()
		return err
	}
	if row.State != issueStateUnknown && row.State != issueStatePending {
		rollback()
		return platform.Fail(http.StatusConflict, "operation_unavailable")
	}

	if input.CodeID != nil {
		if err := tx.Issue.UpdateOneID(row.ID).SetState(issueStateIssued).SetCodeID(*input.CodeID).Exec(ctx); err != nil {
			rollback()
			return err
		}
	} else {
		if !row.Refunded {
			if err := refundGrantTx(ctx, tx, row.Actor, row.GrantEpoch, row.Kind, row.Amount); err != nil {
				rollback()
				return err
			}
		}
		if err := tx.Issue.UpdateOneID(row.ID).SetState(issueStateRejected).SetRefunded(true).Exec(ctx); err != nil {
			rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.auditWrite(r, a, "issue.resolve", 0, "redeem_issue", op, nil)
	return platform.Send(w, http.StatusOK, struct{}{}, nil)
}
