package sitecall

import (
	"encoding/json"
	"strings"
	"time"
)

// SubscriptionGroupRef is the embedded group summary on a subscription row.
type SubscriptionGroupRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

// SubscriptionUserRef is the embedded user summary on a subscription row.
type SubscriptionUserRef struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

// AdminSubscriptionView is the allowlisted official subscription payload.
type AdminSubscriptionView struct {
	ID                 int64                 `json:"id"`
	UserID             int64                 `json:"user_id"`
	GroupID            int64                 `json:"group_id"`
	Status             string                `json:"status"`
	Expires            time.Time             `json:"expires_at"`
	CreatedAt          string                `json:"created_at"`
	DailyUsageMicros   int64                 `json:"daily_usage_micros"`
	WeeklyUsageMicros  int64                 `json:"weekly_usage_micros"`
	MonthlyUsageMicros int64                 `json:"monthly_usage_micros"`
	Notes              string                `json:"notes"`
	User               *SubscriptionUserRef  `json:"user"`
	Group              *SubscriptionGroupRef `json:"group"`
}

// AffiliateUserView is the allowlisted affiliate user row.
type AffiliateUserView struct {
	UserID        int64    `json:"user_id"`
	Email         string   `json:"email"`
	Username      string   `json:"username"`
	AffCode       string   `json:"aff_code"`
	AffCodeCustom bool     `json:"aff_code_custom"`
	RatePercent   *float64 `json:"aff_rebate_rate_percent,omitempty"`
	AffCount      int      `json:"aff_count"`
}

// AffiliateInviteView is the allowlisted affiliate invite row.
type AffiliateInviteView struct {
	InviterID         int64     `json:"inviter_id"`
	InviterEmail      string    `json:"inviter_email"`
	InviterUsername   string    `json:"inviter_username"`
	InviteeID         int64     `json:"invitee_id"`
	InviteeEmail      string    `json:"invitee_email"`
	InviteeUsername   string    `json:"invitee_username"`
	AffCode           string    `json:"aff_code"`
	TotalRebateMicros int64     `json:"total_rebate_micros"`
	CreatedAt         time.Time `json:"created_at"`
}

// AffiliateRebateView is the allowlisted affiliate rebate row.
// All monetary fields are unified to credited wallet micro-units displayed as "$".
type AffiliateRebateView struct {
	OrderID            *int64    `json:"order_id"`
	OutTradeNo         string    `json:"out_trade_no"`
	InviterID          int64     `json:"inviter_id"`
	InviterEmail       string    `json:"inviter_email"`
	InviterUsername    string    `json:"inviter_username"`
	InviteeID          *int64    `json:"invitee_id"`
	InviteeEmail       string    `json:"invitee_email"`
	InviteeUsername    string    `json:"invitee_username"`
	OrderAmountMicros  *int64    `json:"order_amount_micros"`
	PayAmountMicros    *int64    `json:"pay_amount_micros"`
	RebateAmountMicros int64     `json:"rebate_amount_micros"`
	PaymentType        string    `json:"payment_type"`
	OrderStatus        string    `json:"order_status"`
	CreatedAt          time.Time `json:"created_at"`
}

// AffiliateTransferView is the allowlisted affiliate transfer row.
type AffiliateTransferView struct {
	LedgerID                  int64     `json:"ledger_id"`
	Action                    string    `json:"action"`
	UserID                    int64     `json:"user_id"`
	UserEmail                 string    `json:"user_email"`
	Username                  string    `json:"username"`
	AmountMicros              int64     `json:"amount_micros"`
	AvailableQuotaAfterMicros *int64    `json:"available_quota_after_micros,omitempty"`
	SnapshotAvailable         bool      `json:"snapshot_available"`
	CreatedAt                 time.Time `json:"created_at"`
}

// AffiliateOverviewView is the allowlisted affiliate overview view.
type AffiliateOverviewView struct {
	UserID               int64   `json:"user_id"`
	Email                string  `json:"email"`
	Username             string  `json:"username"`
	AffCode              string  `json:"aff_code"`
	RebateRatePercent    float64 `json:"rebate_rate_percent"`
	InvitedCount         int     `json:"invited_count"`
	RebatedInviteeCount  int     `json:"rebated_invitee_count"`
	AvailableQuotaMicros int64   `json:"available_quota_micros"`
	HistoryQuotaMicros   int64   `json:"history_quota_micros"`
}

// AffiliateLookupView is the allowlisted affiliate user search entry.
type AffiliateLookupView struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

// AffiliateWithdrawResultView is returned by affiliates.withdraw.
type AffiliateWithdrawResultView struct {
	LedgerID                  int64 `json:"ledger_id"`
	AmountMicros              int64 `json:"amount_micros"`
	AvailableQuotaAfterMicros int64 `json:"available_quota_after_micros"`
}

