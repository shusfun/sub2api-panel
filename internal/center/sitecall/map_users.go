package sitecall

import (
	"encoding/json"
	"math"
	"strings"
	"time"
)

func init() {
	RegisterUsersBilling(DefaultRegistry())
}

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
	ID                   int64   `json:"id"`
	Email                string  `json:"email"`
	Username             string  `json:"username"`
	Role                 string  `json:"role"`
	Status               string  `json:"status"`
	BalanceMicros        *int64  `json:"balance_micros"`
	FrozenBalanceMicros  *int64  `json:"frozen_balance_micros,omitempty"`
	TotalRechargedMicros *int64  `json:"total_recharged_micros,omitempty"`
	Concurrency          int     `json:"concurrency"`
	CurrentConcurrency   int     `json:"current_concurrency"`
	RPMLimit             int     `json:"rpm_limit"`
	AllowedGroups        []int64 `json:"allowed_groups"`
	RestrictPublic       bool    `json:"restrict_public_groups"`
	Notes                string  `json:"notes"`
	LastUsedAt           *string `json:"last_used_at,omitempty"`
	LastActiveAt         *string `json:"last_active_at,omitempty"`
	CreatedAt            string  `json:"created_at,omitempty"`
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
// Balance entries expose value_micros (int64 micro-USD); non-monetary entries
// (concurrency / subscription) expose quantity (int64).
type BalanceHistoryItemView struct {
	ID          int64   `json:"id"`
	Type        string  `json:"type"`
	ValueMicros *int64  `json:"value_micros,omitempty"`
	Quantity    *int64  `json:"quantity,omitempty"`
	Status      string  `json:"status"`
	Notes       string  `json:"notes"`
	UsedAt      *string `json:"used_at"`
	CreatedAt   string  `json:"created_at"`
	Group       *struct {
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
// Monetary quotas, limits, and usage are converted to int64 micro-units (1e-6).
type MaskedUserKeyView struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Masked          string     `json:"masked"`
	Status          string     `json:"status"`
	GroupID         *int64     `json:"group_id"`
	BatchImage      bool       `json:"batch_image,omitempty"`
	Owner           int64      `json:"user_id"`
	IPWhitelist     []string   `json:"ip_whitelist"`
	IPBlacklist     []string   `json:"ip_blacklist"`
	QuotaMicros     int64      `json:"quota_micros"`
	QuotaUsedMicros int64      `json:"quota_used_micros"`
	Expires         *time.Time `json:"expires_at"`
	LastUsed        *time.Time `json:"last_used_at"`
	LastIP          *string    `json:"last_used_ip"`
	Concurrency     int64      `json:"current_concurrency"`
	Limit5hMicros   int64      `json:"rate_limit_5h_micros"`
	Limit1dMicros   int64      `json:"rate_limit_1d_micros"`
	Limit7dMicros   int64      `json:"rate_limit_7d_micros"`
	Usage5hMicros   int64      `json:"usage_5h_micros"`
	Usage1dMicros   int64      `json:"usage_1d_micros"`
	Usage7dMicros   int64      `json:"usage_7d_micros"`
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
	r.MustRegister("users.balance.history", mapPage(mapBalanceHistoryItem))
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
	r.MustRegister("users.rpm_status", mapUserRPMStatus)
	r.MustRegister("users.auth_identities.bind", mapBoundAuthIdentity)

	registerBilling(r)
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
	FrozenBalance      *float64 `json:"frozen_balance"`
	TotalRecharged     *float64 `json:"total_recharged"`
	Concurrency        int      `json:"concurrency"`
	CurrentConcurrency int      `json:"current_concurrency"`
	RPMLimit           int      `json:"rpm_limit"`
	AllowedGroups      []int64  `json:"allowed_groups"`
	RestrictPublic     bool     `json:"restrict_public_groups"`
	Notes              string   `json:"notes"`
	LastUsedAt         *string  `json:"last_used_at"`
	LastActiveAt       *string  `json:"last_active_at"`
	CreatedAt          string   `json:"created_at"`
}

const microUSDScale = 1_000_000.0

// FloatPtrToMicros converts an optional official USD float into int64 micro-units (1e-6),
// rejecting NaN, Inf, and values that would overflow int64/2.
func FloatPtrToMicros(p *float64) (*int64, error) {
	if p == nil {
		return nil, nil
	}
	if math.IsNaN(*p) || math.IsInf(*p, 0) {
		return nil, ErrInvalidPayload
	}
	scaled := math.Round(*p * microUSDScale)
	if scaled > float64(math.MaxInt64/2) || scaled < float64(math.MinInt64/2) {
		return nil, ErrInvalidPayload
	}
	v := int64(scaled)
	return &v, nil
}

// FloatToMicros converts an official USD float into int64 micro-units (1e-6),
// rejecting NaN, Inf, and overflow.
func FloatToMicros(v float64) (int64, error) {
	p, err := FloatPtrToMicros(&v)
	if err != nil {
		return 0, err
	}
	return *p, nil
}

func mapAdminUserItem(u officialAdminUser) (AdminUserView, error) {
	if u.ID < 1 || u.Email == "" {
		return AdminUserView{}, ErrInvalidPayload
	}
	balMicros, err := FloatPtrToMicros(u.Balance)
	if err != nil {
		return AdminUserView{}, err
	}
	frozenMicros, err := FloatPtrToMicros(u.FrozenBalance)
	if err != nil {
		return AdminUserView{}, err
	}
	rechargedMicros, err := FloatPtrToMicros(u.TotalRecharged)
	if err != nil {
		return AdminUserView{}, err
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
		ID:                   u.ID,
		Email:                u.Email,
		Username:             u.Username,
		Role:                 role,
		Status:               u.Status,
		BalanceMicros:        balMicros,
		FrozenBalanceMicros:  frozenMicros,
		TotalRechargedMicros: rechargedMicros,
		Concurrency:          u.Concurrency,
		CurrentConcurrency:   u.CurrentConcurrency,
		RPMLimit:             u.RPMLimit,
		AllowedGroups:        groups,
		RestrictPublic:       u.RestrictPublic,
		Notes:                u.Notes,
		LastUsedAt:           u.LastUsedAt,
		LastActiveAt:         u.LastActiveAt,
		CreatedAt:            u.CreatedAt,
	}, nil
}

type officialBalanceHistoryItem struct {
	ID        int64    `json:"id"`
	Type      string   `json:"type"`
	Value     *float64 `json:"value"`
	Status    string   `json:"status"`
	Notes     string   `json:"notes"`
	UsedAt    *string  `json:"used_at"`
	CreatedAt string   `json:"created_at"`
	Group     *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"group,omitempty"`
}

func mapBalanceHistoryItem(item officialBalanceHistoryItem) (BalanceHistoryItemView, error) {
	if item.ID < 1 {
		return BalanceHistoryItemView{}, ErrInvalidPayload
	}
	out := BalanceHistoryItemView{
		ID:        item.ID,
		Type:      item.Type,
		Status:    item.Status,
		Notes:     item.Notes,
		UsedAt:    item.UsedAt,
		CreatedAt: item.CreatedAt,
		Group:     item.Group,
	}
	if strings.Contains(item.Type, "concurrency") || item.Type == "subscription" {
		if item.Value != nil {
			if math.IsNaN(*item.Value) || math.IsInf(*item.Value, 0) || *item.Value > float64(math.MaxInt64/2) || *item.Value < float64(math.MinInt64/2) {
				return BalanceHistoryItemView{}, ErrInvalidPayload
			}
			q := int64(math.Round(*item.Value))
			out.Quantity = &q
		}
		return out, nil
	}
	valMicros, err := FloatPtrToMicros(item.Value)
	if err != nil {
		return BalanceHistoryItemView{}, err
	}
	out.ValueMicros = valMicros
	return out, nil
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

func nonNegativeFloatToMicros(v float64) (int64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, ErrInvalidPayload
	}
	return FloatToMicros(v)
}

func mapUserKeysList(raw json.RawMessage) (any, error) {
	return mapPage(func(k officialUserKey) (MaskedUserKeyView, error) {
		if k.ID < 1 || k.Name == "" || k.Concurrency < 0 {
			return MaskedUserKeyView{}, ErrInvalidPayload
		}
		quotaMicros, err := nonNegativeFloatToMicros(k.Quota)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		quotaUsedMicros, err := nonNegativeFloatToMicros(k.QuotaUsed)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		limit5hMicros, err := nonNegativeFloatToMicros(k.Limit5h)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		limit1dMicros, err := nonNegativeFloatToMicros(k.Limit1d)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		limit7dMicros, err := nonNegativeFloatToMicros(k.Limit7d)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		usage5hMicros, err := nonNegativeFloatToMicros(k.Usage5h)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		usage1dMicros, err := nonNegativeFloatToMicros(k.Usage1d)
		if err != nil {
			return MaskedUserKeyView{}, err
		}
		usage7dMicros, err := nonNegativeFloatToMicros(k.Usage7d)
		if err != nil {
			return MaskedUserKeyView{}, err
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
			ID:              k.ID,
			Name:            k.Name,
			Masked:          masked,
			Status:          k.Status,
			GroupID:         k.GroupID,
			BatchImage:      k.BatchGroup != nil && k.BatchGroup.Platform == "gemini" && k.BatchGroup.Enabled,
			Owner:           k.Owner,
			IPWhitelist:     wl,
			IPBlacklist:     bl,
			QuotaMicros:     quotaMicros,
			QuotaUsedMicros: quotaUsedMicros,
			Expires:         k.Expires,
			LastUsed:        k.LastUsed,
			LastIP:          k.LastIP,
			Concurrency:     k.Concurrency,
			Limit5hMicros:   limit5hMicros,
			Limit1dMicros:   limit1dMicros,
			Limit7dMicros:   limit7dMicros,
			Usage5hMicros:   usage5hMicros,
			Usage1dMicros:   usage1dMicros,
			Usage7dMicros:   usage7dMicros,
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

// UserGroupRPMStatusView is a single per-group RPM usage/limit entry.
type UserGroupRPMStatusView struct {
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
	Used      int    `json:"used"`
	Limit     int    `json:"limit"`
	Source    string `json:"source"`
}

// UserRPMStatusView is returned by users.rpm_status.
type UserRPMStatusView struct {
	UserRPMUsed  int                      `json:"user_rpm_used"`
	UserRPMLimit int                      `json:"user_rpm_limit"`
	PerGroup     []UserGroupRPMStatusView `json:"per_group"`
}

// BoundAuthIdentityChannelView is the optional channel binding returned by users.auth_identities.bind.
type BoundAuthIdentityChannelView struct {
	Channel        string    `json:"channel"`
	ChannelAppID   string    `json:"channel_app_id"`
	ChannelSubject string    `json:"channel_subject"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// BoundAuthIdentityView is the allowlisted result of users.auth_identities.bind.
// Untyped official metadata is intentionally omitted to uphold field allowlisting.
type BoundAuthIdentityView struct {
	UserID          int64                         `json:"user_id"`
	ProviderType    string                        `json:"provider_type"`
	ProviderKey     string                        `json:"provider_key"`
	ProviderSubject string                        `json:"provider_subject"`
	VerifiedAt      *time.Time                    `json:"verified_at,omitempty"`
	Issuer          *string                       `json:"issuer,omitempty"`
	CreatedAt       time.Time                     `json:"created_at"`
	UpdatedAt       time.Time                     `json:"updated_at"`
	Channel         *BoundAuthIdentityChannelView `json:"channel,omitempty"`
}

func mapUserRPMStatus(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[UserRPMStatusView](raw)
	if err != nil {
		return nil, err
	}
	if v.PerGroup == nil {
		v.PerGroup = []UserGroupRPMStatusView{}
	}
	return v, nil
}

func mapBoundAuthIdentity(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[BoundAuthIdentityView](raw)
	if err != nil {
		return nil, err
	}
	if v.UserID < 1 || v.ProviderType == "" || v.ProviderKey == "" || v.ProviderSubject == "" {
		return nil, ErrInvalidPayload
	}
	return v, nil
}
