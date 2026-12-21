package sitecall

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// SubscriptionWindowProgressView is a single daily/weekly/monthly usage window.
type SubscriptionWindowProgressView struct {
	LimitMicros     int64     `json:"limit_micros"`
	UsedMicros      int64     `json:"used_micros"`
	RemainingMicros int64     `json:"remaining_micros"`
	Percentage      float64   `json:"percentage"`
	WindowStart     time.Time `json:"window_start"`
	ResetsAt        time.Time `json:"resets_at"`
	ResetsInSeconds int64     `json:"resets_in_seconds"`
}

// SubscriptionProgressView is returned by subscriptions.progress.
type SubscriptionProgressView struct {
	ID            int64                           `json:"id"`
	GroupName     string                          `json:"group_name"`
	ExpiresAt     time.Time                       `json:"expires_at"`
	ExpiresInDays int                             `json:"expires_in_days"`
	Daily         *SubscriptionWindowProgressView `json:"daily,omitempty"`
	Weekly        *SubscriptionWindowProgressView `json:"weekly,omitempty"`
	Monthly       *SubscriptionWindowProgressView `json:"monthly,omitempty"`
}

// PaymentDashboardPendingView carries only the live pending order count from
// official payment.dashboard. Monetary totals are served exclusively from the
// center payment_days rollup (credited amount, not gateway pay_amount).
type PaymentDashboardPendingView struct {
	PendingOrders int `json:"pending_orders"`
}

// PaymentRechargeBonusTierView is the allowlisted recharge bonus tier view.
type PaymentRechargeBonusTierView struct {
	MinAmountMicros int64   `json:"min_amount_micros"`
	BonusPercent    float64 `json:"bonus_percent"`
}

// PaymentConfigView is the allowlisted view for payment.config.get.
type PaymentConfigView struct {
	Enabled                       bool                           `json:"enabled"`
	MinAmountMicros               int64                          `json:"min_amount_micros"`
	MaxAmountMicros               int64                          `json:"max_amount_micros"`
	DailyLimitMicros              int64                          `json:"daily_limit_micros"`
	OrderTimeoutMin               int                            `json:"order_timeout_minutes"`
	MaxPendingOrders              int                            `json:"max_pending_orders"`
	EnabledTypes                  []string                       `json:"enabled_payment_types"`
	BalanceDisabled               bool                           `json:"balance_disabled"`
	BalanceRechargeMultiplier     float64                        `json:"balance_recharge_multiplier"`
	SubscriptionUSDToCNYRate      float64                        `json:"subscription_usd_to_cny_rate"`
	RechargeFeeRate               float64                        `json:"recharge_fee_rate"`
	RechargeBonusTiers            []PaymentRechargeBonusTierView `json:"recharge_bonus_tiers"`
	RechargeBonusMode             string                         `json:"recharge_bonus_mode"`
	RechargeBonusNotice           string                         `json:"recharge_bonus_notice"`
	LoadBalanceStrategy           string                         `json:"load_balance_strategy"`
	ProductNamePrefix             string                         `json:"product_name_prefix"`
	ProductNameSuffix             string                         `json:"product_name_suffix"`
	HelpImageURL                  string                         `json:"help_image_url"`
	HelpText                      string                         `json:"help_text"`
	StripePublishableKey          string                         `json:"stripe_publishable_key,omitempty"`
	CancelRateLimitEnabled        bool                           `json:"cancel_rate_limit_enabled"`
	CancelRateLimitMax            int                            `json:"cancel_rate_limit_max"`
	CancelRateLimitWindow         int                            `json:"cancel_rate_limit_window"`
	CancelRateLimitUnit           string                         `json:"cancel_rate_limit_unit"`
	CancelRateLimitMode           string                         `json:"cancel_rate_limit_window_mode"`
	AlipayForceQRCode             bool                           `json:"alipay_force_qrcode"`
	AlipayMobilePrecreateDeepLink bool                           `json:"alipay_mobile_precreate_deep_link"`
}

