package userproxy

import (
	"bytes"
	"encoding/json"
	"net/http"

	"sub2api-panel/internal/platform"
)

func decodeOfficial[T any](raw json.RawMessage) (T, error) {
	var out T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return out, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return out, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return out, nil
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func projectMessage(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[struct {
		Message string `json:"message"`
	}](raw)
	if err != nil {
		return nil, err
	}
	return MessageView{Message: w.Message}, nil
}

func projectSuccess(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[struct {
		Success bool `json:"success"`
	}](raw)
	if err != nil {
		return nil, err
	}
	return SuccessView{Success: w.Success}, nil
}

func projectProfile(raw json.RawMessage) (any, error) {
	type wire struct {
		ID                     FlexID   `json:"id"`
		Email                  string   `json:"email"`
		Username               string   `json:"username"`
		Role                   string   `json:"role"`
		AvatarURL              string   `json:"avatar_url"`
		Balance                float64  `json:"balance"`
		FrozenBalance          float64  `json:"frozen_balance"`
		Concurrency            int      `json:"concurrency"`
		RPMLimit               int      `json:"rpm_limit"`
		Status                 string   `json:"status"`
		AllowedGroups          []FlexID `json:"allowed_groups"`
		BalanceNotifyEnabled   bool     `json:"balance_notify_enabled"`
		BalanceNotifyThreshold *float64 `json:"balance_notify_threshold"`
		TotalRecharged         float64  `json:"total_recharged"`
		LastActiveAt           *string  `json:"last_active_at"`
		CreatedAt              string   `json:"created_at"`
		UpdatedAt              string   `json:"updated_at"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return nil, err
	}
	return UserProfileView{
		ID:                     w.ID.String(),
		Email:                  w.Email,
		Username:               w.Username,
		Role:                   w.Role,
		AvatarURL:              w.AvatarURL,
		Balance:                w.Balance,
		FrozenBalance:          w.FrozenBalance,
		Concurrency:            w.Concurrency,
		RPMLimit:               w.RPMLimit,
		Status:                 w.Status,
		AllowedGroups:          flexIDSliceToStrings(w.AllowedGroups),
		BalanceNotifyEnabled:   w.BalanceNotifyEnabled,
		BalanceNotifyThreshold: w.BalanceNotifyThreshold,
		TotalRecharged:         w.TotalRecharged,
		LastActiveAt:           w.LastActiveAt,
		CreatedAt:              w.CreatedAt,
		UpdatedAt:              w.UpdatedAt,
	}, nil
}

type wireGroupSummary struct {
	ID               FlexID  `json:"id"`
	Name             string  `json:"name"`
	Platform         string  `json:"platform"`
	SubscriptionType string  `json:"subscription_type"`
	RateMultiplier   float64 `json:"rate_multiplier"`
	IsExclusive      bool    `json:"is_exclusive"`
}

func mapGroupSummary(g *wireGroupSummary) *APIKeyGroupView {
	if g == nil {
		return nil
	}
	return &APIKeyGroupView{
		ID:               g.ID.String(),
		Name:             g.Name,
		Platform:         g.Platform,
		SubscriptionType: g.SubscriptionType,
		RateMultiplier:   g.RateMultiplier,
		IsExclusive:      g.IsExclusive,
	}
}

type wireAPIKey struct {
	ID                 FlexID            `json:"id"`
	UserID             FlexID            `json:"user_id"`
	Key                string            `json:"key"`
	Name               string            `json:"name"`
	GroupID            FlexID            `json:"group_id"`
	Status             string            `json:"status"`
	IPWhitelist        []string          `json:"ip_whitelist"`
	IPBlacklist        []string          `json:"ip_blacklist"`
	LastUsedAt         *string           `json:"last_used_at"`
	LastUsedIP         *string           `json:"last_used_ip"`
	Quota              float64           `json:"quota"`
	QuotaUsed          float64           `json:"quota_used"`
	ExpiresAt          *string           `json:"expires_at"`
	CreatedAt          string            `json:"created_at"`
	UpdatedAt          string            `json:"updated_at"`
	CurrentConcurrency int               `json:"current_concurrency"`
	RateLimit5h        float64           `json:"rate_limit_5h"`
	RateLimit1d        float64           `json:"rate_limit_1d"`
	RateLimit7d        float64           `json:"rate_limit_7d"`
	Usage5h            float64           `json:"usage_5h"`
	Usage1d            float64           `json:"usage_1d"`
	Usage7d            float64           `json:"usage_7d"`
	Window5hStart      *string           `json:"window_5h_start"`
	Window1dStart      *string           `json:"window_1d_start"`
	Window7dStart      *string           `json:"window_7d_start"`
	Reset5hAt          *string           `json:"reset_5h_at"`
	Reset1dAt          *string           `json:"reset_1d_at"`
	Reset7dAt          *string           `json:"reset_7d_at"`
	Group              *wireGroupSummary `json:"group"`
}

func mapAPIKeyView(w wireAPIKey) APIKeyView {
	return APIKeyView{
		ID:                 w.ID.String(),
		UserID:             w.UserID.String(),
		KeyMasked:          maskAPIKey(w.Key),
		Name:               w.Name,
		GroupID:            flexIDPtr(w.GroupID),
		Status:             w.Status,
		IPWhitelist:        nonNilSlice(w.IPWhitelist),
		IPBlacklist:        nonNilSlice(w.IPBlacklist),
		LastUsedAt:         w.LastUsedAt,
		LastUsedIP:         platform.MaskClientIPPtr(w.LastUsedIP),
		Quota:              w.Quota,
		QuotaUsed:          w.QuotaUsed,
		ExpiresAt:          w.ExpiresAt,
		CreatedAt:          w.CreatedAt,
		UpdatedAt:          w.UpdatedAt,
		CurrentConcurrency: w.CurrentConcurrency,
		RateLimit5h:        w.RateLimit5h,
		RateLimit1d:        w.RateLimit1d,
		RateLimit7d:        w.RateLimit7d,
		Usage5h:            w.Usage5h,
		Usage1d:            w.Usage1d,
		Usage7d:            w.Usage7d,
		Window5hStart:      w.Window5hStart,
		Window1dStart:      w.Window1dStart,
		Window7dStart:      w.Window7dStart,
		Reset5hAt:          w.Reset5hAt,
		Reset1dAt:          w.Reset1dAt,
		Reset7dAt:          w.Reset7dAt,
		Group:              mapGroupSummary(w.Group),
	}
}

func projectAPIKeyMasked(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[wireAPIKey](raw)
	if err != nil {
		return nil, err
	}
	return mapAPIKeyView(w), nil
}

func projectAPIKeyCreated(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[wireAPIKey](raw)
	if err != nil {
		return nil, err
	}
	return APIKeyCreatedView{
		APIKeyView: mapAPIKeyView(w),
		Key:        w.Key,
	}, nil
}

func buildUserPage[T any](items []T, page, pageSize int, pages *int, total *int64) (platform.PageResult[T], error) {
	if total != nil && *total < 0 {
		return platform.PageResult[T]{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if pages != nil && *pages < 0 {
		return platform.PageResult[T]{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	resolvedPages := 0
	if pages != nil {
		resolvedPages = *pages
	} else if total != nil {
		size := pageSize
		if size <= 0 {
			size = platform.PageSize
		}
		resolvedPages = int((*total + int64(size) - 1) / int64(size))
	}
	if page < 1 {
		page = 1
	}
	return platform.PageResult[T]{
		Items: nonNilSlice(items),
		More:  page < resolvedPages,
		Pages: resolvedPages,
		Total: total,
	}, nil
}

func projectAPIKeyPage(raw json.RawMessage) (any, error) {
	type wire struct {
		Items    []wireAPIKey `json:"items"`
		Total    *int64       `json:"total"`
		Page     int          `json:"page"`
		PageSize int          `json:"page_size"`
		Pages    *int         `json:"pages"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return nil, err
	}
	items := make([]APIKeyView, 0, len(w.Items))
	for _, it := range w.Items {
		items = append(items, mapAPIKeyView(it))
	}
	return buildUserPage(items, w.Page, w.PageSize, w.Pages, w.Total)
}

func projectUsagePage(raw json.RawMessage) (any, error) {
	type wireKeyRef struct {
		ID   FlexID `json:"id"`
		Name string `json:"name"`
		Key  string `json:"key"`
	}
	type wireLog struct {
		ID                        FlexID            `json:"id"`
		APIKeyID                  FlexID            `json:"api_key_id"`
		RequestID                 string            `json:"request_id"`
		Model                     string            `json:"model"`
		ServiceTier               string            `json:"service_tier"`
		ReasoningEffort           string            `json:"reasoning_effort"`
		InboundEndpoint           string            `json:"inbound_endpoint"`
		GroupID                   FlexID            `json:"group_id"`
		SubscriptionID            FlexID            `json:"subscription_id"`
		InputTokens               int64             `json:"input_tokens"`
		OutputTokens              int64             `json:"output_tokens"`
		CacheCreationTokens       int64             `json:"cache_creation_tokens"`
		CacheReadTokens           int64             `json:"cache_read_tokens"`
		CacheCreation5mTokens     int64             `json:"cache_creation_5m_tokens"`
		CacheCreation1hTokens     int64             `json:"cache_creation_1h_tokens"`
		InputCost                 float64           `json:"input_cost"`
		OutputCost                float64           `json:"output_cost"`
		CacheCreationCost         float64           `json:"cache_creation_cost"`
		CacheReadCost             float64           `json:"cache_read_cost"`
		TotalCost                 float64           `json:"total_cost"`
		ActualCost                float64           `json:"actual_cost"`
		RateMultiplier            float64           `json:"rate_multiplier"`
		LongContextBillingApplied bool              `json:"long_context_billing_applied"`
		BillingType               int               `json:"billing_type"`
		RequestType               int               `json:"request_type"`
		Stream                    bool              `json:"stream"`
		DurationMs                *int64            `json:"duration_ms"`
		FirstTokenMs              *int64            `json:"first_token_ms"`
		ImageCount                int               `json:"image_count"`
		ImageSize                 string            `json:"image_size"`
		BillingMode               string            `json:"billing_mode"`
		CreatedAt                 string            `json:"created_at"`
		APIKey                    *wireKeyRef       `json:"api_key"`
		Group                     *wireGroupSummary `json:"group"`
	}
	type wire struct {
		Items    []wireLog `json:"items"`
		Total    *int64    `json:"total"`
		Page     int       `json:"page"`
		PageSize int       `json:"page_size"`
		Pages    *int      `json:"pages"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return nil, err
	}
	items := make([]UsageLogView, 0, len(w.Items))
	for _, it := range w.Items {
		var keyRef *UsageKeyRefView
		if it.APIKey != nil {
			keyRef = &UsageKeyRefView{
				ID:        it.APIKey.ID.String(),
				Name:      it.APIKey.Name,
				KeyMasked: maskAPIKey(it.APIKey.Key),
			}
		}
		items = append(items, UsageLogView{
			ID:                        it.ID.String(),
			APIKeyID:                  flexIDPtr(it.APIKeyID),
			RequestID:                 it.RequestID,
			Model:                     it.Model,
			ServiceTier:               it.ServiceTier,
			ReasoningEffort:           it.ReasoningEffort,
			InboundEndpoint:           it.InboundEndpoint,
			GroupID:                   flexIDPtr(it.GroupID),
			SubscriptionID:            flexIDPtr(it.SubscriptionID),
			InputTokens:               it.InputTokens,
			OutputTokens:              it.OutputTokens,
			CacheCreationTokens:       it.CacheCreationTokens,
			CacheReadTokens:           it.CacheReadTokens,
			CacheCreation5mTokens:     it.CacheCreation5mTokens,
			CacheCreation1hTokens:     it.CacheCreation1hTokens,
			InputCost:                 it.InputCost,
			OutputCost:                it.OutputCost,
			CacheCreationCost:         it.CacheCreationCost,
			CacheReadCost:             it.CacheReadCost,
			TotalCost:                 it.TotalCost,
			ActualCost:                it.ActualCost,
			RateMultiplier:            it.RateMultiplier,
			LongContextBillingApplied: it.LongContextBillingApplied,
			BillingType:               it.BillingType,
			RequestType:               it.RequestType,
			Stream:                    it.Stream,
			DurationMs:                it.DurationMs,
			FirstTokenMs:              it.FirstTokenMs,
			ImageCount:                it.ImageCount,
			ImageSize:                 it.ImageSize,
			BillingMode:               it.BillingMode,
			CreatedAt:                 it.CreatedAt,
			APIKey:                    keyRef,
			Group:                     mapGroupSummary(it.Group),
		})
	}
	return buildUserPage(items, w.Page, w.PageSize, w.Pages, w.Total)
}

func projectUsageStats(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[UsageStatsView](raw)
	if err != nil {
		return nil, err
	}
	return w, nil
}

func projectUsageTrend(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[UsageTrendView](raw)
	if err != nil {
		return nil, err
	}
	w.Trend = nonNilSlice(w.Trend)
	return w, nil
}

type wireRedeem struct {
	ID           FlexID            `json:"id"`
	Code         string            `json:"code"`
	Type         string            `json:"type"`
	Value        float64           `json:"value"`
	Status       string            `json:"status"`
	UsedAt       *string           `json:"used_at"`
	CreatedAt    string            `json:"created_at"`
	ExpiresAt    *string           `json:"expires_at"`
	GroupID      FlexID            `json:"group_id"`
	ValidityDays int               `json:"validity_days"`
	Notes        string            `json:"notes"`
	Group        *wireGroupSummary `json:"group"`
}

func mapRedeem(w wireRedeem) RedeemCodeView {
	return RedeemCodeView{
		ID:           w.ID.String(),
		CodeMasked:   maskRedeemCode(w.Code),
		Type:         w.Type,
		Value:        w.Value,
		Status:       w.Status,
		UsedAt:       w.UsedAt,
		CreatedAt:    w.CreatedAt,
		ExpiresAt:    w.ExpiresAt,
		GroupID:      flexIDPtr(w.GroupID),
		ValidityDays: w.ValidityDays,
		Notes:        w.Notes,
		Group:        mapGroupSummary(w.Group),
	}
}

func projectRedeem(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[wireRedeem](raw)
	if err != nil {
		return nil, err
	}
	return mapRedeem(w), nil
}

func projectRedeemHistory(raw json.RawMessage) (any, error) {
	rows, err := decodeOfficial[[]wireRedeem](raw)
	if err != nil {
		return nil, err
	}
	items := make([]RedeemCodeView, 0, len(rows))
	for _, r := range rows {
		items = append(items, mapRedeem(r))
	}
	return RedeemHistoryView{Items: items}, nil
}
