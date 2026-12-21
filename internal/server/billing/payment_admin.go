package billing

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const adminPaymentBase = "/admin/payment"

func decodeOptionalDeleteTOTP(r *http.Request) (string, error) {
	if r == nil || r.Body == nil || r.ContentLength == 0 {
		return "", nil
	}
	input, err := platform.DecodeBody[struct {
		TOTP string `json:"totp,omitempty"`
	}](r)
	if err != nil {
		return "", platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	return strings.TrimSpace(input.TOTP), nil
}

func (h *handler) registerPaymentAdminRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api"+adminPaymentBase+"/dashboard", false, h.adminPaymentDashboard)
	h.s.Route(mux, "GET /api"+adminPaymentBase+"/config", false, h.adminPaymentConfigGet)
	h.s.Route(mux, "PUT /api"+adminPaymentBase+"/config", false, h.adminPaymentConfigUpdate)
	h.s.Route(mux, "GET /api"+adminPaymentBase+"/plans", false, h.adminPaymentPlansList)
	h.s.Route(mux, "POST /api"+adminPaymentBase+"/plans", false, h.adminPaymentPlansCreate)
	h.s.Route(mux, "PUT /api"+adminPaymentBase+"/plans/{id}", false, h.adminPaymentPlansUpdate)
	h.s.Route(mux, "DELETE /api"+adminPaymentBase+"/plans/{id}", false, h.adminPaymentPlansDelete)
	h.s.Route(mux, "GET /api"+adminPaymentBase+"/providers", false, h.adminPaymentProvidersList)
	h.s.Route(mux, "POST /api"+adminPaymentBase+"/providers", false, h.adminPaymentProvidersCreate)
	h.s.Route(mux, "PUT /api"+adminPaymentBase+"/providers/{id}", false, h.adminPaymentProvidersUpdate)
	h.s.Route(mux, "DELETE /api"+adminPaymentBase+"/providers/{id}", false, h.adminPaymentProvidersDelete)
}

func finiteNonNeg(v *float64) bool {
	return v == nil || (!math.IsNaN(*v) && !math.IsInf(*v, 0) && *v >= 0)
}

func nonNegInt64(v *int64) bool {
	return v == nil || *v >= 0
}

func nonNegInt(v *int) bool {
	return v == nil || *v >= 0
}