// PaymentPlanView is the allowlisted subscription plan view.
type PaymentPlanView struct {
	ID                  int64  `json:"id"`
	GroupID             int64  `json:"group_id"`
	GroupName           string `json:"group_name,omitempty"`
	GroupPlatform       string `json:"group_platform,omitempty"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	PriceMicros         int64  `json:"price_micros"`
	OriginalPriceMicros *int64 `json:"original_price_micros,omitempty"`
	ValidityDays        int    `json:"validity_days"`
	ValidityUnit        string `json:"validity_unit"`
	Features            string `json:"features"`
	ProductName         string `json:"product_name"`
	ForSale             bool   `json:"for_sale"`
	SortOrder           int    `json:"sort_order"`
	CreatedAt           string `json:"created_at,omitempty"`
	UpdatedAt           string `json:"updated_at,omitempty"`
}

// PaymentProviderInstanceView is the allowlisted payment provider instance view.
// Sensitive config keys are strictly stripped at the trust boundary; only their
// names appear in ConfiguredSecretKeys so secrets (or ciphertext) never leave Gate/center.
type PaymentProviderInstanceView struct {
	ID                   int64             `json:"id"`
	ProviderKey          string            `json:"provider_key"`
	Name                 string            `json:"name"`
	Config               map[string]string `json:"config"`
	ConfiguredSecretKeys []string          `json:"configured_secret_keys"`
	SupportedTypes       []string          `json:"supported_types"`
	Limits               string            `json:"limits"`
	Enabled              bool              `json:"enabled"`
	RefundEnabled        bool              `json:"refund_enabled"`
	AllowUserRefund      bool              `json:"allow_user_refund"`
	SortOrder            int               `json:"sort_order"`
	PaymentMode          string            `json:"payment_mode"`
}

var providerSensitiveConfigKeys = map[string]bool{
	"pkey":            true,
	"privatekey":      true,
	"publickey":       true,
	"alipaypublickey": true,
	"apiv3key":        true,
	"secretkey":       true,
	"webhooksecret":   true,
	"apikey":          true,
}

func isSensitiveProviderConfigKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return true
	}
	if providerSensitiveConfigKeys[lower] {
		return true
	}
	compact := strings.ReplaceAll(strings.ReplaceAll(lower, "_", ""), "-", "")
	if providerSensitiveConfigKeys[compact] {
		return true
	}
	return strings.Contains(lower, "secret") ||
		strings.Contains(lower, "private") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "token") ||
		strings.Contains(compact, "apikey") ||
		strings.Contains(compact, "pkey")
}

func registerPaymentAdmin(r *Registry) {
	r.MustRegister("subscriptions.delete", mapAck)
	r.MustRegister("subscriptions.progress", mapSubscriptionProgress)
	r.MustRegister("payment.dashboard", mapPaymentDashboard)
	r.MustRegister("payment.config.get", mapPaymentConfig)
	r.MustRegister("payment.config.update", mapAck)
	r.MustRegister("payment.plans.list", mapPaymentPlansList)
	r.MustRegister("payment.plans.create", ubMapData(mapPaymentPlanItem))
	r.MustRegister("payment.plans.update", ubMapData(mapPaymentPlanItem))
	r.MustRegister("payment.plans.delete", mapAck)
	r.MustRegister("payment.providers.list", mapPaymentProvidersList)
	r.MustRegister("payment.providers.create", ubMapData(mapPaymentProviderItem))
	r.MustRegister("payment.providers.update", ubMapData(mapPaymentProviderItem))
	r.MustRegister("payment.providers.delete", mapAck)
}

type officialSubWindowProgress struct {
	LimitUSD        float64   `json:"limit_usd"`
	UsedUSD         float64   `json:"used_usd"`
	RemainingUSD    float64   `json:"remaining_usd"`
	Percentage      float64   `json:"percentage"`
	WindowStart     time.Time `json:"window_start"`
	ResetsAt        time.Time `json:"resets_at"`
	ResetsInSeconds int64     `json:"resets_in_seconds"`
}

func mapSubWindowProgress(src *officialSubWindowProgress) (*SubscriptionWindowProgressView, error) {
	if src == nil {
		return nil, nil
	}
	limit, err := FloatToMicros(src.LimitUSD)
	if err != nil {
		return nil, err
	}
	used, err := FloatToMicros(src.UsedUSD)
	if err != nil {
		return nil, err
	}
	rem, err := FloatToMicros(src.RemainingUSD)
	if err != nil {
		return nil, err
	}
	return &SubscriptionWindowProgressView{
		LimitMicros:     limit,
		UsedMicros:      used,
		RemainingMicros: rem,
		Percentage:      src.Percentage,
		WindowStart:     src.WindowStart,
		ResetsAt:        src.ResetsAt,
		ResetsInSeconds: src.ResetsInSeconds,
	}, nil
}

func mapSubscriptionProgress(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		ID            int64                      `json:"id"`
		GroupName     string                     `json:"group_name"`
		ExpiresAt     time.Time                  `json:"expires_at"`
		ExpiresInDays int                        `json:"expires_in_days"`
		Daily         *officialSubWindowProgress `json:"daily,omitempty"`
		Weekly        *officialSubWindowProgress `json:"weekly,omitempty"`
		Monthly       *officialSubWindowProgress `json:"monthly,omitempty"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if src.ID < 1 {
		return nil, ErrInvalidPayload
	}
	daily, err := mapSubWindowProgress(src.Daily)
	if err != nil {
		return nil, err
	}
	weekly, err := mapSubWindowProgress(src.Weekly)
	if err != nil {
		return nil, err
	}
	monthly, err := mapSubWindowProgress(src.Monthly)
	if err != nil {
		return nil, err
	}
	return SubscriptionProgressView{
		ID:            src.ID,
		GroupName:     src.GroupName,
		ExpiresAt:     src.ExpiresAt,
		ExpiresInDays: src.ExpiresInDays,
		Daily:         daily,
		Weekly:        weekly,
		Monthly:       monthly,
	}, nil
}

