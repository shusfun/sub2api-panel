package users

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) adjustAdminUserBalance(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		BalanceMicros  *int64 `json:"balance_micros"`
		Operation      string `json:"operation"`
		Source         string `json:"source"`
		ReceivedMicros *int64 `json:"received_micros,omitempty"`
		Notes          string `json:"notes,omitempty"`
		TOTP           string `json:"totp,omitempty"`
	}](r)
	if err != nil || input.BalanceMicros == nil ||
		*input.BalanceMicros < 0 || *input.BalanceMicros > maxUserBalanceMicros || len(input.Notes) > 255 ||
		(input.Operation != "add" && input.Operation != "subtract" && input.Operation != "set") ||
		(input.Operation != "set" && *input.BalanceMicros == 0) ||
		!fleetstore.ValidAdjustSource(input.Source) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}

	var signedDelta, recMicros, concMicros int64
	needLedger := true
	switch input.Operation {
	case "add":
		signedDelta = *input.BalanceMicros
		var ok bool
		recMicros, concMicros, ok = fleetstore.ComputeAdjustLedgerAmounts(input.Source, signedDelta, input.ReceivedMicros)
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	case "subtract":
		signedDelta = -*input.BalanceMicros
		var ok bool
		recMicros, concMicros, ok = fleetstore.ComputeAdjustLedgerAmounts(input.Source, signedDelta, input.ReceivedMicros)
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	case "set":
		before, getErr := siteQueryAs[adminUserView](r.Context(), h.s, siteID, "users.get", idParam(id), nil)
		if getErr != nil {
			return getErr
		}
		if before.BalanceMicros == nil {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		signedDelta = *input.BalanceMicros - *before.BalanceMicros
		if signedDelta == 0 {
			needLedger = false
		} else {
			var ok bool
			recMicros, concMicros, ok = fleetstore.ComputeAdjustLedgerAmounts(input.Source, signedDelta, input.ReceivedMicros)
			if !ok {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
	}

	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "user.balance_adjust", siteID, "site_user", errTargetID(id), err)
		return err
	}
	opID := "adj_" + platform.RandomHex(10)
	payload := struct {
		BalanceMicros int64  `json:"balance_micros"`
		Operation     string `json:"operation"`
		Notes         string `json:"notes,omitempty"`
	}{
		BalanceMicros: *input.BalanceMicros,
		Operation:     input.Operation,
		Notes:         input.Notes,
	}
	view, err := siteMutateAs[adminUserView](r.Context(), h.s, siteID, "users.balance.adjust", idParam(id), nil, payload, opID)
	h.auditWrite(r, a, "user.balance_adjust", siteID, "site_user", errTargetID(id), err)
	if err == nil && needLedger && h.s != nil && h.s.Database != nil {
		siteKey := h.resolveResponseSiteKey(r.Context(), r, siteID)
		if siteKey == "" {
			siteKey = "site-" + errTargetID(siteID)
		}
		nowUnix := time.Now().UTC().Unix()
		create := h.s.Database.BalanceSourceLedger.Create().
			SetEventKey(fleetstore.AdjustEventKey(siteKey, opID)).
			SetSiteID(siteID).
			SetSourceKind(fleetstore.SourceKindAdminAdjust).
			SetEntryType(input.Source).
			SetRefTable(fleetstore.RefTableAdminAdjust).
			SetOpID(opID).
			SetTargetUserID(id).
			SetFaceValueMicros(signedDelta).
			SetReceivedMicros(recMicros).
			SetConcessionMicros(concMicros).
			SetUnregistered(false).
			SetNotes(strings.TrimSpace(input.Notes)).
			SetOccurredAt(nowUnix).
			SetCreatedAt(nowUnix)
		if a.Operator.ID > 0 {
			create.SetActorID(a.Operator.ID)
		}
		if err := create.Exec(r.Context()); err != nil {
			slog.Error("balance source ledger write failed after upstream adjust", "site_id", siteID, "op_id", opID, "error", err)
		}
	}
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) adminUserBalanceHistory(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "type")
	if err != nil {
		return err
	}
	rows, err := siteQueryPageWithPath(r.Context(), h.s, siteID, "users.balance.history", idParam(id), page, params,
		func(item balanceHistoryRow) (balanceHistoryRow, error) {
			if item.ID < 1 {
				return balanceHistoryRow{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
			}
			return item, nil
		})
	return platform.Send(w, http.StatusOK, rows, err)
}
