package sitecall

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// SubscriptionWindowProgressView is a single daily/weekly/monthly usage window.
type SubscriptionWindowProgressView struct {
	LimitUSD        float64   `json:"limit_usd"`
	UsedUSD         float64   `json:"used_usd"`
	RemainingUSD    float64   `json:"remaining_usd"`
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

// PaymentDailyStatView is a daily revenue series entry.
type PaymentDailyStatView struct {
	Date   string             `json:"date"`
	Amount map[string]float64 `json:"amount"`
	Count  int                `json:"count"`
}

// PaymentMethodStatView aggregates order volume by payment method.
type PaymentMethodStatView struct {
	Type   string             `json:"type"`
	Amount map[string]float64 `json:"amount"`
	Count  int                `json:"count"`
}

// PaymentTopUserStatView is a top-paying user entry within a currency.
type PaymentTopUserStatView struct {
	UserID int64   `json:"user_id"`
	Email  string  `json:"email"`
	Amount float64 `json:"amount"`
}

// PaymentDashboardView is the allowlisted view for payment.dashboard.
type PaymentDashboardView struct {
	TodayAmount    map[string]float64                  `json:"today_amount"`
	TotalAmount    map[string]float64                  `json:"total_amount"`
	TodayCount     int                                 `json:"today_count"`
	TotalCount     int                                 `json:"total_count"`
	AvgAmount      map[string]float64                  `json:"avg_amount"`
	PendingOrders  int                                 `json:"pending_orders"`
	DailySeries    []PaymentDailyStatView              `json:"daily_series"`
	PaymentMethods []PaymentMethodStatView             `json:"payment_methods"`
	TopUsers       map[string][]PaymentTopUserStatView `json:"top_users"`
}

// PaymentConfigView is the allowlisted view for payment.config.get.
type PaymentConfigView struct {
	Enabled                       bool     `json:"enabled"`
	MinAmount                     float64  `json:"min_amount"`
	MaxAmount                     float64  `json:"max_amount"`
	DailyLimit                    float64  `json:"daily_limit"`
	OrderTimeoutMin               int      `json:"order_timeout_minutes"`
	MaxPendingOrders              int      `json:"max_pending_orders"`
	EnabledTypes                  []string `json:"enabled_payment_types"`
	BalanceDisabled               bool     `json:"balance_disabled"`
	BalanceRechargeMultiplier     float64  `json:"balance_recharge_multiplier"`
	SubscriptionUSDToCNYRate      float64  `json:"subscription_usd_to_cny_rate"`
	RechargeFeeRate               float64  `json:"recharge_fee_rate"`
	LoadBalanceStrategy           string   `json:"load_balance_strategy"`
	ProductNamePrefix             string   `json:"product_name_prefix"`
	ProductNameSuffix             string   `json:"product_name_suffix"`
	HelpImageURL                  string   `json:"help_image_url"`
	HelpText                      string   `json:"help_text"`
	StripePublishableKey          string   `json:"stripe_publishable_key,omitempty"`
	CancelRateLimitEnabled        bool     `json:"cancel_rate_limit_enabled"`
	CancelRateLimitMax            int      `json:"cancel_rate_limit_max"`
	CancelRateLimitWindow         int      `json:"cancel_rate_limit_window"`
	CancelRateLimitUnit           string   `json:"cancel_rate_limit_unit"`
	CancelRateLimitMode           string   `json:"cancel_rate_limit_window_mode"`
	AlipayForceQRCode             bool     `json:"alipay_force_qrcode"`
	AlipayMobilePrecreateDeepLink bool     `json:"alipay_mobile_precreate_deep_link"`
}

// PaymentPlanView is the allowlisted subscription plan view.
type PaymentPlanView struct {
	ID            int64    `json:"id"`
	GroupID       int64    `json:"group_id"`
	GroupName     string   `json:"group_name,omitempty"`
	GroupPlatform string   `json:"group_platform,omitempty"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Price         float64  `json:"price"`
	OriginalPrice *float64 `json:"original_price,omitempty"`
	Currency      string   `json:"currency"`
	ValidityDays  int      `json:"validity_days"`
	ValidityUnit  string   `json:"validity_unit"`
	Features      string   `json:"features"`
	ProductName   string   `json:"product_name"`
	ForSale       bool     `json:"for_sale"`
	SortOrder     int      `json:"sort_order"`
	CreatedAt     string   `json:"created_at,omitempty"`
	UpdatedAt     string   `json:"updated_at,omitempty"`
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
	r.MustRegister("payment.plans.create", mapDataIdentity[PaymentPlanView]())
	r.MustRegister("payment.plans.update", mapDataIdentity[PaymentPlanView]())
	r.MustRegister("payment.plans.delete", mapAck)
	r.MustRegister("payment.providers.list", mapPaymentProvidersList)
	r.MustRegister("payment.providers.create", ubMapData(mapPaymentProviderItem))
	r.MustRegister("payment.providers.update", ubMapData(mapPaymentProviderItem))
	r.MustRegister("payment.providers.delete", mapAck)
}

func mapSubscriptionProgress(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[SubscriptionProgressView](raw)
	if err != nil {
		return nil, err
	}
	if v.ID < 1 {
		return nil, ErrInvalidPayload
	}
	return v, nil
}

func mapPaymentDashboard(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[PaymentDashboardView](raw)
	if err != nil {
		return nil, err
	}
	if v.TodayAmount == nil {
		v.TodayAmount = map[string]float64{}
	}
	if v.TotalAmount == nil {
		v.TotalAmount = map[string]float64{}
	}
	if v.AvgAmount == nil {
		v.AvgAmount = map[string]float64{}
	}
	if v.DailySeries == nil {
		v.DailySeries = []PaymentDailyStatView{}
	} else {
		for i := range v.DailySeries {
			if v.DailySeries[i].Amount == nil {
				v.DailySeries[i].Amount = map[string]float64{}
			}
		}
	}
	if v.PaymentMethods == nil {
		v.PaymentMethods = []PaymentMethodStatView{}
	} else {
		for i := range v.PaymentMethods {
			if v.PaymentMethods[i].Amount == nil {
				v.PaymentMethods[i].Amount = map[string]float64{}
			}
		}
	}
	if v.TopUsers == nil {
		v.TopUsers = map[string][]PaymentTopUserStatView{}
	}
	return v, nil
}

func mapPaymentConfig(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[PaymentConfigView](raw)
	if err != nil {
		return nil, err
	}
	if v.EnabledTypes == nil {
		v.EnabledTypes = []string{}
	}
	return v, nil
}

func mapPaymentPlansList(raw json.RawMessage) (any, error) {
	items, err := DecodeOfficialData[[]PaymentPlanView](raw)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []PaymentPlanView{}, nil
	}
	return items, nil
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