func (h *handler) adminPaymentDashboard(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	params := url.Values{}
	if rawDays := strings.TrimSpace(r.URL.Query().Get("days")); rawDays != "" {
		d, pErr := strconv.Atoi(rawDays)
		if pErr != nil || d < 1 || d > 365 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		params.Set("days", strconv.Itoa(d))
	}
	view, err := siteQueryAs[sitecall.PaymentDashboardView](r.Context(), h.s, siteID, "payment.dashboard", nil, params)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) adminPaymentConfigGet(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	view, err := siteQueryAs[sitecall.PaymentConfigView](r.Context(), h.s, siteID, "payment.config.get", nil, nil)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) adminPaymentConfigUpdate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Enabled                   *bool    `json:"enabled,omitempty"`
		MinAmountMicros           *int64   `json:"min_amount_micros,omitempty"`
		MaxAmountMicros           *int64   `json:"max_amount_micros,omitempty"`
		DailyLimitMicros          *int64   `json:"daily_limit_micros,omitempty"`
		OrderTimeoutMin           *int     `json:"order_timeout_minutes,omitempty"`
		MaxPendingOrders          *int     `json:"max_pending_orders,omitempty"`
		EnabledTypes              []string `json:"enabled_payment_types,omitempty"`
		BalanceDisabled           *bool    `json:"balance_disabled,omitempty"`
		BalanceRechargeMultiplier *float64 `json:"balance_recharge_multiplier,omitempty"`
		SubscriptionUSDToCNYRate  *float64 `json:"subscription_usd_to_cny_rate,omitempty"`
		RechargeFeeRate           *float64 `json:"recharge_fee_rate,omitempty"`
		RechargeBonusTiers        *[]struct {
			MinAmountMicros *int64   `json:"min_amount_micros"`
			BonusPercent    *float64 `json:"bonus_percent"`
		} `json:"recharge_bonus_tiers,omitempty"`
		RechargeBonusMode             *string `json:"recharge_bonus_mode,omitempty"`
		RechargeBonusNotice           *string `json:"recharge_bonus_notice,omitempty"`
		LoadBalanceStrategy           *string `json:"load_balance_strategy,omitempty"`
		ProductNamePrefix             *string `json:"product_name_prefix,omitempty"`
		ProductNameSuffix             *string `json:"product_name_suffix,omitempty"`
		HelpImageURL                  *string `json:"help_image_url,omitempty"`
		HelpText                      *string `json:"help_text,omitempty"`
		CancelRateLimitEnabled        *bool   `json:"cancel_rate_limit_enabled,omitempty"`
		CancelRateLimitMax            *int    `json:"cancel_rate_limit_max,omitempty"`
		CancelRateLimitWindow         *int    `json:"cancel_rate_limit_window,omitempty"`
		CancelRateLimitUnit           *string `json:"cancel_rate_limit_unit,omitempty"`
		CancelRateLimitMode           *string `json:"cancel_rate_limit_window_mode,omitempty"`
		AlipayForceQRCode             *bool   `json:"alipay_force_qrcode,omitempty"`
		AlipayMobilePrecreateDeepLink *bool   `json:"alipay_mobile_precreate_deep_link,omitempty"`
		VisibleMethodAlipaySource     *string `json:"payment_visible_method_alipay_source,omitempty"`
		VisibleMethodWxpaySource      *string `json:"payment_visible_method_wxpay_source,omitempty"`
		VisibleMethodAlipayEnabled    *bool   `json:"payment_visible_method_alipay_enabled,omitempty"`
		VisibleMethodWxpayEnabled     *bool   `json:"payment_visible_method_wxpay_enabled,omitempty"`
		TOTP                          string  `json:"totp,omitempty"`
	}](r)
	if err != nil ||
		!nonNegInt64(input.MinAmountMicros) || !nonNegInt64(input.MaxAmountMicros) || !nonNegInt64(input.DailyLimitMicros) ||
		!finiteNonNeg(input.BalanceRechargeMultiplier) || !finiteNonNeg(input.SubscriptionUSDToCNYRate) || !finiteNonNeg(input.RechargeFeeRate) ||
		!nonNegInt(input.OrderTimeoutMin) || !nonNegInt(input.MaxPendingOrders) ||
		!nonNegInt(input.CancelRateLimitMax) || !nonNegInt(input.CancelRateLimitWindow) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.MinAmountMicros != nil && input.MaxAmountMicros != nil && *input.MaxAmountMicros > 0 && *input.MinAmountMicros > *input.MaxAmountMicros {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	payload := map[string]any{}
	if input.Enabled != nil {
		payload["enabled"] = *input.Enabled
	}
	if input.MinAmountMicros != nil {
		payload["min_amount_micros"] = *input.MinAmountMicros
	}
	if input.MaxAmountMicros != nil {
		payload["max_amount_micros"] = *input.MaxAmountMicros
	}
	if input.DailyLimitMicros != nil {
		payload["daily_limit_micros"] = *input.DailyLimitMicros
	}
	if input.OrderTimeoutMin != nil {
		payload["order_timeout_minutes"] = *input.OrderTimeoutMin
	}
	if input.MaxPendingOrders != nil {
		payload["max_pending_orders"] = *input.MaxPendingOrders
	}
	if input.EnabledTypes != nil {
		payload["enabled_payment_types"] = input.EnabledTypes
	}
	if input.BalanceDisabled != nil {
		payload["balance_disabled"] = *input.BalanceDisabled
	}
	if input.BalanceRechargeMultiplier != nil {
		payload["balance_recharge_multiplier"] = *input.BalanceRechargeMultiplier
	}
	if input.SubscriptionUSDToCNYRate != nil {
		payload["subscription_usd_to_cny_rate"] = *input.SubscriptionUSDToCNYRate
	}
	if input.RechargeFeeRate != nil {
		payload["recharge_fee_rate"] = *input.RechargeFeeRate
	}
	bonusMode := ""
	if input.RechargeBonusMode != nil {
		bonusMode = strings.ToLower(strings.TrimSpace(*input.RechargeBonusMode))
		if bonusMode != "" && bonusMode != "bonus" && bonusMode != "discount" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if bonusMode == "" {
			bonusMode = "bonus"
		}
		payload["recharge_bonus_mode"] = bonusMode
	}
	if input.RechargeBonusNotice != nil {
		if len([]rune(*input.RechargeBonusNotice)) > 10000 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		payload["recharge_bonus_notice"] = strings.TrimSpace(*input.RechargeBonusNotice)
	}
	if input.RechargeBonusTiers != nil {
		if len(*input.RechargeBonusTiers) > 20 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		seen := make(map[int64]struct{}, len(*input.RechargeBonusTiers))
		tiers := make([]map[string]any, 0, len(*input.RechargeBonusTiers))
		for _, tier := range *input.RechargeBonusTiers {
			if tier.MinAmountMicros == nil || tier.BonusPercent == nil {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			minAmt := *tier.MinAmountMicros
			pct := *tier.BonusPercent
			if minAmt < 0 || !finiteNonNeg(tier.BonusPercent) || pct > 1000 || pct != float64(int64(pct)) {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			if bonusMode == "discount" && pct >= 100 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			if _, dup := seen[minAmt]; dup {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			seen[minAmt] = struct{}{}
			tiers = append(tiers, map[string]any{
				"min_amount_micros": minAmt,
				"bonus_percent":     int64(pct),
			})
		}
		payload["recharge_bonus_tiers"] = tiers
	}
	if input.LoadBalanceStrategy != nil {
		payload["load_balance_strategy"] = *input.LoadBalanceStrategy
	}
	if input.ProductNamePrefix != nil {
		payload["product_name_prefix"] = *input.ProductNamePrefix
	}
	if input.ProductNameSuffix != nil {
		payload["product_name_suffix"] = *input.ProductNameSuffix
	}
	if input.HelpImageURL != nil {
		payload["help_image_url"] = *input.HelpImageURL
	}
	if input.HelpText != nil {
		payload["help_text"] = *input.HelpText
	}
	if input.CancelRateLimitEnabled != nil {
		payload["cancel_rate_limit_enabled"] = *input.CancelRateLimitEnabled
	}
	if input.CancelRateLimitMax != nil {
		payload["cancel_rate_limit_max"] = *input.CancelRateLimitMax
	}
	if input.CancelRateLimitWindow != nil {
		payload["cancel_rate_limit_window"] = *input.CancelRateLimitWindow
	}
	if input.CancelRateLimitUnit != nil {
		payload["cancel_rate_limit_unit"] = *input.CancelRateLimitUnit
	}
	if input.CancelRateLimitMode != nil {
		payload["cancel_rate_limit_window_mode"] = *input.CancelRateLimitMode
	}
	if input.AlipayForceQRCode != nil {
		payload["alipay_force_qrcode"] = *input.AlipayForceQRCode
	}
	if input.AlipayMobilePrecreateDeepLink != nil {
		payload["alipay_mobile_precreate_deep_link"] = *input.AlipayMobilePrecreateDeepLink
	}
	if input.VisibleMethodAlipaySource != nil {
		payload["payment_visible_method_alipay_source"] = *input.VisibleMethodAlipaySource
	}
	if input.VisibleMethodWxpaySource != nil {
		payload["payment_visible_method_wxpay_source"] = *input.VisibleMethodWxpaySource
	}
	if input.VisibleMethodAlipayEnabled != nil {
		payload["payment_visible_method_alipay_enabled"] = *input.VisibleMethodAlipayEnabled
	}
	if input.VisibleMethodWxpayEnabled != nil {
		payload["payment_visible_method_wxpay_enabled"] = *input.VisibleMethodWxpayEnabled
	}
	if len(payload) == 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "payment.config.update", siteID, "payment_config", "global", err)
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "payment.config.update", nil, nil, payload, "")
	h.auditWrite(r, a, "payment.config.update", siteID, "payment_config", "global", err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) adminPaymentPlansList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	items, err := siteQueryAs[[]sitecall.PaymentPlanView](r.Context(), h.s, siteID, "payment.plans.list", nil, nil)
	return platform.Send(w, http.StatusOK, items, err)
}

func (h *handler) adminPaymentPlansCreate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		GroupID             int64  `json:"group_id"`
		Name                string `json:"name"`
		Description         string `json:"description,omitempty"`
		PriceMicros         int64  `json:"price_micros"`
		OriginalPriceMicros *int64 `json:"original_price_micros,omitempty"`
		Currency            string `json:"currency,omitempty"`
		ValidityDays        int    `json:"validity_days"`
		ValidityUnit        string `json:"validity_unit,omitempty"`
		Features            string `json:"features,omitempty"`
		ProductName         string `json:"product_name,omitempty"`
		ForSale             bool   `json:"for_sale"`
		SortOrder           int    `json:"sort_order,omitempty"`
		TOTP                string `json:"totp,omitempty"`
	}](r)
	name := strings.TrimSpace(input.Name)
	if err != nil || input.GroupID < 1 || name == "" || len(name) > 120 ||
		input.PriceMicros < 0 || !nonNegInt64(input.OriginalPriceMicros) ||
		input.ValidityDays < 1 || input.ValidityDays > 36500 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "payment.plans.create", siteID, "payment_plan", name, err)
		return err
	}
	payload := map[string]any{
		"group_id":      input.GroupID,
		"name":          name,
		"description":   input.Description,
		"price_micros":  input.PriceMicros,
		"validity_days": input.ValidityDays,
		"for_sale":      input.ForSale,
		"sort_order":    input.SortOrder,
	}
	if input.OriginalPriceMicros != nil {
		payload["original_price_micros"] = *input.OriginalPriceMicros
	}
	if cur := strings.TrimSpace(input.Currency); cur != "" {
		payload["currency"] = cur
	}
	if unit := strings.TrimSpace(input.ValidityUnit); unit != "" {
		payload["validity_unit"] = unit
	}
	if input.Features != "" {
		payload["features"] = input.Features
	}
	if input.ProductName != "" {
		payload["product_name"] = input.ProductName
	}
	view, err := siteMutateAs[sitecall.PaymentPlanView](r.Context(), h.s, siteID, "payment.plans.create", nil, nil, payload, "")
	h.auditWrite(r, a, "payment.plans.create", siteID, "payment_plan", name, err)
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) adminPaymentPlansUpdate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		GroupID             *int64  `json:"group_id,omitempty"`
		Name                *string `json:"name,omitempty"`
		Description         *string `json:"description,omitempty"`
		PriceMicros         *int64  `json:"price_micros,omitempty"`
		OriginalPriceMicros *int64  `json:"original_price_micros,omitempty"`
		Currency            *string `json:"currency,omitempty"`
		ValidityDays        *int    `json:"validity_days,omitempty"`
		ValidityUnit        *string `json:"validity_unit,omitempty"`
		Features            *string `json:"features,omitempty"`
		ProductName         *string `json:"product_name,omitempty"`
		ForSale             *bool   `json:"for_sale,omitempty"`
		SortOrder           *int    `json:"sort_order,omitempty"`
		TOTP                string  `json:"totp,omitempty"`
	}](r)
	if err != nil ||
		(input.GroupID != nil && *input.GroupID < 1) ||
		(input.Name != nil && (strings.TrimSpace(*input.Name) == "" || len(*input.Name) > 120)) ||
		!nonNegInt64(input.PriceMicros) || !nonNegInt64(input.OriginalPriceMicros) ||
		(input.ValidityDays != nil && (*input.ValidityDays < 1 || *input.ValidityDays > 36500)) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	payload := map[string]any{}
	if input.GroupID != nil {
		payload["group_id"] = *input.GroupID
	}
	if input.Name != nil {
		payload["name"] = strings.TrimSpace(*input.Name)
	}
	if input.Description != nil {
		payload["description"] = *input.Description
	}
	if input.PriceMicros != nil {
		payload["price_micros"] = *input.PriceMicros
	}
	if input.OriginalPriceMicros != nil {
		payload["original_price_micros"] = *input.OriginalPriceMicros
	}
	if input.Currency != nil {
		payload["currency"] = strings.TrimSpace(*input.Currency)
	}
	if input.ValidityDays != nil {
		payload["validity_days"] = *input.ValidityDays
	}
	if input.ValidityUnit != nil {
		payload["validity_unit"] = strings.TrimSpace(*input.ValidityUnit)
	}
	if input.Features != nil {
		payload["features"] = *input.Features
	}
	if input.ProductName != nil {
		payload["product_name"] = *input.ProductName
	}
	if input.ForSale != nil {
		payload["for_sale"] = *input.ForSale
	}
	if input.SortOrder != nil {
		payload["sort_order"] = *input.SortOrder
	}
	if len(payload) == 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	targetKey := strconv.FormatInt(id, 10)
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "payment.plans.update", siteID, "payment_plan", targetKey, err)
		return err
	}
	view, err := siteMutateAs[sitecall.PaymentPlanView](r.Context(), h.s, siteID, "payment.plans.update", idParam(id), nil, payload, "")
	h.auditWrite(r, a, "payment.plans.update", siteID, "payment_plan", targetKey, err)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) adminPaymentPlansDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	bodyTOTP, err := decodeOptionalDeleteTOTP(r)
	if err != nil {
		return err
	}
	targetKey := strconv.FormatInt(id, 10)
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, bodyTOTP)); err != nil {
		h.auditWrite(r, a, "payment.plans.delete", siteID, "payment_plan", targetKey, err)
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "payment.plans.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "payment.plans.delete", siteID, "payment_plan", targetKey, err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) adminPaymentProvidersList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	items, err := siteQueryAs[[]sitecall.PaymentProviderInstanceView](r.Context(), h.s, siteID, "payment.providers.list", nil, nil)
	return platform.Send(w, http.StatusOK, items, err)
}