// PaymentOrderView is the strictly allowlisted payment order view.
// AmountMicros is the credited wallet amount (including multiplier and bonus);
// BonusAmountMicros is the bonus portion; PaidMicros is the gateway payment amount;
// RefundAmountMicros follows the credited amount scale.
type PaymentOrderView struct {
	ID                 int64      `json:"id"`
	AmountMicros       int64      `json:"amount_micros"`
	BonusAmountMicros  int64      `json:"bonus_amount_micros"`
	PaidMicros         int64      `json:"pay_amount_micros"`
	Method             string     `json:"payment_type"`
	Type               string     `json:"order_type"`
	Status             string     `json:"status"`
	CreatedAt          time.Time  `json:"created_at"`
	ExpiresAt          time.Time  `json:"expires_at"`
	PaidAt             *time.Time `json:"paid_at,omitempty"`
	UserID             int64      `json:"user_id"`
	UserEmail          string     `json:"user_email"`
	RefundAmountMicros int64      `json:"refund_amount_micros"`
}

// PaymentRefundView is returned by refund and refund_query endpoints.
type PaymentRefundView struct {
	Success       bool  `json:"success"`
	RequireForce  bool  `json:"require_force"`
	BalanceMicros int64 `json:"balance_deducted_micros"`
	Days          int   `json:"subscription_days_deducted"`
}

// MaskedRedeemCodeView is the strictly allowlisted view for redeem.list and redeem.expire.
// Plaintext codes are ALWAYS masked inside the mapper.
// Monetary balance codes populate value_micros; non-monetary codes populate quantity.
type MaskedRedeemCodeView struct {
	ID           int64   `json:"id"`
	Code         string  `json:"code"`
	Type         string  `json:"type"`
	ValueMicros  *int64  `json:"value_micros,omitempty"`
	Quantity     *int64  `json:"quantity,omitempty"`
	Status       string  `json:"status"`
	UsedBy       *int64  `json:"used_by"`
	UsedEmail    string  `json:"used_email,omitempty"`
	UsedAt       *string `json:"used_at,omitempty"`
	CreatedAt    string  `json:"created_at"`
	ExpiresAt    *string `json:"expires_at,omitempty"`
	Notes        string  `json:"notes,omitempty"`
	GroupID      *int64  `json:"group_id,omitempty"`
	GroupName    string  `json:"group_name,omitempty"`
	ValidityDays int     `json:"validity_days,omitempty"`
}

// CreatedRedeemCodeView is returned strictly on redeem.generate creation responses.
type CreatedRedeemCodeView struct {
	ID           int64   `json:"id"`
	Code         string  `json:"code"`
	Type         string  `json:"type"`
	ValueMicros  *int64  `json:"value_micros,omitempty"`
	Quantity     *int64  `json:"quantity,omitempty"`
	GroupID      *int64  `json:"group_id,omitempty"`
	ValidityDays int     `json:"validity_days,omitempty"`
	ExpiresAt    *string `json:"expires_at,omitempty"`
}

// MaskRedeemCode masks redeem code plaintext, keeping at most the trailing 4 characters
// when the code is longer than 8 runes.
func MaskRedeemCode(raw string) string {
	runes := []rune(strings.TrimSpace(raw))
	if len(runes) > 8 {
		return "••••••••" + string(runes[len(runes)-4:])
	}
	return "••••••••"
}

func registerBilling(r *Registry) {
	// Subscriptions
	r.MustRegister("subscriptions.list", mapPage(mapAdminSubscription))
	r.MustRegister("subscriptions.assign", ubMapData(mapAdminSubscription))
	r.MustRegister("subscriptions.bulk_assign", mapDataIdentity[BulkCountView]())
	r.MustRegister("subscriptions.bulk_action", mapDataIdentity[BulkCountView]())
	r.MustRegister("subscriptions.extend", ubMapData(mapAdminSubscription))
	r.MustRegister("subscriptions.reset_quota", mapAck)
	r.MustRegister("subscriptions.revoke", mapAck)
	r.MustRegister("subscriptions.restore", mapAck)

	// Affiliates
	r.MustRegister("affiliates.invites", mapPage(mapAffiliateInvite))
	r.MustRegister("affiliates.rebates", mapPage(mapAffiliateRebate))
	r.MustRegister("affiliates.transfers", mapPage(mapAffiliateTransfer))
	r.MustRegister("affiliates.users", mapPageIdentity[AffiliateUserView]())
	r.MustRegister("affiliates.lookup", mapSliceIdentity[AffiliateLookupView]())
	r.MustRegister("affiliates.batch_rate", mapDataIdentity[AffectedView]())
	r.MustRegister("affiliates.overview", ubMapData(mapAffiliateOverview))
	r.MustRegister("affiliates.withdraw", ubMapData(mapAffiliateWithdrawResult))
	r.MustRegister("affiliates.update", mapAck)
	r.MustRegister("affiliates.clear", mapAck)

	// Payment orders
	r.MustRegister("payment.orders.list", mapPage(mapPaymentOrderItem))
	r.MustRegister("payment.orders.get", mapPaymentOrderDetail)
	r.MustRegister("payment.orders.cancel", mapAck)
	r.MustRegister("payment.orders.retry", mapAck)
	r.MustRegister("payment.orders.refund", ubMapData(mapPaymentRefund))
	r.MustRegister("payment.orders.refund_query", ubMapData(mapPaymentRefund))

	// Admin redeem codes
	r.MustRegister("redeem.list", mapPage(mapRedeemItemMasked))
	r.MustRegister("redeem.generate", mapRedeemGenerate)
	r.MustRegister("redeem.create_and_redeem", mapAck)
	r.MustRegister("redeem.expire", ubMapData(mapRedeemItemMasked))
	r.MustRegister("redeem.delete", mapAck)
	r.MustRegister("redeem.batch_delete", mapDataIdentity[DeletedCountView]())
	r.MustRegister("redeem.batch_update", mapDataIdentity[UpdatedCountView]())

	registerPaymentAdmin(r)
}

