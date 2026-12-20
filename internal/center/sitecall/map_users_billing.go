package sitecall

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

func init() {
	RegisterUsersBilling(DefaultRegistry())
}

// AckView represents an empty success acknowledgment for write endpoints.
type AckView struct{}

// AffectedView is the allowlisted count returned by batch user/affiliate actions.
type AffectedView struct {
	Affected int `json:"affected"`
}

// MigratedKeysView is returned by users.replace_group.
type MigratedKeysView struct {
	MigratedKeys int `json:"migrated_keys"`
}

// BulkCountView is returned by bulk subscription operations.
type BulkCountView struct {
	SuccessCount int `json:"success_count"`
	FailedCount  int `json:"failed_count"`
}

// DeletedCountView is returned by redeem.batch_delete.
type DeletedCountView struct {
	Deleted int `json:"deleted"`
}

// UpdatedCountView is returned by redeem.batch_update.
type UpdatedCountView struct {
	Updated int `json:"updated"`
}

// PageView wraps a paginated list decoded from an official Sub2API response.
type PageView[T any] struct {
	Items []T    `json:"items"`
	Pages *int   `json:"pages"`
	Total *int64 `json:"total"`
}

// AdminUserView is the strictly allowlisted view for admin user endpoints.
// Password hashes, TOTP secrets, and auth tokens are never included.
type AdminUserView struct {
	ID                 int64    `json:"id"`
	Email              string   `json:"email"`
	Username           string   `json:"username"`
	Role               string   `json:"role"`
	Status             string   `json:"status"`
	Balance            *float64 `json:"balance"`
	Concurrency        int      `json:"concurrency"`
	CurrentConcurrency int      `json:"current_concurrency"`
	RPMLimit           int      `json:"rpm_limit"`
	AllowedGroups      []int64  `json:"allowed_groups"`
	RestrictPublic     bool     `json:"restrict_public_groups"`
	Notes              string   `json:"notes"`
	LastUsedAt         *string  `json:"last_used_at,omitempty"`
	CreatedAt          string   `json:"created_at,omitempty"`
}

// AdminGroupMetaView is the strictly allowlisted group metadata view.
type AdminGroupMetaView struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Status      string `json:"status"`
	IsExclusive bool   `json:"is_exclusive"`
}

// BalanceHistoryItemView is a single row from users.balance.history.
type BalanceHistoryItemView struct {
	ID        int64   `json:"id"`
	Type      string  `json:"type"`
	Value     float64 `json:"value"`
	Status    string  `json:"status"`
	Notes     string  `json:"notes"`
	UsedAt    *string `json:"used_at"`
	CreatedAt string  `json:"created_at"`
	Group     *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"group,omitempty"`
}

// APIKeyUpdateResultView is returned by api_keys.update.
type APIKeyUpdateResultView struct {
	AutoGranted bool   `json:"auto_granted_group_access"`
	GroupName   string `json:"granted_group_name,omitempty"`
}

// MaskedUserKeyView is the strictly allowlisted view for users.keys.list.
// Plaintext API keys are masked at the trust boundary so they never leave the mapper.
type MaskedUserKeyView struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Masked      string     `json:"masked"`
	Status      string     `json:"status"`
	GroupID     *int64     `json:"group_id"`
	BatchImage  bool       `json:"batch_image,omitempty"`
	Owner       int64      `json:"user_id"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	Expires     *time.Time `json:"expires_at"`
	LastUsed    *time.Time `json:"last_used_at"`
	LastIP      *string    `json:"last_used_ip"`
	Concurrency int64      `json:"current_concurrency"`
	Limit5h     float64    `json:"rate_limit_5h"`
	Limit1d     float64    `json:"rate_limit_1d"`
	Limit7d     float64    `json:"rate_limit_7d"`
	Usage5h     float64    `json:"usage_5h"`
	Usage1d     float64    `json:"usage_1d"`
	Usage7d     float64    `json:"usage_7d"`
}