func (h *handler) adminPaymentProvidersCreate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		ProviderKey     string            `json:"provider_key"`
		Name            string            `json:"name"`
		Config          map[string]string `json:"config,omitempty"`
		SupportedTypes  []string          `json:"supported_types,omitempty"`
		Enabled         bool              `json:"enabled"`
		PaymentMode     string            `json:"payment_mode,omitempty"`
		SortOrder       int               `json:"sort_order,omitempty"`
		Limits          string            `json:"limits,omitempty"`
		RefundEnabled   bool              `json:"refund_enabled"`
		AllowUserRefund bool              `json:"allow_user_refund"`
		TOTP            string            `json:"totp,omitempty"`
	}](r)
	pKey := strings.TrimSpace(input.ProviderKey)
	name := strings.TrimSpace(input.Name)
	if err != nil || pKey == "" || len(pKey) > 64 || name == "" || len(name) > 120 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "payment.providers.create", siteID, "payment_provider", name, err)
		return err
	}
	payload := map[string]any{
		"provider_key":      pKey,
		"name":              name,
		"enabled":           input.Enabled,
		"sort_order":        input.SortOrder,
		"refund_enabled":    input.RefundEnabled,
		"allow_user_refund": input.AllowUserRefund,
	}
	if input.Config != nil {
		payload["config"] = input.Config
	}
	if input.SupportedTypes != nil {
		payload["supported_types"] = input.SupportedTypes
	}
	if input.PaymentMode != "" {
		payload["payment_mode"] = input.PaymentMode
	}
	if input.Limits != "" {
		payload["limits"] = input.Limits
	}
	view, err := siteMutateAs[sitecall.PaymentProviderInstanceView](r.Context(), h.s, siteID, "payment.providers.create", nil, nil, payload, "")
	h.auditWrite(r, a, "payment.providers.create", siteID, "payment_provider", name, err)
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) adminPaymentProvidersUpdate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Name            *string           `json:"name,omitempty"`
		Config          map[string]string `json:"config,omitempty"`
		SupportedTypes  []string          `json:"supported_types,omitempty"`
		Enabled         *bool             `json:"enabled,omitempty"`
		PaymentMode     *string           `json:"payment_mode,omitempty"`
		SortOrder       *int              `json:"sort_order,omitempty"`
		Limits          *string           `json:"limits,omitempty"`
		RefundEnabled   *bool             `json:"refund_enabled,omitempty"`
		AllowUserRefund *bool             `json:"allow_user_refund,omitempty"`
		TOTP            string            `json:"totp,omitempty"`
	}](r)
	if err != nil || (input.Name != nil && (strings.TrimSpace(*input.Name) == "" || len(*input.Name) > 120)) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	payload := map[string]any{}
	if input.Name != nil {
		payload["name"] = strings.TrimSpace(*input.Name)
	}
	if input.Config != nil {
		payload["config"] = input.Config
	}
	if input.SupportedTypes != nil {
		payload["supported_types"] = input.SupportedTypes
	}
	if input.Enabled != nil {
		payload["enabled"] = *input.Enabled
	}
	if input.PaymentMode != nil {
		payload["payment_mode"] = *input.PaymentMode
	}
	if input.SortOrder != nil {
		payload["sort_order"] = *input.SortOrder
	}
	if input.Limits != nil {
		payload["limits"] = *input.Limits
	}
	if input.RefundEnabled != nil {
		payload["refund_enabled"] = *input.RefundEnabled
	}
	if input.AllowUserRefund != nil {
		payload["allow_user_refund"] = *input.AllowUserRefund
	}
	if len(payload) == 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	targetKey := strconv.FormatInt(id, 10)
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "payment.providers.update", siteID, "payment_provider", targetKey, err)
		return err
	}
	view, err := siteMutateAs[sitecall.PaymentProviderInstanceView](r.Context(), h.s, siteID, "payment.providers.update", idParam(id), nil, payload, "")
	h.auditWrite(r, a, "payment.providers.update", siteID, "payment_provider", targetKey, err)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) adminPaymentProvidersDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	bodyTOTP, err := decodeOptionalDeleteTOTP(r)
	if err != nil {
		return err
	}
	targetKey := strconv.FormatInt(id, 10)
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, bodyTOTP)); err != nil {
		h.auditWrite(r, a, "payment.providers.delete", siteID, "payment_provider", targetKey, err)
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "payment.providers.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "payment.providers.delete", siteID, "payment_provider", targetKey, err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}
