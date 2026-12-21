package sitecall

import "encoding/json"

type officialPoolGroupWire struct {
	ID                        int64               `json:"id"`
	Name                      string              `json:"name"`
	Description               *string             `json:"description"`
	Platform                  string              `json:"platform"`
	RateMultiplier            float64             `json:"rate_multiplier"`
	RPMLimit                  int                 `json:"rpm_limit"`
	IsExclusive               bool                `json:"is_exclusive"`
	Status                    string              `json:"status"`
	SubscriptionType          string              `json:"subscription_type"`
	DailyLimitUSD             *float64            `json:"daily_limit_usd"`
	WeeklyLimitUSD            *float64            `json:"weekly_limit_usd"`
	MonthlyLimitUSD           *float64            `json:"monthly_limit_usd"`
	LongContextPricing        bool                `json:"long_context_pricing_enabled"`
	PeakRateEnabled           bool                `json:"peak_rate_enabled"`
	PeakStart                 string              `json:"peak_start"`
	PeakEnd                   string              `json:"peak_end"`
	PeakRateMultiplier        float64             `json:"peak_rate_multiplier"`
	FallbackGroupID           *int64              `json:"fallback_group_id"`
	InvalidFallbackGroupID    *int64              `json:"fallback_group_id_on_invalid_request"`
	ClaudeCodeOnly            bool                `json:"claude_code_only"`
	RequireOAuthOnly          bool                `json:"require_oauth_only"`
	AllowMessagesDispatch     bool                `json:"allow_messages_dispatch"`
	AllowBatchImageGeneration bool                `json:"allow_batch_image_generation"`
	DefaultMappedModel        string              `json:"default_mapped_model"`
	MaxReasoningEffort        string              `json:"max_reasoning_effort"`
	ModelAllowlist            *PoolModelAllowlist `json:"model_allowlist"`
	ModelPricing              []PoolModelPricing  `json:"model_pricing"`
	AccountCount              int64               `json:"account_count"`
	ActiveAccountCount        int64               `json:"active_account_count"`
	RateLimitedAccountCount   int64               `json:"rate_limited_account_count"`
	SortOrder                 int                 `json:"sort_order"`
	CreatedAt                 string              `json:"created_at"`
	UpdatedAt                 string              `json:"updated_at"`
}

func mapPoolGroupItem(src officialPoolGroupWire) (PoolGroupView, error) {
	daily, err := FloatPtrToMicros(src.DailyLimitUSD)
	if err != nil {
		return PoolGroupView{}, err
	}
	weekly, err := FloatPtrToMicros(src.WeeklyLimitUSD)
	if err != nil {
		return PoolGroupView{}, err
	}
	monthly, err := FloatPtrToMicros(src.MonthlyLimitUSD)
	if err != nil {
		return PoolGroupView{}, err
	}
	return PoolGroupView{
		ID:                        src.ID,
		Name:                      src.Name,
		Description:               src.Description,
		Platform:                  src.Platform,
		RateMultiplier:            src.RateMultiplier,
		RPMLimit:                  src.RPMLimit,
		IsExclusive:               src.IsExclusive,
		Status:                    src.Status,
		SubscriptionType:          src.SubscriptionType,
		DailyLimitMicros:          daily,
		WeeklyLimitMicros:         weekly,
		MonthlyLimitMicros:        monthly,
		LongContextPricing:        src.LongContextPricing,
		PeakRateEnabled:           src.PeakRateEnabled,
		PeakStart:                 src.PeakStart,
		PeakEnd:                   src.PeakEnd,
		PeakRateMultiplier:        src.PeakRateMultiplier,
		FallbackGroupID:           src.FallbackGroupID,
		InvalidFallbackGroupID:    src.InvalidFallbackGroupID,
		ClaudeCodeOnly:            src.ClaudeCodeOnly,
		RequireOAuthOnly:          src.RequireOAuthOnly,
		AllowMessagesDispatch:     src.AllowMessagesDispatch,
		AllowBatchImageGeneration: src.AllowBatchImageGeneration,
		DefaultMappedModel:        src.DefaultMappedModel,
		MaxReasoningEffort:        src.MaxReasoningEffort,
		ModelAllowlist:            src.ModelAllowlist,
		ModelPricing:              src.ModelPricing,
		AccountCount:              src.AccountCount,
		ActiveAccountCount:        src.ActiveAccountCount,
		RateLimitedAccountCount:   src.RateLimitedAccountCount,
		SortOrder:                 src.SortOrder,
		CreatedAt:                 src.CreatedAt,
		UpdatedAt:                 src.UpdatedAt,
	}, nil
}

func mapPoolGroupsList(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[PoolPage[officialPoolGroupWire]](raw)
	if err != nil {
		return nil, err
	}
	if src.Total != nil && *src.Total < 0 {
		return nil, ErrInvalidPayload
	}
	items := make([]PoolGroupView, 0, len(src.Items))
	for _, item := range src.Items {
		mapped, mErr := mapPoolGroupItem(item)
		if mErr != nil {
			return nil, mErr
		}
		items = append(items, mapped)
	}
	return PoolPage[PoolGroupView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}

func mapPoolGroupsAll(raw json.RawMessage) (any, error) {
	items, err := DecodeOfficialData[[]officialPoolGroupWire](raw)
	if err != nil {
		return nil, err
	}
	out := make([]PoolGroupView, 0, len(items))
	for _, item := range items {
		mapped, mErr := mapPoolGroupItem(item)
		if mErr != nil {
			return nil, mErr
		}
		out = append(out, mapped)
	}
	return out, nil
}

func mapPoolGroupUsageSummary(raw json.RawMessage) (any, error) {
	type wireUsage struct {
		GroupID   int64   `json:"group_id"`
		TodayCost float64 `json:"today_cost"`
		TotalCost float64 `json:"total_cost"`
	}
	items, err := DecodeOfficialData[[]wireUsage](raw)
	if err != nil {
		return nil, err
	}
	out := make([]PoolGroupUsageView, 0, len(items))
	for _, u := range items {
		today, err := FloatToMicros(u.TodayCost)
		if err != nil {
			return nil, err
		}
		total, err := FloatToMicros(u.TotalCost)
		if err != nil {
			return nil, err
		}
		out = append(out, PoolGroupUsageView{
			GroupID:         u.GroupID,
			TodayCostMicros: today,
			TotalCostMicros: total,
		})
	}
	return out, nil
}
