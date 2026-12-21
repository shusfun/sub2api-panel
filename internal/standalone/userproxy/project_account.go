package userproxy

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"sub2api-panel/internal/platform"
)

type wireSubscription struct {
	ID                 FlexID            `json:"id"`
	UserID             FlexID            `json:"user_id"`
	GroupID            FlexID            `json:"group_id"`
	StartsAt           string            `json:"starts_at"`
	ExpiresAt          string            `json:"expires_at"`
	Status             string            `json:"status"`
	DailyWindowStart   *string           `json:"daily_window_start"`
	WeeklyWindowStart  *string           `json:"weekly_window_start"`
	MonthlyWindowStart *string           `json:"monthly_window_start"`
	DailyUsageUSD      float64           `json:"daily_usage_usd"`
	WeeklyUsageUSD     float64           `json:"weekly_usage_usd"`
	MonthlyUsageUSD    float64           `json:"monthly_usage_usd"`
	CreatedAt          string            `json:"created_at"`
	UpdatedAt          string            `json:"updated_at"`
	RevokedAt          *string           `json:"revoked_at"`
	Group              *wireGroupSummary `json:"group"`
}

func mapSubscription(w wireSubscription) (SubscriptionView, error) {
	daily, err := moneyToMicros(w.DailyUsageUSD)
	if err != nil {
		return SubscriptionView{}, err
	}
	weekly, err := moneyToMicros(w.WeeklyUsageUSD)
	if err != nil {
		return SubscriptionView{}, err
	}
	monthly, err := moneyToMicros(w.MonthlyUsageUSD)
	if err != nil {
		return SubscriptionView{}, err
	}
	return SubscriptionView{
		ID:                 w.ID.String(),
		UserID:             w.UserID.String(),
		GroupID:            w.GroupID.String(),
		StartsAt:           w.StartsAt,
		ExpiresAt:          w.ExpiresAt,
		Status:             w.Status,
		DailyWindowStart:   w.DailyWindowStart,
		WeeklyWindowStart:  w.WeeklyWindowStart,
		MonthlyWindowStart: w.MonthlyWindowStart,
		DailyUsageMicros:   daily,
		WeeklyUsageMicros:  weekly,
		MonthlyUsageMicros: monthly,
		CreatedAt:          w.CreatedAt,
		UpdatedAt:          w.UpdatedAt,
		RevokedAt:          w.RevokedAt,
		Group:              mapGroupSummary(w.Group),
	}, nil
}

func projectSubscriptions(raw json.RawMessage) (any, error) {
	rows, err := decodeOfficial[[]wireSubscription](raw)
	if err != nil {
		return nil, err
	}
	items := make([]SubscriptionView, 0, len(rows))
	for _, r := range rows {
		mapped, mErr := mapSubscription(r)
		if mErr != nil {
			return nil, mErr
		}
		items = append(items, mapped)
	}
	return SubscriptionsListView{Items: items}, nil
}