func mapPaymentDashboard(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		PendingOrders int `json:"pending_orders"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if src.PendingOrders < 0 {
		return nil, ErrInvalidPayload
	}
	return PaymentDashboardPendingView{
		PendingOrders: src.PendingOrders,
	}, nil
}

func mapPaymentConfig(raw json.RawMessage) (any, error) {
	type wireBonusTier struct {
		MinAmount    float64 `json:"min_amount"`
		BonusPercent float64 `json:"bonus_percent"`
	}
	src, err := DecodeOfficialData[struct {
		Enabled                       bool            `json:"enabled"`
		MinAmount                     float64         `json:"min_amount"`
		MaxAmount                     float64         `json:"max_amount"`
		DailyLimit                    float64         `json:"daily_limit"`
		OrderTimeoutMin               int             `json:"order_timeout_minutes"`
		MaxPendingOrders              int             `json:"max_pending_orders"`
		EnabledTypes                  []string        `json:"enabled_payment_types"`
		BalanceDisabled               bool            `json:"balance_disabled"`
		BalanceRechargeMultiplier     float64         `json:"balance_recharge_multiplier"`
		SubscriptionUSDToCNYRate      float64         `json:"subscription_usd_to_cny_rate"`
		RechargeFeeRate               float64         `json:"recharge_fee_rate"`
		RechargeBonusTiers            []wireBonusTier `json:"recharge_bonus_tiers"`
		RechargeBonusMode             string          `json:"recharge_bonus_mode"`
		RechargeBonusNotice           string          `json:"recharge_bonus_notice"`
		LoadBalanceStrategy           string          `json:"load_balance_strategy"`
		ProductNamePrefix             string          `json:"product_name_prefix"`
		ProductNameSuffix             string          `json:"product_name_suffix"`
		HelpImageURL                  string          `json:"help_image_url"`
		HelpText                      string          `json:"help_text"`
		StripePublishableKey          string          `json:"stripe_publishable_key,omitempty"`
		CancelRateLimitEnabled        bool            `json:"cancel_rate_limit_enabled"`
		CancelRateLimitMax            int             `json:"cancel_rate_limit_max"`
		CancelRateLimitWindow         int             `json:"cancel_rate_limit_window"`
		CancelRateLimitUnit           string          `json:"cancel_rate_limit_unit"`
		CancelRateLimitMode           string          `json:"cancel_rate_limit_window_mode"`
		AlipayForceQRCode             bool            `json:"alipay_force_qrcode"`
		AlipayMobilePrecreateDeepLink bool            `json:"alipay_mobile_precreate_deep_link"`
	}](raw)
	if err != nil {
		return nil, err
	}
	minAmt, err := FloatToMicros(src.MinAmount)
	if err != nil {
		return nil, err
	}
	maxAmt, err := FloatToMicros(src.MaxAmount)
	if err != nil {
		return nil, err
	}
	dailyLimit, err := FloatToMicros(src.DailyLimit)
	if err != nil {
		return nil, err
	}
	bonusTiers := make([]PaymentRechargeBonusTierView, 0, len(src.RechargeBonusTiers))
	for _, tier := range src.RechargeBonusTiers {
		tierMin, tErr := FloatToMicros(tier.MinAmount)
		if tErr != nil {
			return nil, tErr
		}
		bonusTiers = append(bonusTiers, PaymentRechargeBonusTierView{
			MinAmountMicros: tierMin,
			BonusPercent:    tier.BonusPercent,
		})
	}
	bonusMode := src.RechargeBonusMode
	if bonusMode == "" {
		bonusMode = "bonus"
	}
	types := src.EnabledTypes
	if types == nil {
		types = []string{}
	}
	return PaymentConfigView{
		Enabled:                       src.Enabled,
		MinAmountMicros:               minAmt,
		MaxAmountMicros:               maxAmt,
		DailyLimitMicros:              dailyLimit,
		OrderTimeoutMin:               src.OrderTimeoutMin,
		MaxPendingOrders:              src.MaxPendingOrders,
		EnabledTypes:                  types,
		BalanceDisabled:               src.BalanceDisabled,
		BalanceRechargeMultiplier:     src.BalanceRechargeMultiplier,
		SubscriptionUSDToCNYRate:      src.SubscriptionUSDToCNYRate,
		RechargeFeeRate:               src.RechargeFeeRate,
		RechargeBonusTiers:            bonusTiers,
		RechargeBonusMode:             bonusMode,
		RechargeBonusNotice:           src.RechargeBonusNotice,
		LoadBalanceStrategy:           src.LoadBalanceStrategy,
		ProductNamePrefix:             src.ProductNamePrefix,
		ProductNameSuffix:             src.ProductNameSuffix,
		HelpImageURL:                  src.HelpImageURL,
		HelpText:                      src.HelpText,
		StripePublishableKey:          src.StripePublishableKey,
		CancelRateLimitEnabled:        src.CancelRateLimitEnabled,
		CancelRateLimitMax:            src.CancelRateLimitMax,
		CancelRateLimitWindow:         src.CancelRateLimitWindow,
		CancelRateLimitUnit:           src.CancelRateLimitUnit,
		CancelRateLimitMode:           src.CancelRateLimitMode,
		AlipayForceQRCode:             src.AlipayForceQRCode,
		AlipayMobilePrecreateDeepLink: src.AlipayMobilePrecreateDeepLink,
	}, nil
}

type officialPaymentPlan struct {
	ID            int64    `json:"id"`
	GroupID       int64    `json:"group_id"`
	GroupName     string   `json:"group_name,omitempty"`
	GroupPlatform string   `json:"group_platform,omitempty"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Price         float64  `json:"price"`
	OriginalPrice *float64 `json:"original_price,omitempty"`
	ValidityDays  int      `json:"validity_days"`
	ValidityUnit  string   `json:"validity_unit"`
	Features      string   `json:"features"`
	ProductName   string   `json:"product_name"`
	ForSale       bool     `json:"for_sale"`
	SortOrder     int      `json:"sort_order"`
	CreatedAt     string   `json:"created_at,omitempty"`
	UpdatedAt     string   `json:"updated_at,omitempty"`
}

