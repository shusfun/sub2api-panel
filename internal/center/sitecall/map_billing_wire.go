package sitecall

import (
	"encoding/json"
	"time"
)

type officialAdminSubscription struct {
	ID              int64                 `json:"id"`
	UserID          int64                 `json:"user_id"`
	GroupID         int64                 `json:"group_id"`
	Status          string                `json:"status"`
	Expires         time.Time             `json:"expires_at"`
	CreatedAt       string                `json:"created_at"`
	DailyUsageUSD   float64               `json:"daily_usage_usd"`
	WeeklyUsageUSD  float64               `json:"weekly_usage_usd"`
	MonthlyUsageUSD float64               `json:"monthly_usage_usd"`
	Notes           string                `json:"notes"`
	User            *SubscriptionUserRef  `json:"user"`
	Group           *SubscriptionGroupRef `json:"group"`
}

func mapAdminSubscription(src officialAdminSubscription) (AdminSubscriptionView, error) {
	daily, err := FloatToMicros(src.DailyUsageUSD)
	if err != nil {
		return AdminSubscriptionView{}, err
	}
	weekly, err := FloatToMicros(src.WeeklyUsageUSD)
	if err != nil {
		return AdminSubscriptionView{}, err
	}
	monthly, err := FloatToMicros(src.MonthlyUsageUSD)
	if err != nil {
		return AdminSubscriptionView{}, err
	}
	return AdminSubscriptionView{
		ID:                 src.ID,
		UserID:             src.UserID,
		GroupID:            src.GroupID,
		Status:             src.Status,
		Expires:            src.Expires,
		CreatedAt:          src.CreatedAt,
		DailyUsageMicros:   daily,
		WeeklyUsageMicros:  weekly,
		MonthlyUsageMicros: monthly,
		Notes:              src.Notes,
		User:               src.User,
		Group:              src.Group,
	}, nil
}

type officialAffiliateInvite struct {
	InviterID       int64     `json:"inviter_id"`
	InviterEmail    string    `json:"inviter_email"`
	InviterUsername string    `json:"inviter_username"`
	InviteeID       int64     `json:"invitee_id"`
	InviteeEmail    string    `json:"invitee_email"`
	InviteeUsername string    `json:"invitee_username"`
	AffCode         string    `json:"aff_code"`
	TotalRebate     float64   `json:"total_rebate"`
	CreatedAt       time.Time `json:"created_at"`
}

func mapAffiliateInvite(src officialAffiliateInvite) (AffiliateInviteView, error) {
	rebate, err := FloatToMicros(src.TotalRebate)
	if err != nil {
		return AffiliateInviteView{}, err
	}
	return AffiliateInviteView{
		InviterID:         src.InviterID,
		InviterEmail:      src.InviterEmail,
		InviterUsername:   src.InviterUsername,
		InviteeID:         src.InviteeID,
		InviteeEmail:      src.InviteeEmail,
		InviteeUsername:   src.InviteeUsername,
		AffCode:           src.AffCode,
		TotalRebateMicros: rebate,
		CreatedAt:         src.CreatedAt,
	}, nil
}

type officialAffiliateRebate struct {
	OrderID         *int64    `json:"order_id"`
	OutTradeNo      string    `json:"out_trade_no"`
	InviterID       int64     `json:"inviter_id"`
	InviterEmail    string    `json:"inviter_email"`
	InviterUsername string    `json:"inviter_username"`
	InviteeID       *int64    `json:"invitee_id"`
	InviteeEmail    string    `json:"invitee_email"`
	InviteeUsername string    `json:"invitee_username"`
	OrderAmount     *float64  `json:"order_amount"`
	PayAmount       *float64  `json:"pay_amount"`
	RebateAmount    float64   `json:"rebate_amount"`
	PaymentType     string    `json:"payment_type"`
	OrderStatus     string    `json:"order_status"`
	CreatedAt       time.Time `json:"created_at"`
}

func mapAffiliateRebate(src officialAffiliateRebate) (AffiliateRebateView, error) {
	orderMicros, err := FloatPtrToMicros(src.OrderAmount)
	if err != nil {
		return AffiliateRebateView{}, err
	}
	payMicros, err := FloatPtrToMicros(src.PayAmount)
	if err != nil {
		return AffiliateRebateView{}, err
	}
	rebateMicros, err := FloatToMicros(src.RebateAmount)
	if err != nil {
		return AffiliateRebateView{}, err
	}
	return AffiliateRebateView{
		OrderID:            src.OrderID,
		OutTradeNo:         src.OutTradeNo,
		InviterID:          src.InviterID,
		InviterEmail:       src.InviterEmail,
		InviterUsername:    src.InviterUsername,
		InviteeID:          src.InviteeID,
		InviteeEmail:       src.InviteeEmail,
		InviteeUsername:    src.InviteeUsername,
		OrderAmountMicros:  orderMicros,
		PayAmountMicros:    payMicros,
		RebateAmountMicros: rebateMicros,
		PaymentType:        src.PaymentType,
		OrderStatus:        src.OrderStatus,
		CreatedAt:          src.CreatedAt,
	}, nil
}

type officialAffiliateTransfer struct {
	LedgerID            int64     `json:"ledger_id"`
	Action              string    `json:"action"`
	UserID              int64     `json:"user_id"`
	UserEmail           string    `json:"user_email"`
	Username            string    `json:"username"`
	Amount              float64   `json:"amount"`
	AvailableQuotaAfter *float64  `json:"available_quota_after,omitempty"`
	SnapshotAvailable   bool      `json:"snapshot_available"`
	CreatedAt           time.Time `json:"created_at"`
}