func projectSubscriptionProgress(raw json.RawMessage) (any, error) {
	type wireWindow struct {
		LimitUSD        float64 `json:"limit_usd"`
		UsedUSD         float64 `json:"used_usd"`
		RemainingUSD    float64 `json:"remaining_usd"`
		Percentage      float64 `json:"percentage"`
		WindowStart     string  `json:"window_start"`
		ResetsAt        string  `json:"resets_at"`
		ResetsInSeconds int64   `json:"resets_in_seconds"`
	}
	mapWin := func(w *wireWindow) (*UsageWindowProgressView, error) {
		if w == nil {
			return nil, nil
		}
		lim, err := moneyToMicros(w.LimitUSD)
		if err != nil {
			return nil, err
		}
		used, err := moneyToMicros(w.UsedUSD)
		if err != nil {
			return nil, err
		}
		rem, err := moneyToMicros(w.RemainingUSD)
		if err != nil {
			return nil, err
		}
		return &UsageWindowProgressView{
			LimitMicros:     lim,
			UsedMicros:      used,
			RemainingMicros: rem,
			Percentage:      w.Percentage,
			WindowStart:     w.WindowStart,
			ResetsAt:        w.ResetsAt,
			ResetsInSeconds: w.ResetsInSeconds,
		}, nil
	}
	type wireProgress struct {
		ID            FlexID      `json:"id"`
		GroupName     string      `json:"group_name"`
		ExpiresAt     string      `json:"expires_at"`
		ExpiresInDays int         `json:"expires_in_days"`
		Daily         *wireWindow `json:"daily"`
		Weekly        *wireWindow `json:"weekly"`
		Monthly       *wireWindow `json:"monthly"`
	}
	type wireItem struct {
		Subscription wireSubscription `json:"subscription"`
		Progress     wireProgress     `json:"progress"`
	}
	rows, err := decodeOfficial[[]wireItem](raw)
	if err != nil {
		return nil, err
	}
	items := make([]SubscriptionProgressItemView, 0, len(rows))
	for _, r := range rows {
		sub, err := mapSubscription(r.Subscription)
		if err != nil {
			return nil, err
		}
		daily, err := mapWin(r.Progress.Daily)
		if err != nil {
			return nil, err
		}
		weekly, err := mapWin(r.Progress.Weekly)
		if err != nil {
			return nil, err
		}
		monthly, err := mapWin(r.Progress.Monthly)
		if err != nil {
			return nil, err
		}
		items = append(items, SubscriptionProgressItemView{
			Subscription: sub,
			Progress: SubscriptionProgressDetailView{
				ID:            r.Progress.ID.String(),
				GroupName:     r.Progress.GroupName,
				ExpiresAt:     r.Progress.ExpiresAt,
				ExpiresInDays: r.Progress.ExpiresInDays,
				Daily:         daily,
				Weekly:        weekly,
				Monthly:       monthly,
			},
		})
	}
	return SubscriptionProgressListView{Items: items}, nil
}

func projectGroups(raw json.RawMessage) (any, error) {
	type wireGroup struct {
		ID                        FlexID   `json:"id"`
		Name                      string   `json:"name"`
		Description               string   `json:"description"`
		Platform                  string   `json:"platform"`
		RateMultiplier            float64  `json:"rate_multiplier"`
		IsExclusive               bool     `json:"is_exclusive"`
		Status                    string   `json:"status"`
		SubscriptionType          string   `json:"subscription_type"`
		DailyLimitUSD             *float64 `json:"daily_limit_usd"`
		WeeklyLimitUSD            *float64 `json:"weekly_limit_usd"`
		MonthlyLimitUSD           *float64 `json:"monthly_limit_usd"`
		LongContextPricingEnabled bool     `json:"long_context_pricing_enabled"`
		AllowImageGeneration      bool     `json:"allow_image_generation"`
		AllowBatchImageGeneration bool     `json:"allow_batch_image_generation"`
		ImageRateIndependent      bool     `json:"image_rate_independent"`
		ImageRateMultiplier       float64  `json:"image_rate_multiplier"`
		PeakRateEnabled           bool     `json:"peak_rate_enabled"`
		PeakStart                 string   `json:"peak_start"`
		PeakEnd                   string   `json:"peak_end"`
		PeakRateMultiplier        float64  `json:"peak_rate_multiplier"`
		ClaudeCodeOnly            bool     `json:"claude_code_only"`
		RPMLimit                  int      `json:"rpm_limit"`
		MaxReasoningEffort        string   `json:"max_reasoning_effort"`
		AllowMessagesDispatch     bool     `json:"allow_messages_dispatch"`
		AllowLive                 bool     `json:"allow_live"`
		CreatedAt                 string   `json:"created_at"`
		UpdatedAt                 string   `json:"updated_at"`
	}
	rows, err := decodeOfficial[[]wireGroup](raw)
	if err != nil {
		return nil, err
	}
	items := make([]GroupView, 0, len(rows))
	for _, g := range rows {
		daily, err := moneyPtrToMicros(g.DailyLimitUSD)
		if err != nil {
			return nil, err
		}
		weekly, err := moneyPtrToMicros(g.WeeklyLimitUSD)
		if err != nil {
			return nil, err
		}
		monthly, err := moneyPtrToMicros(g.MonthlyLimitUSD)
		if err != nil {
			return nil, err
		}
		items = append(items, GroupView{
			ID:                        g.ID.String(),
			Name:                      g.Name,
			Description:               g.Description,
			Platform:                  g.Platform,
			RateMultiplier:            g.RateMultiplier,
			IsExclusive:               g.IsExclusive,
			Status:                    g.Status,
			SubscriptionType:          g.SubscriptionType,
			DailyLimitMicros:          daily,
			WeeklyLimitMicros:         weekly,
			MonthlyLimitMicros:        monthly,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
			AllowImageGeneration:      g.AllowImageGeneration,
			AllowBatchImageGeneration: g.AllowBatchImageGeneration,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			ClaudeCodeOnly:            g.ClaudeCodeOnly,
			RPMLimit:                  g.RPMLimit,
			MaxReasoningEffort:        g.MaxReasoningEffort,
			AllowMessagesDispatch:     g.AllowMessagesDispatch,
			AllowLive:                 g.AllowLive,
			CreatedAt:                 g.CreatedAt,
			UpdatedAt:                 g.UpdatedAt,
		})
	}
	return GroupsListView{Items: items}, nil
}