func mapPaymentPlanItem(src officialPaymentPlan) (PaymentPlanView, error) {
	price, err := FloatToMicros(src.Price)
	if err != nil {
		return PaymentPlanView{}, err
	}
	origPrice, err := FloatPtrToMicros(src.OriginalPrice)
	if err != nil {
		return PaymentPlanView{}, err
	}
	return PaymentPlanView{
		ID:                  src.ID,
		GroupID:             src.GroupID,
		GroupName:           src.GroupName,
		GroupPlatform:       src.GroupPlatform,
		Name:                src.Name,
		Description:         src.Description,
		PriceMicros:         price,
		OriginalPriceMicros: origPrice,
		ValidityDays:        src.ValidityDays,
		ValidityUnit:        src.ValidityUnit,
		Features:            src.Features,
		ProductName:         src.ProductName,
		ForSale:             src.ForSale,
		SortOrder:           src.SortOrder,
		CreatedAt:           src.CreatedAt,
		UpdatedAt:           src.UpdatedAt,
	}, nil
}

func mapPaymentPlansList(raw json.RawMessage) (any, error) {
	items, err := DecodeOfficialData[[]officialPaymentPlan](raw)
	if err != nil {
		return nil, err
	}
	out := make([]PaymentPlanView, 0, len(items))
	for _, item := range items {
		mapped, mErr := mapPaymentPlanItem(item)
		if mErr != nil {
			return nil, mErr
		}
		out = append(out, mapped)
	}
	return out, nil
}

