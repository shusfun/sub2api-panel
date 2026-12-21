package userproxy

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const (
	pathOfficialModelPlaza = "/api/v1/model-plaza"
	maxPublicAPIKeyLen     = 512
)

var rlPublicKeyUsageIP = standalone.RateRule{
	Scope:  "public:key-usage:ip",
	Limit:  30,
	Window: time.Minute,
}

// KeyUsageTotalsView projects aggregated key usage counters with int64 micro-USD cost.
type KeyUsageTotalsView struct {
	Requests         int64 `json:"requests"`
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	ActualCostMicros int64 `json:"actual_cost_micros"`
}

// KeyUsageRateLimitView projects one configured rate-limit window with int64 micro-USD amounts.
type KeyUsageRateLimitView struct {
	Window          string `json:"window"`
	LimitMicros     int64  `json:"limit_micros"`
	UsedMicros      int64  `json:"used_micros"`
	RemainingMicros int64  `json:"remaining_micros"`
	ResetAt         string `json:"reset_at,omitempty"`
}

// KeyUsageDailyView projects one daily usage bucket with int64 micro-USD cost.
type KeyUsageDailyView struct {
	Date             string `json:"date"`
	Requests         int64  `json:"requests"`
	TotalTokens      int64  `json:"total_tokens"`
	ActualCostMicros int64  `json:"actual_cost_micros"`
}

// KeyUsageModelView projects one model breakdown row with int64 micro-USD cost.
// Upstream account_cost is intentionally omitted.
type KeyUsageModelView struct {
	Model            string `json:"model"`
	Requests         int64  `json:"requests"`
	TotalTokens      int64  `json:"total_tokens"`
	ActualCostMicros int64  `json:"actual_cost_micros"`
}

// PublicKeyUsageView is the strict whitelisted response for GET /api/public/key-usage.
// The caller's API key is never echoed in any field.
type PublicKeyUsageView struct {
	Mode            string                  `json:"mode"`
	IsValid         bool                    `json:"is_valid"`
	Status          string                  `json:"status,omitempty"`
	PlanName        string                  `json:"plan_name,omitempty"`
	BalanceMicros   *int64                  `json:"balance_micros,omitempty"`
	LimitMicros     *int64                  `json:"limit_micros,omitempty"`
	UsedMicros      *int64                  `json:"used_micros,omitempty"`
	RemainingMicros *int64                  `json:"remaining_micros,omitempty"`
	ExpiresAt       string                  `json:"expires_at,omitempty"`
	Today           *KeyUsageTotalsView     `json:"today,omitempty"`
	Total           *KeyUsageTotalsView     `json:"total,omitempty"`
	RateLimits      []KeyUsageRateLimitView `json:"rate_limits,omitempty"`
	DailyUsage      []KeyUsageDailyView     `json:"daily_usage,omitempty"`
	ModelStats      []KeyUsageModelView     `json:"model_stats,omitempty"`
}