func projectAnnouncements(raw json.RawMessage) (any, error) {
	type wireAnn struct {
		ID         FlexID  `json:"id"`
		Title      string  `json:"title"`
		Content    string  `json:"content"`
		NotifyMode string  `json:"notify_mode"`
		StartsAt   *string `json:"starts_at"`
		EndsAt     *string `json:"ends_at"`
		ReadAt     *string `json:"read_at"`
		CreatedAt  string  `json:"created_at"`
		UpdatedAt  string  `json:"updated_at"`
	}
	rows, err := decodeOfficial[[]wireAnn](raw)
	if err != nil {
		return nil, err
	}
	items := make([]AnnouncementView, 0, len(rows))
	for _, a := range rows {
		items = append(items, AnnouncementView{
			ID:         a.ID.String(),
			Title:      a.Title,
			Content:    a.Content,
			NotifyMode: a.NotifyMode,
			StartsAt:   a.StartsAt,
			EndsAt:     a.EndsAt,
			ReadAt:     a.ReadAt,
			CreatedAt:  a.CreatedAt,
			UpdatedAt:  a.UpdatedAt,
		})
	}
	return AnnouncementsListView{Items: items}, nil
}

func projectTOTPStatus(raw json.RawMessage) (any, error) {
	type wire struct {
		Enabled        bool            `json:"enabled"`
		EnabledAt      json.RawMessage `json:"enabled_at"`
		FeatureEnabled bool            `json:"feature_enabled"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return nil, err
	}
	var enabledAt string
	trimmed := bytes.TrimSpace(w.EnabledAt)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if trimmed[0] == '"' {
			_ = json.Unmarshal(trimmed, &enabledAt)
		} else {
			var ts int64
			if json.Unmarshal(trimmed, &ts) == nil && ts > 0 {
				enabledAt = strconv.FormatInt(ts, 10)
			}
		}
	}
	return TOTPStatusView{
		Enabled:        w.Enabled,
		EnabledAt:      enabledAt,
		FeatureEnabled: w.FeatureEnabled,
	}, nil
}

func projectTOTPVerificationMethod(raw json.RawMessage) (any, error) {
	type wire struct {
		Method string `json:"method"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return nil, err
	}
	if w.Method != "email" && w.Method != "password" {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return TOTPVerificationMethodView{Method: w.Method}, nil
}

func projectTOTPSetup(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[TOTPSetupView](raw)
	if err != nil {
		return nil, err
	}
	return w, nil
}