// UserAttributeOptionView defines a select option for user attributes.
type UserAttributeOptionView struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// UserAttributeDefView is an allowlisted user attribute definition.
type UserAttributeDefView struct {
	ID          int64                     `json:"id"`
	Name        string                    `json:"name"`
	Key         string                    `json:"key,omitempty"`
	Label       string                    `json:"label,omitempty"`
	Type        string                    `json:"type"`
	Description string                    `json:"description"`
	Required    bool                      `json:"required"`
	Enabled     bool                      `json:"enabled"`
	SortOrder   int                       `json:"sort_order"`
	Options     []UserAttributeOptionView `json:"options"`
}

// UserAttributeValueView is an allowlisted user attribute value entry.
type UserAttributeValueView struct {
	ID    int64  `json:"attribute_id"`
	Value string `json:"value"`
}

// PlatformQuotaView is an allowlisted per-platform quota entry.
type PlatformQuotaView struct {
	Platform     string   `json:"platform"`
	Daily        *float64 `json:"daily_limit_usd"`
	Weekly       *float64 `json:"weekly_limit_usd"`
	Monthly      *float64 `json:"monthly_limit_usd"`
	DailyUsage   float64  `json:"daily_usage_usd"`
	WeeklyUsage  float64  `json:"weekly_usage_usd"`
	MonthlyUsage float64  `json:"monthly_usage_usd"`
}

// PlatformQuotasRespView wraps platform_quotas.
type PlatformQuotasRespView struct {
	Quotas []PlatformQuotaView `json:"platform_quotas"`
}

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

