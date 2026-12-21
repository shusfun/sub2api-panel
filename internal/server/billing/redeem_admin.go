package billing

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type adminRedeemCodeView = sitecall.MaskedRedeemCodeView
type createdRedeemCodeView = sitecall.CreatedRedeemCodeView

type redeemCodeStatsView struct {
	Total   int64 `json:"total_codes"`
	Active  int64 `json:"active_codes"`
	Used    int64 `json:"used_codes"`
	Expired int64 `json:"expired_codes"`
}

func maskRedeemCode(raw string) string {
	return sitecall.MaskRedeemCode(raw)
}

func (h *handler) registerRedeemAdminRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/redeem-codes", false, h.listAdminRedeemCodes)
	h.s.Route(mux, "GET /api/admin/redeem-codes/stats", false, h.adminRedeemCodeStats)
	h.s.Route(mux, "GET /api/admin/redeem-codes/export", false, h.exportMaskedRedeemCodes)
	h.s.Route(mux, "POST /api/admin/redeem-codes/generate", false, h.generateAdminRedeemCodes)
	h.s.Route(mux, "POST /api/admin/redeem-codes/create-and-redeem", false, h.createAndRedeemForUser)
	h.s.Route(mux, "POST /api/admin/redeem-codes/{id}/expire", false, h.expireAdminRedeemCode)
	h.s.Route(mux, "DELETE /api/admin/redeem-codes/{id}", false, h.deleteAdminRedeemCode)
	h.s.Route(mux, "POST /api/admin/redeem-codes/batch-delete", false, h.batchDeleteAdminRedeemCodes)
	h.s.Route(mux, "POST /api/admin/redeem-codes/batch-update", false, h.batchUpdateAdminRedeemCodes)
}

// authorizeAdminRedeemWrite requires owner-level grant management so sub-admin
// issuers cannot bypass the center grant ledger via /api/admin/redeem-codes/*.
func (h *handler) authorizeAdminRedeemWrite(r *http.Request, a core.SessionAuth) (int64, error) {
	siteID, err := h.authorizeSite(r, a, platform.ActionGrantManage)
	if err != nil {
		return 0, err
	}
	return siteID, nil
}

