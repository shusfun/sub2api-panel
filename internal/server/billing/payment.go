package billing

import (
	"fmt"
	"net/http"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{s: s}
	h.registerPaymentRoutes(mux)
	h.registerRedeemAdminRoutes(mux)
	h.registerRedeemAndGrantRoutes(mux)
	h.registerLedgerRoutes(mux)
}

type handler struct {
	s *core.Server
}

type paymentOrder struct {
	ID        int64      `json:"id"`
	Amount    float64    `json:"amount"`
	Paid      float64    `json:"pay_amount"`
	Currency  string     `json:"currency"`
	Method    string     `json:"payment_type"`
	Type      string     `json:"order_type"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	PaidAt    *time.Time `json:"paid_at,omitempty"`
}

type adminPaymentOrder struct {
	paymentOrder
	UserID       int64   `json:"user_id"`
	UserEmail    string  `json:"user_email"`
	RefundAmount float64 `json:"refund_amount"`
}

type paymentRefund struct {
	Success      bool    `json:"success"`
	RequireForce bool    `json:"require_force"`
	Balance      float64 `json:"balance_deducted"`
	Days         int     `json:"subscription_days_deducted"`
}

const adminOrderPath = "/admin/payment/orders"

func (h *handler) registerPaymentRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api"+adminOrderPath, true, h.adminPaymentOrders)
	h.s.Route(mux, "GET /api"+adminOrderPath+"/{id}", true, h.adminPaymentOrder)
	h.s.Route(mux, "POST /api"+adminOrderPath+"/{id}/{action}", true, h.adminPaymentAction)
	h.s.Route(mux, "POST /api"+adminOrderPath+"/{id}/refund/query", true, h.adminPaymentRefundQuery)
}

func (h *handler) adminPaymentOrders(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	page, query, err := platform.ListQuery(r, "status", "order_type", "payment_type", "user_id", "keyword")
	if err != nil {
		return err
	}
	rows, err := core.QueryPage(r.Context(), h.s.Upstream, a.Tokens.Access, adminOrderPath, page, query,
		func(row adminPaymentOrder) (adminPaymentOrder, error) { return row, platform.RequiredID(row.ID) })
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) adminPaymentOrder(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := platform.Upstream[struct {
		Order adminPaymentOrder `json:"order"`
	}](r.Context(), h.s.Upstream, http.MethodGet, fmt.Sprintf("%s/%d", adminOrderPath, id), a.Tokens.Access, "", "", nil)
	if err == nil && row.Order.ID != id {
		err = platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, row.Order, err)
}

func (h *handler) adminPaymentAction(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	action := r.PathValue("action")
	path := fmt.Sprintf("%s/%d/%s", adminOrderPath, id, action)
	switch action {
	case "cancel", "retry":
		result, err := platform.Upstream[struct{}](r.Context(), h.s.Upstream, http.MethodPost, path, a.Tokens.Access, "", "", nil)
		return platform.Send(w, http.StatusOK, result, err)
	case "refund":
		input, err := platform.DecodeBody[struct {
			Amount float64 `json:"amount"`
			Reason string  `json:"reason"`
			Deduct bool    `json:"deduct_balance"`
			Force  bool    `json:"force"`
		}](r)
		if err != nil {
			return err
		}
		if input.Amount <= 0 || input.Amount > 1e9 || len(input.Reason) > 500 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		result, err := platform.Upstream[paymentRefund](r.Context(), h.s.Upstream, http.MethodPost, path, a.Tokens.Access, "", "", input)
		return platform.Send(w, http.StatusOK, result, err)
	default:
		return platform.Fail(http.StatusNotFound, "not_found")
	}
}

func (h *handler) adminPaymentRefundQuery(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	result, err := platform.Upstream[paymentRefund](r.Context(), h.s.Upstream, http.MethodPost,
		fmt.Sprintf("%s/%d/refund/query", adminOrderPath, id), a.Tokens.Access, "", "", nil)
	return platform.Send(w, http.StatusOK, result, err)
}
