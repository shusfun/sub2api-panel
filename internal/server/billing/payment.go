package billing

import (
	"net/http"
	"strconv"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{s: s}
	h.registerPaymentRoutes(mux)
	h.registerPaymentAdminRoutes(mux)
	h.registerRedeemAdminRoutes(mux)
	h.registerRedeemAndGrantRoutes(mux)
	h.registerLedgerRoutes(mux)
}

type handler struct {
	s         *core.Server
	codeMasks issueCodeMaskCache
}

type adminPaymentOrder = sitecall.PaymentOrderView
type paymentRefund = sitecall.PaymentRefundView

const adminOrderPath = "/admin/payment/orders"

func (h *handler) registerPaymentRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api"+adminOrderPath, false, h.adminPaymentOrders)
	h.s.Route(mux, "GET /api"+adminOrderPath+"/{id}", false, h.adminPaymentOrder)
	h.s.Route(mux, "POST /api"+adminOrderPath+"/{id}/{action}", false, h.adminPaymentAction)
	h.s.Route(mux, "POST /api"+adminOrderPath+"/{id}/refund/query", false, h.adminPaymentRefundQuery)
}

func (h *handler) adminPaymentOrders(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "status", "order_type", "payment_type", "user_id", "keyword")
	if err != nil {
		return err
	}
	rows, err := siteQueryPage(r.Context(), h.s, siteID, "payment.orders.list", page, query,
		func(row adminPaymentOrder) (adminPaymentOrder, error) { return row, platform.RequiredID(row.ID) })
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) adminPaymentOrder(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	order, err := siteQueryAs[adminPaymentOrder](r.Context(), h.s, siteID, "payment.orders.get", idParam(id), nil)
	if err == nil && order.ID != id {
		err = platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, order, err)
}

func (h *handler) adminPaymentAction(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	action := r.PathValue("action")
	targetKey := strconv.FormatInt(id, 10)
	switch action {
	case "cancel", "retry":
		endpointID := "payment.orders." + action
		_, err := siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, endpointID, idParam(id), nil, nil, "")
		h.auditWrite(r, a, endpointID, siteID, "payment_order", targetKey, err)
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	case "refund":
		input, err := platform.DecodeBody[struct {
			AmountMicros int64  `json:"amount_micros"`
			Reason       string `json:"reason"`
			Deduct       bool   `json:"deduct_balance"`
			Force        bool   `json:"force"`
			TOTP         string `json:"totp,omitempty"`
		}](r)
		if err != nil {
			return err
		}
		if input.AmountMicros <= 0 || input.AmountMicros > 1_000_000_000*1_000_000 || len(input.Reason) > 500 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
			h.auditWrite(r, a, "payment.orders.refund", siteID, "payment_order", targetKey, err)
			return err
		}
		payload := struct {
			AmountMicros int64  `json:"amount_micros"`
			Reason       string `json:"reason"`
			Deduct       bool   `json:"deduct_balance"`
			Force        bool   `json:"force"`
		}{
			AmountMicros: input.AmountMicros,
			Reason:       input.Reason,
			Deduct:       input.Deduct,
			Force:        input.Force,
		}
		result, err := siteMutateAs[paymentRefund](r.Context(), h.s, siteID, "payment.orders.refund", idParam(id), nil, payload, "")
		h.auditWrite(r, a, "payment.orders.refund", siteID, "payment_order", targetKey, err)
		return platform.Send(w, http.StatusOK, result, err)
	default:
		return platform.Fail(http.StatusNotFound, "not_found")
	}
}

func (h *handler) adminPaymentRefundQuery(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	result, err := siteMutateAs[paymentRefund](r.Context(), h.s, siteID, "payment.orders.refund_query", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "payment.orders.refund_query", siteID, "payment_order", strconv.FormatInt(id, 10), err)
	return platform.Send(w, http.StatusOK, result, err)
}