func extractPublicAPIKey(r *http.Request) (string, error) {
	q := r.URL.Query()
	if q.Has("key") || q.Has("api_key") {
		return "", platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	var raw string
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		scheme, token, ok := strings.Cut(auth, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return "", platform.Fail(http.StatusUnauthorized, "invalid_credentials")
		}
		raw = strings.TrimSpace(token)
	} else if xKey := strings.TrimSpace(r.Header.Get("X-API-Key")); xKey != "" {
		raw = xKey
	}
	if raw == "" {
		return "", platform.Fail(http.StatusUnauthorized, "invalid_credentials")
	}
	if len(raw) > maxPublicAPIKeyLen || strings.ContainsAny(raw, " \t\r\n") {
		return "", platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	return raw, nil
}

func parsePublicKeyUsageQuery(r *http.Request) (url.Values, error) {
	in := r.URL.Query()
	out := url.Values{}
	if sd := strings.TrimSpace(in.Get("start_date")); sd != "" {
		if _, err := time.Parse("2006-01-02", sd); err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		out.Set("start_date", sd)
	}
	if ed := strings.TrimSpace(in.Get("end_date")); ed != "" {
		if _, err := time.Parse("2006-01-02", ed); err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		out.Set("end_date", ed)
	}
	if out.Has("start_date") != out.Has("end_date") {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if out.Has("start_date") && out.Get("start_date") > out.Get("end_date") {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if rawDays := strings.TrimSpace(in.Get("days")); rawDays != "" {
		d, err := strconv.Atoi(rawDays)
		if err != nil || d < 1 || d > 90 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		out.Set("days", strconv.Itoa(d))
	}
	if tz := strings.TrimSpace(in.Get("timezone")); tz != "" {
		if len(tz) > 64 || strings.ContainsAny(tz, "\r\n\t ") {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		out.Set("timezone", tz)
	}
	return out, nil
}

func mapPublicKeyUsageError(err *official.UpstreamError) error {
	if err == nil {
		return nil
	}
	reason := strings.ToUpper(err.Reason)
	switch {
	case err.Status == http.StatusTooManyRequests || reason == "INVALID_AUTH_RATE_LIMITED":
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	case err.Status == http.StatusUnauthorized:
		return platform.Fail(http.StatusUnauthorized, "invalid_credentials")
	case err.Status == http.StatusForbidden || reason == "API_KEY_DISABLED":
		return platform.Fail(http.StatusForbidden, "account_disabled")
	case err.Status == http.StatusBadRequest:
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	case err.Status == http.StatusGatewayTimeout:
		return platform.Fail(http.StatusGatewayTimeout, "official_unavailable")
	default:
		return platform.Fail(http.StatusBadGateway, "official_unavailable")
	}
}

func projectPublicKeyUsage(raw json.RawMessage) (PublicKeyUsageView, error) {
	type wireTotals struct {
		Requests     int64    `json:"requests"`
		InputTokens  int64    `json:"input_tokens"`
		OutputTokens int64    `json:"output_tokens"`
		TotalTokens  int64    `json:"total_tokens"`
		Cost         float64  `json:"cost"`
		ActualCost   *float64 `json:"actual_cost"`
	}
	type wireQuota struct {
		Limit     float64 `json:"limit"`
		Used      float64 `json:"used"`
		Remaining float64 `json:"remaining"`
	}
	type wireRateLimit struct {
		Window    string  `json:"window"`
		Limit     float64 `json:"limit"`
		Used      float64 `json:"used"`
		Remaining float64 `json:"remaining"`
		ResetAt   string  `json:"reset_at"`
	}
	type wireSubscription struct {
		ExpiresAt string `json:"expires_at"`
	}
	type wireUsage struct {
		Today *wireTotals `json:"today"`
		Total *wireTotals `json:"total"`
	}
	type wireDaily struct {
		Date        string   `json:"date"`
		Requests    int64    `json:"requests"`
		TotalTokens int64    `json:"total_tokens"`
		Cost        float64  `json:"cost"`
		ActualCost  *float64 `json:"actual_cost"`
	}
	type wireModel struct {
		Model       string   `json:"model"`
		Requests    int64    `json:"requests"`
		TotalTokens int64    `json:"total_tokens"`
		Cost        float64  `json:"cost"`
		ActualCost  *float64 `json:"actual_cost"`
	}
	type wire struct {
		Mode         string            `json:"mode"`
		IsValid      bool              `json:"isValid"`
		Status       string            `json:"status"`
		PlanName     string            `json:"planName"`
		Balance      *float64          `json:"balance"`
		Remaining    *float64          `json:"remaining"`
		ExpiresAt    string            `json:"expires_at"`
		Quota        *wireQuota        `json:"quota"`
		Subscription *wireSubscription `json:"subscription"`
		RateLimits   []wireRateLimit   `json:"rate_limits"`
		Usage        *wireUsage        `json:"usage"`
		DailyUsage   []wireDaily       `json:"daily_usage"`
		ModelStats   []wireModel       `json:"model_stats"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return PublicKeyUsageView{}, err
	}
	mode := w.Mode
	if mode != "quota_limited" && mode != "unrestricted" {
		return PublicKeyUsageView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	balMicros, err := moneyPtrToMicros(w.Balance)
	if err != nil {
		return PublicKeyUsageView{}, err
	}
	out := PublicKeyUsageView{
		Mode:          mode,
		IsValid:       w.IsValid,
		Status:        w.Status,
		PlanName:      w.PlanName,
		BalanceMicros: balMicros,
		ExpiresAt:     w.ExpiresAt,
	}
	if out.ExpiresAt == "" && w.Subscription != nil {
		out.ExpiresAt = w.Subscription.ExpiresAt
	}
	if w.Quota != nil {
		lim, err := moneyToMicros(w.Quota.Limit)
		if err != nil {
			return PublicKeyUsageView{}, err
		}
		used, err := moneyToMicros(w.Quota.Used)
		if err != nil {
			return PublicKeyUsageView{}, err
		}
		rem, err := moneyToMicros(w.Quota.Remaining)
		if err != nil {
			return PublicKeyUsageView{}, err
		}
		out.LimitMicros = &lim
		out.UsedMicros = &used
		out.RemainingMicros = &rem
	} else if w.Remaining != nil && *w.Remaining >= 0 {
		rem, err := moneyPtrToMicros(w.Remaining)
		if err != nil {
			return PublicKeyUsageView{}, err
		}
		out.RemainingMicros = rem
	}
	pickCost := func(actual *float64, fallback float64) (int64, error) {
		if actual != nil {
			return moneyToMicros(*actual)
		}
		return moneyToMicros(fallback)
	}
	if w.Usage != nil {
		if w.Usage.Today != nil {
			cost, err := pickCost(w.Usage.Today.ActualCost, w.Usage.Today.Cost)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			out.Today = &KeyUsageTotalsView{
				Requests:         w.Usage.Today.Requests,
				InputTokens:      w.Usage.Today.InputTokens,
				OutputTokens:     w.Usage.Today.OutputTokens,
				TotalTokens:      w.Usage.Today.TotalTokens,
				ActualCostMicros: cost,
			}
		}
		if w.Usage.Total != nil {
			cost, err := pickCost(w.Usage.Total.ActualCost, w.Usage.Total.Cost)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			out.Total = &KeyUsageTotalsView{
				Requests:         w.Usage.Total.Requests,
				InputTokens:      w.Usage.Total.InputTokens,
				OutputTokens:     w.Usage.Total.OutputTokens,
				TotalTokens:      w.Usage.Total.TotalTokens,
				ActualCostMicros: cost,
			}
		}
	}
	if len(w.RateLimits) > 0 {
		out.RateLimits = make([]KeyUsageRateLimitView, 0, len(w.RateLimits))
		for _, rl := range w.RateLimits {
			lim, err := moneyToMicros(rl.Limit)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			used, err := moneyToMicros(rl.Used)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			rem, err := moneyToMicros(rl.Remaining)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			out.RateLimits = append(out.RateLimits, KeyUsageRateLimitView{
				Window:          rl.Window,
				LimitMicros:     lim,
				UsedMicros:      used,
				RemainingMicros: rem,
				ResetAt:         rl.ResetAt,
			})
		}
	}
	if len(w.DailyUsage) > 0 {
		out.DailyUsage = make([]KeyUsageDailyView, 0, len(w.DailyUsage))
		for _, d := range w.DailyUsage {
			cost, err := pickCost(d.ActualCost, d.Cost)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			out.DailyUsage = append(out.DailyUsage, KeyUsageDailyView{
				Date:             d.Date,
				Requests:         d.Requests,
				TotalTokens:      d.TotalTokens,
				ActualCostMicros: cost,
			})
		}
	}
	if len(w.ModelStats) > 0 {
		out.ModelStats = make([]KeyUsageModelView, 0, len(w.ModelStats))
		for _, m := range w.ModelStats {
			cost, err := pickCost(m.ActualCost, m.Cost)
			if err != nil {
				return PublicKeyUsageView{}, err
			}
			out.ModelStats = append(out.ModelStats, KeyUsageModelView{
				Model:            m.Model,
				Requests:         m.Requests,
				TotalTokens:      m.TotalTokens,
				ActualCostMicros: cost,
			})
		}
	}
	return out, nil
}

func (p *proxy) handlePublicKeyUsage(w http.ResponseWriter, r *http.Request) {
	if p.deps.Official == nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "official_unavailable"))
		return
	}
	clientIP := p.clientIP(r)
	if err := p.limiter.Allow(r.Context(), rlPublicKeyUsageIP, clientIP); err != nil {
		platform.WriteError(w, r, err)
		return
	}
	apiKey, err := extractPublicAPIKey(r)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	query, err := parsePublicKeyUsageQuery(r)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	raw, upErr := p.deps.Official.GetPublicKeyUsage(r.Context(), apiKey, query)
	if upErr != nil {
		platform.WriteError(w, r, mapPublicKeyUsageError(upErr))
		return
	}
	view, err := projectPublicKeyUsage(raw)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, view)
}

func (p *proxy) handlePublicModelPlaza(w http.ResponseWriter, r *http.Request) {
	if p.deps.Official == nil {
		platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "not_found"))
		return
	}
	snap, ok := p.deps.Official.GetPublicSettings(r.Context())
	if !ok || !snap.ModelPlazaEnabled || snap.ModelPlazaRequireAuth {
		platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "not_found"))
		return
	}
	raw, err := p.deps.Official.DoEnvelope(r.Context(), http.MethodGet, pathOfficialModelPlaza, "", nil)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	projected, err := projectModelPlaza(raw)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, projected)
}