func (h *handler) listAdminRedeemCodes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSiteAny(r, a, platform.ActionUserRead, platform.ActionCodeIssue)
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "type", "status", "search", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	rows, err := siteQueryPage(r.Context(), h.s, siteID, "redeem.list", page, params,
		func(row adminRedeemCodeView) (adminRedeemCodeView, error) {
			if row.ID < 1 || row.Type == "" {
				return adminRedeemCodeView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
			}
			row.Code = maskRedeemCode(row.Code)
			return row, nil
		})
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) countRedeemCodes(ctx context.Context, siteID int64, status string) (int64, error) {
	query := url.Values{"page": {"1"}, "page_size": {"1"}}
	if status != "" {
		query.Set("status", status)
	}
	res, err := siteQueryAs[sitecall.PageView[adminRedeemCodeView]](ctx, h.s, siteID, "redeem.list", nil, query)
	if err != nil {
		return 0, err
	}
	if res.Total == nil || *res.Total < 0 {
		return 0, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return *res.Total, nil
}

func (h *handler) adminRedeemCodeStats(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSiteAny(r, a, platform.ActionUserRead, platform.ActionCodeIssue)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var stats redeemCodeStatsView
	// Official /admin/redeem-codes/stats returns constant zeros; aggregate via bounded
	// paginated queries instead. Official unused status is "unused".
	targets := []struct {
		status string
		dest   *int64
	}{
		{"", &stats.Total},
		{"unused", &stats.Active},
		{"used", &stats.Used},
		{"expired", &stats.Expired},
	}

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for _, target := range targets {
		wg.Add(1)
		go func(status string, dest *int64) {
			defer wg.Done()
			count, err := h.countRedeemCodes(ctx, siteID, status)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				errMu.Unlock()
				return
			}
			*dest = count
		}(target.status, target.dest)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return platform.Send(w, http.StatusOK, stats, nil)
}

func validRedeemType(kind string) bool {
	return kind == "balance" || kind == "subscription" || kind == "concurrency" || kind == "invitation"
}

func (h *handler) generateAdminRedeemCodes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeAdminRedeemWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Count              int    `json:"count"`
		Type               string `json:"type"`
		ValueMicros        *int64 `json:"value_micros,omitempty"`
		Quantity           *int64 `json:"quantity,omitempty"`
		GroupID            *int64 `json:"group_id,omitempty"`
		ValidityDays       int    `json:"validity_days,omitempty"`
		ExpiresInDays      *int   `json:"expires_in_days,omitempty"`
		ExpiresAt          string `json:"expires_at,omitempty"`
		BatchType          string `json:"batch_type,omitempty"`
		UnitReceivedMicros *int64 `json:"unit_received_micros,omitempty"`
		BonusMicros        *int64 `json:"bonus_micros,omitempty"`
		Operation          string `json:"operation_id,omitempty"`
		TOTP               string `json:"totp,omitempty"`
	}](r)
	if err != nil || input.Count < 1 || input.Count > 100 || !validRedeemType(input.Type) ||
		input.Type == "balance" && (input.ValueMicros == nil || *input.ValueMicros <= 0 || *input.ValueMicros > fleetstore.MaxBalanceMicros || input.Quantity != nil) ||
		input.Type == "concurrency" && (input.Quantity == nil || *input.Quantity <= 0 || *input.Quantity > 1_000_000 || input.ValueMicros != nil) ||
		(input.Type == "subscription" || input.Type == "invitation") && (input.ValueMicros != nil || input.Quantity != nil && (*input.Quantity < 0 || *input.Quantity > 1_000_000)) ||
		input.Type == "subscription" && (input.GroupID == nil || *input.GroupID < 1 || input.ValidityDays < 1 || input.ValidityDays > 36500) ||
		input.ExpiresInDays != nil && (*input.ExpiresInDays < 1 || *input.ExpiresInDays > 3650) ||
		len(input.Operation) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.ExpiresAt != "" {
		if _, parseErr := time.Parse(time.RFC3339, input.ExpiresAt); parseErr != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	var unitReceived int64
	var bonusMicros int64
	switch input.Type {
	case "balance":
		var ok bool
		unitReceived, ok = fleetstore.ValidateBatchReceived(input.BatchType, input.UnitReceivedMicros, *input.ValueMicros)
		if !ok || (input.BonusMicros != nil && *input.BonusMicros != 0) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	case "invitation":
		if input.BatchType != "" || input.UnitReceivedMicros != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if input.BonusMicros != nil {
			if *input.BonusMicros < 0 || *input.BonusMicros > fleetstore.MaxBalanceMicros {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			bonusMicros = *input.BonusMicros
		}
	default:
		// subscription / concurrency do not register batch type or enter the balance ledger.
		if input.BatchType != "" || input.UnitReceivedMicros != nil || (input.BonusMicros != nil && *input.BonusMicros != 0) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "redeem.generate", siteID, "redeem_code", input.Type, err)
		return err
	}
	body := map[string]any{
		"count": input.Count,
		"type":  input.Type,
	}
	if input.Type == "balance" && input.ValueMicros != nil {
		body["value_micros"] = *input.ValueMicros
	} else if input.Quantity != nil {
		body["quantity"] = *input.Quantity
	} else if input.Type != "invitation" {
		body["quantity"] = int64(0)
	}
	if input.Type == "subscription" && input.GroupID != nil {
		body["group_id"] = *input.GroupID
		body["validity_days"] = input.ValidityDays
	}
	if input.ExpiresInDays != nil {
		body["expires_in_days"] = *input.ExpiresInDays
	}
	if input.ExpiresAt != "" {
		body["expires_at"] = input.ExpiresAt
	}
	// Plaintext codes are returned strictly in this creation response and never stored or logged.
	created, err := siteMutateAs[[]createdRedeemCodeView](r.Context(), h.s, siteID, "redeem.generate", nil, nil, body, input.Operation)
	h.auditWrite(r, a, "redeem.generate", siteID, "redeem_code", input.Type, err)
	if err != nil {
		return err
	}
	for _, item := range created {
		if item.ID < 1 || item.Code == "" {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		h.codeMasks.set(siteID, item.ID, maskRedeemCode(item.Code), time.Now())
	}
	// Register center issues rows for balance and invitation codes only.
	if h.s != nil && h.s.Database != nil && (input.Type == "balance" || input.Type == "invitation") {
		baseOp := strings.TrimSpace(input.Operation)
		if baseOp == "" {
			baseOp = "gen_" + platform.RandomHex(8)
		}
		nowUnix := time.Now().UTC().Unix()
		traceID := platform.Meta(r.Context()).Trace
		for _, item := range created {
			opKey := baseOp + "_" + strconv.FormatInt(item.ID, 10)
			builder := h.s.Database.Issue.Create().
				SetOp(opKey).
				SetActor(a.Operator.ID).
				SetSiteID(siteID).
				SetKind(input.Type).
				SetGrantEpoch(0).
				SetState(issueStateIssued).
				SetCodeID(item.ID).
				SetCreated(nowUnix).
				SetTrace(traceID).
				SetRefunded(false)
			if input.Type == "balance" {
				face := *input.ValueMicros
				builder.
					SetAmount(face / 10_000).
					SetFaceValueMicros(face).
					SetBatchType(input.BatchType).
					SetUnitReceivedMicros(unitReceived)
			} else {
				builder.
					SetAmount(0).
					SetFaceValueMicros(0).
					SetBonusMicros(bonusMicros)
				if bonusMicros > 0 {
					builder.SetBonusStatus(fleetstore.BonusStatusInactive)
				}
			}
			if err := builder.Exec(r.Context()); err != nil {
				slog.Error("issue record write failed after upstream generate; activation will land as unregistered", "site_id", siteID, "error", err)
			}
		}
	}
	platform.WriteJSON(w, http.StatusCreated, struct {
		Codes []createdRedeemCodeView `json:"codes"`
	}{created})
	return nil
}

func (h *handler) createAndRedeemForUser(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeAdminRedeemWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		UserID             int64  `json:"user_id"`
		Type               string `json:"type"`
		ValueMicros        *int64 `json:"value_micros,omitempty"`
		Quantity           *int64 `json:"quantity,omitempty"`
		GroupID            *int64 `json:"group_id,omitempty"`
		ValidityDays       int    `json:"validity_days,omitempty"`
		Notes              string `json:"notes,omitempty"`
		BatchType          string `json:"batch_type,omitempty"`
		UnitReceivedMicros *int64 `json:"unit_received_micros,omitempty"`
		Operation          string `json:"operation_id,omitempty"`
		TOTP               string `json:"totp,omitempty"`
	}](r)
	if err != nil || input.UserID < 1 || !validRedeemType(input.Type) || input.Type == "invitation" ||
		input.Type == "balance" && (input.ValueMicros == nil || *input.ValueMicros <= 0 || *input.ValueMicros > fleetstore.MaxBalanceMicros || input.Quantity != nil) ||
		input.Type == "concurrency" && (input.Quantity == nil || *input.Quantity <= 0 || *input.Quantity > 1_000_000 || input.ValueMicros != nil) ||
		input.Type == "subscription" && (input.ValueMicros != nil || input.GroupID == nil || *input.GroupID < 1 || input.ValidityDays < 1 || input.ValidityDays > 36500 || (input.Quantity != nil && (*input.Quantity <= 0 || *input.Quantity > 1_000_000))) ||
		len(input.Notes) > 255 || len(input.Operation) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	var unitReceived int64
	if input.Type == "balance" {
		var ok bool
		unitReceived, ok = fleetstore.ValidateBatchReceived(input.BatchType, input.UnitReceivedMicros, *input.ValueMicros)
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	} else if input.BatchType != "" || input.UnitReceivedMicros != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "redeem.create_and_redeem", siteID, "site_user", strconv.FormatInt(input.UserID, 10), err)
		return err
	}
	codeToken := "DIRECT-" + strings.ToUpper(platform.RandomHex(8))
	body := map[string]any{
		"code":    codeToken,
		"user_id": input.UserID,
		"type":    input.Type,
		"notes":   input.Notes,
	}
	if input.Type == "balance" && input.ValueMicros != nil {
		body["value_micros"] = *input.ValueMicros
	} else if input.Quantity != nil {
		body["quantity"] = *input.Quantity
	} else {
		body["quantity"] = int64(1)
	}
	if input.Type == "subscription" && input.GroupID != nil {
		body["group_id"] = *input.GroupID
		body["validity_days"] = input.ValidityDays
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "redeem.create_and_redeem", nil, nil, body, input.Operation)
	h.auditWrite(r, a, "redeem.create_and_redeem", siteID, "site_user", strconv.FormatInt(input.UserID, 10), err)
	if err == nil && input.Type == "balance" && h.s != nil && h.s.Database != nil {
		opKey := strings.TrimSpace(input.Operation)
		if opKey == "" {
			opKey = "direct_" + platform.RandomHex(8)
		}
		face := *input.ValueMicros
		rec, conc := fleetstore.ComputeCodeActivationAmounts(input.BatchType, face, unitReceived)
		nowUnix := time.Now().UTC().Unix()
		_ = h.s.Database.BalanceSourceLedger.Create().
			SetEventKey("direct:" + strconv.FormatInt(siteID, 10) + ":" + opKey).
			SetSiteID(siteID).
			SetSourceKind(fleetstore.SourceKindRedeemCode).
			SetEntryType(input.BatchType).
			SetRefTable(fleetstore.RefTableRedeemDirect).
			SetOpID(opKey).
			SetActorID(a.Operator.ID).
			SetTargetUserID(input.UserID).
			SetFaceValueMicros(face).
			SetReceivedMicros(rec).
			SetConcessionMicros(conc).
			SetUnregistered(false).
			SetNotes(strings.TrimSpace(input.Notes)).
			SetOccurredAt(nowUnix).
			SetCreatedAt(nowUnix).
			Exec(r.Context())
	}
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) expireAdminRedeemCode(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeAdminRedeemWrite(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	view, err := siteMutateAs[adminRedeemCodeView](r.Context(), h.s, siteID, "redeem.expire", idParam(id), nil, struct{}{}, "")
	if err == nil {
		view.Code = maskRedeemCode(view.Code)
	}
	h.auditWrite(r, a, "redeem.expire", siteID, "redeem_code", strconv.FormatInt(id, 10), err)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) deleteAdminRedeemCode(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeAdminRedeemWrite(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, "")); err != nil {
		h.auditWrite(r, a, "redeem.delete", siteID, "redeem_code", strconv.FormatInt(id, 10), err)
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "redeem.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "redeem.delete", siteID, "redeem_code", strconv.FormatInt(id, 10), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) batchDeleteAdminRedeemCodes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeAdminRedeemWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs  []int64 `json:"ids"`
		TOTP string  `json:"totp,omitempty"`
	}](r)
	if err != nil || len(input.IDs) == 0 || len(input.IDs) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.IDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "redeem.batch_delete", siteID, "redeem_code", "batch", err)
		return err
	}
	res, err := siteMutateAs[sitecall.DeletedCountView](r.Context(), h.s, siteID, "redeem.batch_delete", nil, nil, struct {
		IDs []int64 `json:"ids"`
	}{IDs: input.IDs}, "")
	h.auditWrite(r, a, "redeem.batch_delete", siteID, "redeem_code", "batch", err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) batchUpdateAdminRedeemCodes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeAdminRedeemWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs    []int64 `json:"ids"`
		Fields struct {
			Status    string          `json:"status,omitempty"`
			Notes     *string         `json:"notes,omitempty"`
			GroupID   json.RawMessage `json:"group_id,omitempty"`
			ExpiresAt json.RawMessage `json:"expires_at,omitempty"`
		} `json:"fields"`
	}](r)
	if err != nil || len(input.IDs) == 0 || len(input.IDs) > 200 ||
		input.Fields.Status != "" && input.Fields.Status != "unused" && input.Fields.Status != "disabled" ||
		input.Fields.Status == "" && input.Fields.Notes == nil && input.Fields.GroupID == nil && input.Fields.ExpiresAt == nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Fields.GroupID != nil && string(input.Fields.GroupID) != "null" {
		var group int64
		if json.Unmarshal(input.Fields.GroupID, &group) != nil || group <= 0 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if input.Fields.ExpiresAt != nil && string(input.Fields.ExpiresAt) != "null" {
		var until time.Time
		if json.Unmarshal(input.Fields.ExpiresAt, &until) != nil || until.IsZero() {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	for _, id := range input.IDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	res, err := siteMutateAs[sitecall.UpdatedCountView](r.Context(), h.s, siteID, "redeem.batch_update", nil, nil, input, "")
	h.auditWrite(r, a, "redeem.batch_update", siteID, "redeem_code", "batch", err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) exportMaskedRedeemCodes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSiteAny(r, a, platform.ActionUserRead, platform.ActionCodeIssue)
	if err != nil {
		return err
	}
	_, params, err := platform.ListQuery(r, "type", "status", "search", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	items := make([]adminRedeemCodeView, 0)
	for offset := 1; offset <= 100; offset++ {
		rows, err := siteQueryPage(r.Context(), h.s, siteID, "redeem.list", offset, params,
			func(row adminRedeemCodeView) (adminRedeemCodeView, error) {
				if row.ID < 1 || row.Type == "" {
					return adminRedeemCodeView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
				}
				row.Code = maskRedeemCode(row.Code)
				return row, nil
			})
		if err != nil {
			return err
		}
		items = append(items, rows.Items...)
		if !rows.More {
			platform.WriteJSON(w, http.StatusOK, items)
			return nil
		}
	}
	return platform.Fail(http.StatusBadRequest, "invalid_input")
}
