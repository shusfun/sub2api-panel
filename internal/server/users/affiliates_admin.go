package users

import (
	"net/http"
	"net/url"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type affiliateUser = sitecall.AffiliateUserView
type affiliateInvite = sitecall.AffiliateInviteView
type affiliateRebate = sitecall.AffiliateRebateView
type affiliateTransfer = sitecall.AffiliateTransferView
type affiliateOverview = sitecall.AffiliateOverviewView
type affiliateLookup = sitecall.AffiliateLookupView

func (h *handler) registerAffiliateAdminRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/affiliates/invites", false, affiliateRecords[affiliateInvite](h, "affiliates.invites", func(r affiliateInvite) error { return platform.RequiredID(r.InviterID) }))
	h.s.Route(mux, "GET /api/admin/affiliates/rebates", false, affiliateRecords[affiliateRebate](h, "affiliates.rebates", func(r affiliateRebate) error { return platform.RequiredID(r.InviterID) }))
	h.s.Route(mux, "GET /api/admin/affiliates/transfers", false, affiliateRecords[affiliateTransfer](h, "affiliates.transfers", func(r affiliateTransfer) error { return platform.RequiredID(r.LedgerID) }))
	h.s.Route(mux, "GET /api/admin/affiliates/users", false, affiliateRecords[affiliateUser](h, "affiliates.users", func(r affiliateUser) error { return platform.RequiredID(r.UserID) }))
	h.s.Route(mux, "GET /api/admin/affiliates/users/lookup", false, h.affiliateLookup)
	h.s.Route(mux, "POST /api/admin/affiliates/users/batch-rate", false, h.affiliateBatchRate)
	h.s.Route(mux, "GET /api/admin/affiliates/users/{user}/overview", false, h.affiliateOverview)
	h.s.Route(mux, "POST /api/admin/affiliates/users/{user}/withdraw", false, h.affiliateWithdraw)
	h.s.Route(mux, "PUT /api/admin/affiliates/users/{user}", false, h.affiliateUpdate)
	h.s.Route(mux, "DELETE /api/admin/affiliates/users/{user}", false, h.affiliateClear)
}

func affiliateRecords[T any](h *handler, endpointID string, check func(T) error) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r, "search", "sort_by", "sort_order", "start_at", "end_at", "timezone")
		if err != nil {
			return err
		}
		rows, err := siteQueryPage(r.Context(), h.s, siteID, endpointID, page, params,
			func(row T) (T, error) { return row, check(row) })
		return platform.Send(w, http.StatusOK, rows, err)
	}
}

func (h *handler) affiliateLookup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	keyword := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(keyword) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if keyword == "" {
		return platform.Send(w, http.StatusOK, []affiliateLookup{}, nil)
	}
	rows, err := siteQueryAs[[]affiliateLookup](r.Context(), h.s, siteID, "affiliates.lookup", nil, url.Values{"q": {keyword}})
	if err != nil {
		return err
	}
	items, err := platform.ProjectList(rows, func(row affiliateLookup) (affiliateLookup, error) { return row, platform.RequiredID(row.ID) })
	return platform.Send(w, http.StatusOK, items, err)
}

func (h *handler) affiliateBatchRate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		UserIDs []int64  `json:"user_ids"`
		Rate    *float64 `json:"aff_rebate_rate_percent"`
		Clear   bool     `json:"clear"`
	}](r)
	if err != nil || len(input.UserIDs) == 0 || len(input.UserIDs) > 200 || !input.Clear && (input.Rate == nil || !validRate(*input.Rate)) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.UserIDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if input.Clear {
		input.Rate = nil
	}
	res, err := siteMutateAs[sitecall.AffectedView](r.Context(), h.s, siteID, "affiliates.batch_rate", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "affiliate_batch", "batch_rate", err)
	return platform.Send(w, http.StatusOK, res, err)
}

func validRate(v float64) bool { return v >= 0 && v <= 100 }

func (h *handler) affiliateOverview(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	row, err := siteQueryAs[affiliateOverview](r.Context(), h.s, siteID, "affiliates.overview", idParam(id), nil)
	if err == nil {
		err = platform.RequiredID(row.UserID)
	}
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) affiliateWithdraw(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		AmountMicros int64  `json:"amount_micros"`
		Operation    string `json:"operation_id"`
		TOTP         string `json:"totp,omitempty"`
	}](r)
	if err != nil || input.AmountMicros <= 0 || input.AmountMicros > 1_000_000_000*1_000_000 || input.Operation == "" || len(input.Operation) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "affiliate.withdraw", siteID, "affiliate_user", errTargetID(id), err)
		return err
	}
	res, err := siteMutateAs[sitecall.AffiliateWithdrawResultView](r.Context(), h.s, siteID, "affiliates.withdraw", idParam(id), nil,
		struct {
			AmountMicros int64 `json:"amount_micros"`
		}{input.AmountMicros}, input.Operation)
	h.auditWrite(r, a, "affiliate.withdraw", siteID, "affiliate_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) affiliateUpdate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		AffCode   *string  `json:"aff_code"`
		Rate      *float64 `json:"aff_rebate_rate_percent"`
		ClearRate bool     `json:"clear_rebate_rate"`
	}](r)
	if err != nil || input.AffCode == nil && input.Rate == nil && !input.ClearRate ||
		input.AffCode != nil && (len(*input.AffCode) < 4 || len(*input.AffCode) > 32) ||
		input.Rate != nil && !validRate(*input.Rate) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "affiliates.update", idParam(id), nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "affiliate_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) affiliateClear(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "affiliates.clear", idParam(id), nil, nil, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "affiliate_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}