func mapAffiliateTransfer(src officialAffiliateTransfer) (AffiliateTransferView, error) {
	amt, err := FloatToMicros(src.Amount)
	if err != nil {
		return AffiliateTransferView{}, err
	}
	after, err := FloatPtrToMicros(src.AvailableQuotaAfter)
	if err != nil {
		return AffiliateTransferView{}, err
	}
	return AffiliateTransferView{
		LedgerID:                  src.LedgerID,
		Action:                    src.Action,
		UserID:                    src.UserID,
		UserEmail:                 src.UserEmail,
		Username:                  src.Username,
		AmountMicros:              amt,
		AvailableQuotaAfterMicros: after,
		SnapshotAvailable:         src.SnapshotAvailable,
		CreatedAt:                 src.CreatedAt,
	}, nil
}

type officialAffiliateOverview struct {
	UserID              int64   `json:"user_id"`
	Email               string  `json:"email"`
	Username            string  `json:"username"`
	AffCode             string  `json:"aff_code"`
	RebateRatePercent   float64 `json:"rebate_rate_percent"`
	InvitedCount        int     `json:"invited_count"`
	RebatedInviteeCount int     `json:"rebated_invitee_count"`
	AvailableQuota      float64 `json:"available_quota"`
	HistoryQuota        float64 `json:"history_quota"`
}

func mapAffiliateOverview(src officialAffiliateOverview) (AffiliateOverviewView, error) {
	avail, err := FloatToMicros(src.AvailableQuota)
	if err != nil {
		return AffiliateOverviewView{}, err
	}
	hist, err := FloatToMicros(src.HistoryQuota)
	if err != nil {
		return AffiliateOverviewView{}, err
	}
	return AffiliateOverviewView{
		UserID:               src.UserID,
		Email:                src.Email,
		Username:             src.Username,
		AffCode:              src.AffCode,
		RebateRatePercent:    src.RebateRatePercent,
		InvitedCount:         src.InvitedCount,
		RebatedInviteeCount:  src.RebatedInviteeCount,
		AvailableQuotaMicros: avail,
		HistoryQuotaMicros:   hist,
	}, nil
}

type officialAffiliateWithdrawResult struct {
	LedgerID            int64   `json:"ledger_id"`
	Amount              float64 `json:"amount"`
	AvailableQuotaAfter float64 `json:"available_quota_after"`
}

func mapAffiliateWithdrawResult(src officialAffiliateWithdrawResult) (AffiliateWithdrawResultView, error) {
	amt, err := FloatToMicros(src.Amount)
	if err != nil {
		return AffiliateWithdrawResultView{}, err
	}
	after, err := FloatToMicros(src.AvailableQuotaAfter)
	if err != nil {
		return AffiliateWithdrawResultView{}, err
	}
	return AffiliateWithdrawResultView{
		LedgerID:                  src.LedgerID,
		AmountMicros:              amt,
		AvailableQuotaAfterMicros: after,
	}, nil
}

type officialPaymentOrder struct {
	ID           int64      `json:"id"`
	Amount       float64    `json:"amount"`
	BonusAmount  float64    `json:"bonus_amount"`
	Paid         float64    `json:"pay_amount"`
	Method       string     `json:"payment_type"`
	Type         string     `json:"order_type"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	PaidAt       *time.Time `json:"paid_at,omitempty"`
	UserID       int64      `json:"user_id"`
	UserEmail    string     `json:"user_email"`
	RefundAmount float64    `json:"refund_amount"`
}

func mapPaymentOrderItem(src officialPaymentOrder) (PaymentOrderView, error) {
	amt, err := FloatToMicros(src.Amount)
	if err != nil {
		return PaymentOrderView{}, err
	}
	bonus, err := FloatToMicros(src.BonusAmount)
	if err != nil {
		return PaymentOrderView{}, err
	}
	paid, err := FloatToMicros(src.Paid)
	if err != nil {
		return PaymentOrderView{}, err
	}
	refund, err := FloatToMicros(src.RefundAmount)
	if err != nil {
		return PaymentOrderView{}, err
	}
	return PaymentOrderView{
		ID:                 src.ID,
		AmountMicros:       amt,
		BonusAmountMicros:  bonus,
		PaidMicros:         paid,
		Method:             src.Method,
		Type:               src.Type,
		Status:             src.Status,
		CreatedAt:          src.CreatedAt,
		ExpiresAt:          src.ExpiresAt,
		PaidAt:             src.PaidAt,
		UserID:             src.UserID,
		UserEmail:          src.UserEmail,
		RefundAmountMicros: refund,
	}, nil
}

func mapPaymentOrderDetail(raw json.RawMessage) (any, error) {
	wrap, err := DecodeOfficialData[struct {
		Order officialPaymentOrder `json:"order"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if wrap.Order.ID < 1 {
		return nil, ErrInvalidPayload
	}
	return mapPaymentOrderItem(wrap.Order)
}

type officialPaymentRefund struct {
	Success      bool    `json:"success"`
	RequireForce bool    `json:"require_force"`
	Balance      float64 `json:"balance_deducted"`
	Days         int     `json:"subscription_days_deducted"`
}

func mapPaymentRefund(src officialPaymentRefund) (PaymentRefundView, error) {
	bal, err := FloatToMicros(src.Balance)
	if err != nil {
		return PaymentRefundView{}, err
	}
	return PaymentRefundView{
		Success:       src.Success,
		RequireForce:  src.RequireForce,
		BalanceMicros: bal,
		Days:          src.Days,
	}, nil
}