type officialPaymentProvider struct {
	ID              int64             `json:"id"`
	ProviderKey     string            `json:"provider_key"`
	Name            string            `json:"name"`
	Config          map[string]string `json:"config"`
	SupportedTypes  []string          `json:"supported_types"`
	Limits          string            `json:"limits"`
	Enabled         bool              `json:"enabled"`
	RefundEnabled   bool              `json:"refund_enabled"`
	AllowUserRefund bool              `json:"allow_user_refund"`
	SortOrder       int               `json:"sort_order"`
	PaymentMode     string            `json:"payment_mode"`
}

func mapPaymentProviderItem(src officialPaymentProvider) (PaymentProviderInstanceView, error) {
	if src.ID < 1 || strings.TrimSpace(src.ProviderKey) == "" {
		return PaymentProviderInstanceView{}, ErrInvalidPayload
	}
	safeConfig := make(map[string]string)
	secretKeys := make([]string, 0)
	for k, val := range src.Config {
		if isSensitiveProviderConfigKey(k) {
			if strings.TrimSpace(val) != "" {
				secretKeys = append(secretKeys, k)
			}
			continue
		}
		safeConfig[k] = val
	}
	sort.Strings(secretKeys)
	types := src.SupportedTypes
	if types == nil {
		types = []string{}
	}
	return PaymentProviderInstanceView{
		ID:                   src.ID,
		ProviderKey:          src.ProviderKey,
		Name:                 src.Name,
		Config:               safeConfig,
		ConfiguredSecretKeys: secretKeys,
		SupportedTypes:       types,
		Limits:               src.Limits,
		Enabled:              src.Enabled,
		RefundEnabled:        src.RefundEnabled,
		AllowUserRefund:      src.AllowUserRefund,
		SortOrder:            src.SortOrder,
		PaymentMode:          src.PaymentMode,
	}, nil
}

func mapPaymentProvidersList(raw json.RawMessage) (any, error) {
	items, err := DecodeOfficialData[[]officialPaymentProvider](raw)
	if err != nil {
		return nil, err
	}
	out := make([]PaymentProviderInstanceView, 0, len(items))
	for _, item := range items {
		mapped, mErr := mapPaymentProviderItem(item)
		if mErr != nil {
			return nil, mErr
		}
		out = append(out, mapped)
	}
	return out, nil
}
