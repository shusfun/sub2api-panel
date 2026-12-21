package sitecall

import "encoding/json"

type officialPoolBalanceItem struct {
	Currency string  `json:"currency"`
	Balance  float64 `json:"balance"`
}

func mapPoolBalanceItems(src []officialPoolBalanceItem) ([]PoolBalanceItem, error) {
	if len(src) == 0 {
		return nil, nil
	}
	out := make([]PoolBalanceItem, 0, len(src))
	for _, item := range src {
		bal, err := FloatToMicros(item.Balance)
		if err != nil {
			return nil, err
		}
		out = append(out, PoolBalanceItem{Currency: item.Currency, BalanceMicros: bal})
	}
	return out, nil
}

type officialPoolAccountExtra struct {
	Codex5h                  *float64                  `json:"codex_5h_used_percent,omitempty"`
	Codex5hReset             *string                   `json:"codex_5h_reset_at,omitempty"`
	Codex7d                  *float64                  `json:"codex_7d_used_percent,omitempty"`
	Codex7dReset             *string                   `json:"codex_7d_reset_at,omitempty"`
	Kimi5h                   *float64                  `json:"kimi_5h_used_percent,omitempty"`
	Kimi5hReset              *string                   `json:"kimi_5h_reset_at,omitempty"`
	KimiWeek                 *float64                  `json:"kimi_weekly_used_percent,omitempty"`
	KimiWeekReset            *string                   `json:"kimi_weekly_reset_at,omitempty"`
	Zhipu5h                  *float64                  `json:"zhipu_5h_used_percent,omitempty"`
	Zhipu5hReset             *string                   `json:"zhipu_5h_reset_at,omitempty"`
	ZhipuWeek                *float64                  `json:"zhipu_weekly_used_percent,omitempty"`
	ZhipuWeekReset           *string                   `json:"zhipu_weekly_reset_at,omitempty"`
	MiniMax5h                *float64                  `json:"minimax_5h_used_percent,omitempty"`
	MiniMax5hReset           *string                   `json:"minimax_5h_reset_at,omitempty"`
	MiniMaxWeek              *float64                  `json:"minimax_weekly_used_percent,omitempty"`
	MiniMaxWeekReset         *string                   `json:"minimax_weekly_reset_at,omitempty"`
	DeepseekBalance          *float64                  `json:"deepseek_balance,omitempty"`
	DeepseekCurrency         string                    `json:"deepseek_balance_currency,omitempty"`
	DeepseekAvailable        *bool                     `json:"deepseek_balance_available,omitempty"`
	DeepseekBalances         []officialPoolBalanceItem `json:"deepseek_balances,omitempty"`
	KimiBalance              *float64                  `json:"kimi_balance,omitempty"`
	KimiCurrency             string                    `json:"kimi_balance_currency,omitempty"`
	KimiAvailable            *bool                     `json:"kimi_balance_available,omitempty"`
	KimiBalances             []officialPoolBalanceItem `json:"kimi_balances,omitempty"`
	WindowCostLimit          *float64                  `json:"window_cost_limit,omitempty"`
	WindowCostStickyReserve  *float64                  `json:"window_cost_sticky_reserve,omitempty"`
	DailyQuota               *float64                  `json:"daily_quota,omitempty"`
	TotalQuota               *float64                  `json:"total_quota,omitempty"`
	MaxSessions              *int                      `json:"max_sessions,omitempty"`
	RPMLimit                 *int                      `json:"rpm_limit,omitempty"`
	CodexCLIOnly             bool                      `json:"codex_cli_only,omitempty"`
	TLSFingerprint           bool                      `json:"tls_fingerprint,omitempty"`
	TLSProfileID             *int64                    `json:"tls_fingerprint_profile_id,omitempty"`
	InterceptWarmup          bool                      `json:"intercept_warmup,omitempty"`
	ModelAllowlist           []string                  `json:"model_allowlist,omitempty"`
	PrivacyMode              string                    `json:"privacy_mode,omitempty"`
	UpstreamBillingGroupSync *bool                     `json:"upstream_billing_group_sync_enabled,omitempty"`
}

