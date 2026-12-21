package sitecall

import "encoding/json"

// PlatformQuotaView is an allowlisted per-platform quota entry.
type PlatformQuotaView struct {
	Platform           string `json:"platform"`
	DailyMicros        *int64 `json:"daily_limit_micros"`
	WeeklyMicros       *int64 `json:"weekly_limit_micros"`
	MonthlyMicros      *int64 `json:"monthly_limit_micros"`
	DailyUsageMicros   int64  `json:"daily_usage_micros"`
	WeeklyUsageMicros  int64  `json:"weekly_usage_micros"`
	MonthlyUsageMicros int64  `json:"monthly_usage_micros"`
}

// PlatformQuotasRespView wraps platform_quotas.
type PlatformQuotasRespView struct {
	Quotas []PlatformQuotaView `json:"platform_quotas"`
}

func mapPlatformQuotas(raw json.RawMessage) (any, error) {
	type wireQuota struct {
		Platform     string   `json:"platform"`
		Daily        *float64 `json:"daily_limit_usd"`
		Weekly       *float64 `json:"weekly_limit_usd"`
		Monthly      *float64 `json:"monthly_limit_usd"`
		DailyUsage   float64  `json:"daily_usage_usd"`
		WeeklyUsage  float64  `json:"weekly_usage_usd"`
		MonthlyUsage float64  `json:"monthly_usage_usd"`
	}
	resp, err := DecodeOfficialData[struct {
		Quotas []wireQuota `json:"platform_quotas"`
	}](raw)
	if err != nil {
		return nil, err
	}
	quotas := make([]PlatformQuotaView, 0, len(resp.Quotas))
	for _, q := range resp.Quotas {
		d, err := FloatPtrToMicros(q.Daily)
		if err != nil {
			return nil, err
		}
		w, err := FloatPtrToMicros(q.Weekly)
		if err != nil {
			return nil, err
		}
		m, err := FloatPtrToMicros(q.Monthly)
		if err != nil {
			return nil, err
		}
		du, err := FloatToMicros(q.DailyUsage)
		if err != nil {
			return nil, err
		}
		wu, err := FloatToMicros(q.WeeklyUsage)
		if err != nil {
			return nil, err
		}
		mu, err := FloatToMicros(q.MonthlyUsage)
		if err != nil {
			return nil, err
		}
		quotas = append(quotas, PlatformQuotaView{
			Platform:           q.Platform,
			DailyMicros:        d,
			WeeklyMicros:       w,
			MonthlyMicros:      m,
			DailyUsageMicros:   du,
			WeeklyUsageMicros:  wu,
			MonthlyUsageMicros: mu,
		})
	}
	return PlatformQuotasRespView{Quotas: quotas}, nil
}