// AffiliateRebateView is the allowlisted affiliate rebate row.
type AffiliateRebateView struct {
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

// AffiliateTransferView is the allowlisted affiliate transfer row.
type AffiliateTransferView struct {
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

// AffiliateOverviewView is the allowlisted affiliate overview view.
type AffiliateOverviewView struct {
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

// AffiliateLookupView is the allowlisted affiliate user search entry.
type AffiliateLookupView struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

// AffiliateWithdrawResultView is returned by affiliates.withdraw.
type AffiliateWithdrawResultView struct {
	LedgerID            int64   `json:"ledger_id"`
	Amount              float64 `json:"amount"`
	AvailableQuotaAfter float64 `json:"available_quota_after"`
}

// PaymentOrderView is the strictly allowlisted payment order view.
type PaymentOrderView struct {
	ID           int64      `json:"id"`
	Amount       float64    `json:"amount"`
	Paid         float64    `json:"pay_amount"`
	Currency     string     `json:"currency"`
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

// PaymentRefundView is returned by refund and refund_query endpoints.
type PaymentRefundView struct {
	Success      bool    `json:"success"`
	RequireForce bool    `json:"require_force"`
	Balance      float64 `json:"balance_deducted"`
	Days         int     `json:"subscription_days_deducted"`
}

// MaskedRedeemCodeView is the strictly allowlisted view for redeem.list and redeem.expire.
// Plaintext codes are ALWAYS masked inside the mapper.
type MaskedRedeemCodeView struct {
	ID           int64   `json:"id"`
	Code         string  `json:"code"`
	Type         string  `json:"type"`
	Value        float64 `json:"value"`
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
	Value        float64 `json:"value"`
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

// MaskAPIKeySecret masks an API key secret, keeping at most the trailing 4 bytes
// when the key is longer than 12 bytes.
func MaskAPIKeySecret(raw string) string {
	if len(raw) > 12 {
		return "••••••••" + raw[len(raw)-4:]
	}
	return "••••••••"
}

// RegisterUsersBilling installs response mappers for all users and billing endpoints.
func RegisterUsersBilling(r *Registry) {
	if r == nil {
		return
	}

	// Users & groups
	r.MustRegister("users.list", mapPage(mapAdminUserItem))
	r.MustRegister("users.get", ubMapData(mapAdminUserItem))
	r.MustRegister("users.create", ubMapData(mapAdminUserItem))
	r.MustRegister("users.update", ubMapData(mapAdminUserItem))
	r.MustRegister("users.delete", mapAck)
	r.MustRegister("users.balance.adjust", ubMapData(mapAdminUserItem))
	r.MustRegister("users.balance.history", mapPageIdentity[BalanceHistoryItemView]())
	r.MustRegister("users.replace_group", mapDataIdentity[MigratedKeysView]())
	r.MustRegister("users.batch_limits", mapDataIdentity[AffectedView]())
	r.MustRegister("users.batch_disable", mapDataIdentity[AffectedView]())
	r.MustRegister("users.batch_enable", mapDataIdentity[AffectedView]())
	r.MustRegister("users.keys.list", mapUserKeysList)
	r.MustRegister("api_keys.update", mapDataIdentity[APIKeyUpdateResultView]())
	r.MustRegister("api_keys.delete", mapAck)
	r.MustRegister("groups.all", mapSliceIdentity[AdminGroupMetaView]())
	r.MustRegister("groups.get", mapDataIdentity[AdminGroupMetaView]())

	// User attributes & platform quotas
	r.MustRegister("user_attrs.list", mapSliceIdentity[UserAttributeDefView]())
	r.MustRegister("user_attrs.create", mapDataIdentity[UserAttributeDefView]())
	r.MustRegister("user_attrs.update", mapDataIdentity[UserAttributeDefView]())
	r.MustRegister("user_attrs.delete", mapAck)
	r.MustRegister("user_attrs.reorder", mapAck)
	r.MustRegister("users.attrs.get", mapSliceIdentity[UserAttributeValueView]())
	r.MustRegister("users.attrs.update", mapSliceIdentity[UserAttributeValueView]())
	r.MustRegister("users.quotas.get", mapPlatformQuotas)
	r.MustRegister("users.quotas.update", mapPlatformQuotas)
	r.MustRegister("users.quotas.reset", mapPlatformQuotas)

	// Subscriptions
	r.MustRegister("subscriptions.list", mapPageIdentity[AdminSubscriptionView]())
	r.MustRegister("subscriptions.assign", mapDataIdentity[AdminSubscriptionView]())
	r.MustRegister("subscriptions.bulk_assign", mapDataIdentity[BulkCountView]())
	r.MustRegister("subscriptions.bulk_action", mapDataIdentity[BulkCountView]())
	r.MustRegister("subscriptions.extend", mapDataIdentity[AdminSubscriptionView]())
	r.MustRegister("subscriptions.reset_quota", mapAck)
	r.MustRegister("subscriptions.revoke", mapAck)
	r.MustRegister("subscriptions.restore", mapAck)

	// Affiliates
	r.MustRegister("affiliates.invites", mapPageIdentity[AffiliateInviteView]())
	r.MustRegister("affiliates.rebates", mapPageIdentity[AffiliateRebateView]())
	r.MustRegister("affiliates.transfers", mapPageIdentity[AffiliateTransferView]())
	r.MustRegister("affiliates.users", mapPageIdentity[AffiliateUserView]())
	r.MustRegister("affiliates.lookup", mapSliceIdentity[AffiliateLookupView]())
	r.MustRegister("affiliates.batch_rate", mapDataIdentity[AffectedView]())
	r.MustRegister("affiliates.overview", mapDataIdentity[AffiliateOverviewView]())
	r.MustRegister("affiliates.withdraw", mapDataIdentity[AffiliateWithdrawResultView]())
	r.MustRegister("affiliates.update", mapAck)
	r.MustRegister("affiliates.clear", mapAck)

	// Payment orders
	r.MustRegister("payment.orders.list", mapPageIdentity[PaymentOrderView]())
	r.MustRegister("payment.orders.get", mapPaymentOrderDetail)
	r.MustRegister("payment.orders.cancel", mapAck)
	r.MustRegister("payment.orders.retry", mapAck)
	r.MustRegister("payment.orders.refund", mapDataIdentity[PaymentRefundView]())
	r.MustRegister("payment.orders.refund_query", mapDataIdentity[PaymentRefundView]())

	// Admin redeem codes
	r.MustRegister("redeem.list", mapPage(mapRedeemItemMasked))
	r.MustRegister("redeem.generate", mapRedeemGenerate)
	r.MustRegister("redeem.create_and_redeem", mapAck)
	r.MustRegister("redeem.expire", ubMapData(mapRedeemItemMasked))
	r.MustRegister("redeem.delete", mapAck)
	r.MustRegister("redeem.batch_delete", mapDataIdentity[DeletedCountView]())
	r.MustRegister("redeem.batch_update", mapDataIdentity[UpdatedCountView]())
}

func mapAck(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return AckView{}, nil
	}
	var env struct {
		Code *int `json:"code"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, ErrInvalidPayload
	}
	if env.Code != nil && *env.Code != 0 {
		return nil, ErrUpstreamEnvelope
	}
	return AckView{}, nil
}

func ubMapData[In, Out any](convert func(In) (Out, error)) MapperFunc {
	return func(raw json.RawMessage) (any, error) {
		src, err := DecodeOfficialData[In](raw)
		if err != nil {
			return nil, err
		}
		return convert(src)
	}
}

func mapDataIdentity[T any]() MapperFunc {
	return func(raw json.RawMessage) (any, error) {
		return DecodeOfficialData[T](raw)
	}
}

func mapSliceIdentity[T any]() MapperFunc {
	return func(raw json.RawMessage) (any, error) {
		items, err := DecodeOfficialData[[]T](raw)
		if err != nil {
			return nil, err
		}
		if items == nil {
			return []T{}, nil
		}
		return items, nil
	}
}

func mapPage[In, Out any](convert func(In) (Out, error)) MapperFunc {
	return func(raw json.RawMessage) (any, error) {
		src, err := DecodeOfficialData[PageView[In]](raw)
		if err != nil {
			return nil, err
		}
		if src.Total != nil && *src.Total < 0 {
			return nil, ErrInvalidPayload
		}
		items := make([]Out, 0, len(src.Items))
		for _, item := range src.Items {
			mapped, err := convert(item)
			if err != nil {
				return nil, err
			}
			items = append(items, mapped)
		}
		return PageView[Out]{Items: items, Pages: src.Pages, Total: src.Total}, nil
	}
}

func mapPageIdentity[T any]() MapperFunc {
	return mapPage(func(item T) (T, error) { return item, nil })
}

type officialAdminUser struct {
	ID                 int64    `json:"id"`
	Email              string   `json:"email"`
	Username           string   `json:"username"`
	Role               string   `json:"role"`
	Status             string   `json:"status"`
	Balance            *float64 `json:"balance"`
	Concurrency        int      `json:"concurrency"`
	CurrentConcurrency int      `json:"current_concurrency"`
	RPMLimit           int      `json:"rpm_limit"`
	AllowedGroups      []int64  `json:"allowed_groups"`
	RestrictPublic     bool     `json:"restrict_public_groups"`
	Notes              string   `json:"notes"`
	LastUsedAt         *string  `json:"last_used_at"`
	CreatedAt          string   `json:"created_at"`
}

func mapAdminUserItem(u officialAdminUser) (AdminUserView, error) {
	if u.ID < 1 || u.Email == "" {
		return AdminUserView{}, ErrInvalidPayload
	}
	role := u.Role
	if role == "" {
		role = "user"
	}
	groups := u.AllowedGroups
	if groups == nil {
		groups = []int64{}
	}
	return AdminUserView{
		ID:                 u.ID,
		Email:              u.Email,
		Username:           u.Username,
		Role:               role,
		Status:             u.Status,
		Balance:            u.Balance,
		Concurrency:        u.Concurrency,
		CurrentConcurrency: u.CurrentConcurrency,
		RPMLimit:           u.RPMLimit,
		AllowedGroups:      groups,
		RestrictPublic:     u.RestrictPublic,
		Notes:              u.Notes,
		LastUsedAt:         u.LastUsedAt,
		CreatedAt:          u.CreatedAt,
	}, nil
}

type officialUserKey struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Key        string `json:"key"`
	Mask       string `json:"mask"`
	Status     string `json:"status"`
	GroupID    *int64 `json:"group_id"`
	BatchGroup *struct {
		Platform string `json:"platform"`
		Enabled  bool   `json:"allow_batch_image_generation"`
	} `json:"group"`
	Owner       int64      `json:"user_id"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	Expires     *time.Time `json:"expires_at"`
	LastUsed    *time.Time `json:"last_used_at"`
	LastIP      *string    `json:"last_used_ip"`
	Concurrency int64      `json:"current_concurrency"`
	Limit5h     float64    `json:"rate_limit_5h"`
	Limit1d     float64    `json:"rate_limit_1d"`
	Limit7d     float64    `json:"rate_limit_7d"`
	Usage5h     float64    `json:"usage_5h"`
	Usage1d     float64    `json:"usage_1d"`
	Usage7d     float64    `json:"usage_7d"`
}

func mapUserKeysList(raw json.RawMessage) (any, error) {
	return mapPage(func(k officialUserKey) (MaskedUserKeyView, error) {
		if k.ID < 1 || k.Name == "" || k.Quota < 0 || k.QuotaUsed < 0 || k.Concurrency < 0 ||
			k.Limit5h < 0 || k.Limit1d < 0 || k.Limit7d < 0 || k.Usage5h < 0 || k.Usage1d < 0 || k.Usage7d < 0 {
			return MaskedUserKeyView{}, ErrInvalidPayload
		}
		masked := k.Mask
		if masked == "" {
			masked = MaskAPIKeySecret(k.Key)
		}
		wl := k.IPWhitelist
		if wl == nil {
			wl = []string{}
		}
		bl := k.IPBlacklist
		if bl == nil {
			bl = []string{}
		}
		return MaskedUserKeyView{
			ID:          k.ID,
			Name:        k.Name,
			Masked:      masked,
			Status:      k.Status,
			GroupID:     k.GroupID,
			BatchImage:  k.BatchGroup != nil && k.BatchGroup.Platform == "gemini" && k.BatchGroup.Enabled,
			Owner:       k.Owner,
			IPWhitelist: wl,
			IPBlacklist: bl,
			Quota:       k.Quota,
			QuotaUsed:   k.QuotaUsed,
			Expires:     k.Expires,
			LastUsed:    k.LastUsed,
			LastIP:      k.LastIP,
			Concurrency: k.Concurrency,
			Limit5h:     k.Limit5h,
			Limit1d:     k.Limit1d,
			Limit7d:     k.Limit7d,
			Usage5h:     k.Usage5h,
			Usage1d:     k.Usage1d,
			Usage7d:     k.Usage7d,
		}, nil
	})(raw)
}

func mapPlatformQuotas(raw json.RawMessage) (any, error) {
	resp, err := DecodeOfficialData[PlatformQuotasRespView](raw)
	if err != nil {
		return nil, err
	}
	if resp.Quotas == nil {
		resp.Quotas = []PlatformQuotaView{}
	}
	return resp, nil
}

func mapPaymentOrderDetail(raw json.RawMessage) (any, error) {
	wrap, err := DecodeOfficialData[struct {
		Order PaymentOrderView `json:"order"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if wrap.Order.ID < 1 {
		return nil, ErrInvalidPayload
	}
	return wrap.Order, nil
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

func mapRedeemItemMasked(row officialRedeemCode) (MaskedRedeemCodeView, error) {
	if row.ID < 1 || row.Type == "" {
		return MaskedRedeemCodeView{}, ErrInvalidPayload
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
		Value:        row.Value,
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
		out = append(out, CreatedRedeemCodeView{
			ID:           item.ID,
			Code:         item.Code,
			Type:         item.Type,
			Value:        item.Value,
			GroupID:      item.GroupID,
			ValidityDays: item.ValidityDays,
			ExpiresAt:    item.ExpiresAt,
		})
	}
	return out, nil
}