func mapPoolAccountExtra(src officialPoolAccountExtra) (PoolAccountExtraView, error) {
	dsBal, err := FloatPtrToMicros(src.DeepseekBalance)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	dsBals, err := mapPoolBalanceItems(src.DeepseekBalances)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	kmBal, err := FloatPtrToMicros(src.KimiBalance)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	kmBals, err := mapPoolBalanceItems(src.KimiBalances)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	winLimit, err := FloatPtrToMicros(src.WindowCostLimit)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	winReserve, err := FloatPtrToMicros(src.WindowCostStickyReserve)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	dailyQuota, err := FloatPtrToMicros(src.DailyQuota)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	totalQuota, err := FloatPtrToMicros(src.TotalQuota)
	if err != nil {
		return PoolAccountExtraView{}, err
	}
	return PoolAccountExtraView{
		Codex5h:                       src.Codex5h,
		Codex5hReset:                  src.Codex5hReset,
		Codex7d:                       src.Codex7d,
		Codex7dReset:                  src.Codex7dReset,
		Kimi5h:                        src.Kimi5h,
		Kimi5hReset:                   src.Kimi5hReset,
		KimiWeek:                      src.KimiWeek,
		KimiWeekReset:                 src.KimiWeekReset,
		Zhipu5h:                       src.Zhipu5h,
		Zhipu5hReset:                  src.Zhipu5hReset,
		ZhipuWeek:                     src.ZhipuWeek,
		ZhipuWeekReset:                src.ZhipuWeekReset,
		MiniMax5h:                     src.MiniMax5h,
		MiniMax5hReset:                src.MiniMax5hReset,
		MiniMaxWeek:                   src.MiniMaxWeek,
		MiniMaxWeekReset:              src.MiniMaxWeekReset,
		DeepseekBalanceMicros:         dsBal,
		DeepseekCurrency:              src.DeepseekCurrency,
		DeepseekAvailable:             src.DeepseekAvailable,
		DeepseekBalances:              dsBals,
		KimiBalanceMicros:             kmBal,
		KimiCurrency:                  src.KimiCurrency,
		KimiAvailable:                 src.KimiAvailable,
		KimiBalances:                  kmBals,
		WindowCostLimitMicros:         winLimit,
		WindowCostStickyReserveMicros: winReserve,
		DailyQuotaMicros:              dailyQuota,
		TotalQuotaMicros:              totalQuota,
		MaxSessions:                   src.MaxSessions,
		RPMLimit:                      src.RPMLimit,
		CodexCLIOnly:                  src.CodexCLIOnly,
		TLSFingerprint:                src.TLSFingerprint,
		TLSProfileID:                  src.TLSProfileID,
		InterceptWarmup:               src.InterceptWarmup,
		ModelAllowlist:                src.ModelAllowlist,
		PrivacyMode:                   src.PrivacyMode,
		UpstreamBillingGroupSync:      src.UpstreamBillingGroupSync,
	}, nil
}

func mapPoolAccountTodayStatsBatch(raw json.RawMessage) (any, error) {
	type wireStat struct {
		Requests int64   `json:"requests"`
		Tokens   int64   `json:"tokens"`
		Cost     float64 `json:"cost"`
		UserCost float64 `json:"user_cost"`
	}
	src, err := DecodeOfficialData[struct {
		Stats map[string]wireStat `json:"stats"`
	}](raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]PoolAccountTodayStat, len(src.Stats))
	for id, st := range src.Stats {
		cost, err := FloatToMicros(st.Cost)
		if err != nil {
			return nil, err
		}
		userCost, err := FloatToMicros(st.UserCost)
		if err != nil {
			return nil, err
		}
		out[id] = PoolAccountTodayStat{
			Requests:       st.Requests,
			Tokens:         st.Tokens,
			CostMicros:     cost,
			UserCostMicros: userCost,
		}
	}
	return PoolAccountTodayStatsBatchView{Stats: out}, nil
}

func mapPoolAccountStats(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Summary struct {
			TotalRequests int64   `json:"total_requests"`
			TotalTokens   int64   `json:"total_tokens"`
			TotalCost     float64 `json:"total_cost"`
		} `json:"summary"`
	}](raw)
	if err != nil {
		return nil, err
	}
	cost, err := FloatToMicros(src.Summary.TotalCost)
	if err != nil {
		return nil, err
	}
	var out PoolAccountStatsView
	out.Summary.TotalRequests = src.Summary.TotalRequests
	out.Summary.TotalTokens = src.Summary.TotalTokens
	out.Summary.TotalCostMicros = cost
	return out, nil
}

func mapPoolAccountBalance(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Success   bool                      `json:"success"`
		Balance   float64                   `json:"balance"`
		Currency  string                    `json:"currency"`
		Balances  []officialPoolBalanceItem `json:"balances"`
		Available bool                      `json:"available"`
		FetchedAt int64                     `json:"fetched_at"`
	}](raw)
	if err != nil {
		return nil, err
	}
	bal, err := FloatToMicros(src.Balance)
	if err != nil {
		return nil, err
	}
	items, err := mapPoolBalanceItems(src.Balances)
	if err != nil {
		return nil, err
	}
	return PoolAccountBalanceView{
		Success:       src.Success,
		BalanceMicros: bal,
		Currency:      src.Currency,
		Balances:      items,
		Available:     src.Available,
		FetchedAt:     src.FetchedAt,
	}, nil
}