type officialRedeemCode struct {
	ID           int64   `json:"id"`
	Code         string  `json:"code"`
	Type         string  `json:"type"`
	Value        float64 `json:"value"`
	Status       string  `json:"status"`
	UsedBy       *int64  `json:"used_by"`
	UsedAt       *string `json:"used_at"`
	CreatedAt    string  `json:"created_at"`
	ExpiresAt    *string `json:"expires_at"`
	Notes        string  `json:"notes"`
	GroupID      *int64  `json:"group_id"`
	ValidityDays int     `json:"validity_days"`
	User         *struct {
		ID    int64  `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
	Group *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"group"`
}

// IsNonMonetaryRedeemType reports whether a redeem_codes.type value stores a
// discrete count (concurrency delta, subscription validity, invitation seat)
// rather than a USD balance amount.
func IsNonMonetaryRedeemType(kind string) bool {
	k := strings.ToLower(strings.TrimSpace(kind))
	return strings.Contains(k, "concurrency") || k == "subscription" || k == "payment_subscription" || k == "invitation"
}

func splitRedeemValue(kind string, raw float64) (valueMicros *int64, qty *int64, err error) {
	if IsNonMonetaryRedeemType(kind) {
		q, err := FloatToInt64Quantity(raw)
		if err != nil {
			return nil, nil, err
		}
		return nil, &q, nil
	}
	m, err := FloatToMicros(raw)
	if err != nil {
		return nil, nil, err
	}
	return &m, nil, nil
}

func mapRedeemItemMasked(row officialRedeemCode) (MaskedRedeemCodeView, error) {
	if row.ID < 1 || row.Type == "" {
		return MaskedRedeemCodeView{}, ErrInvalidPayload
	}
	valMicros, qty, err := splitRedeemValue(row.Type, row.Value)
	if err != nil {
		return MaskedRedeemCodeView{}, err
	}
	email := ""
	usedBy := row.UsedBy
	if row.User != nil {
		if usedBy == nil && row.User.ID > 0 {
			uid := row.User.ID
			usedBy = &uid
		}
		email = row.User.Email
	}
	groupName := ""
	groupID := row.GroupID
	if row.Group != nil {
		if groupID == nil && row.Group.ID > 0 {
			gid := row.Group.ID
			groupID = &gid
		}
		groupName = row.Group.Name
	}
	return MaskedRedeemCodeView{
		ID:           row.ID,
		Code:         MaskRedeemCode(row.Code),
		Type:         row.Type,
		ValueMicros:  valMicros,
		Quantity:     qty,
		Status:       row.Status,
		UsedBy:       usedBy,
		UsedEmail:    email,
		UsedAt:       row.UsedAt,
		CreatedAt:    row.CreatedAt,
		ExpiresAt:    row.ExpiresAt,
		Notes:        row.Notes,
		GroupID:      groupID,
		GroupName:    groupName,
		ValidityDays: row.ValidityDays,
	}, nil
}

func mapRedeemGenerate(raw json.RawMessage) (any, error) {
	rows, err := DecodeOfficialData[[]officialRedeemCode](raw)
	if err != nil {
		return nil, err
	}
	out := make([]CreatedRedeemCodeView, 0, len(rows))
	for _, item := range rows {
		if item.ID < 1 || item.Code == "" || item.Type == "" {
			return nil, ErrInvalidPayload
		}
		valMicros, qty, err := splitRedeemValue(item.Type, item.Value)
		if err != nil {
			return nil, err
		}
		out = append(out, CreatedRedeemCodeView{
			ID:           item.ID,
			Code:         item.Code,
			Type:         item.Type,
			ValueMicros:  valMicros,
			Quantity:     qty,
			GroupID:      item.GroupID,
			ValidityDays: item.ValidityDays,
			ExpiresAt:    item.ExpiresAt,
		})
	}
	return out, nil
}
