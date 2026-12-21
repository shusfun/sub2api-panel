package gate

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
)

// OpsSampler samples aggregate real-time ops telemetry from the local official
// Sub2API instance without exporting raw logs, credentials, or error messages.
type OpsSampler struct {
	BaseURL     string
	AdminAPIKey string
	HTTPClient  *http.Client
	NowFn       func() time.Time
}

func (s *OpsSampler) now() time.Time {
	if s.NowFn != nil {
		return s.NowFn().UTC()
	}
	return time.Now().UTC()
}

func (s *OpsSampler) getData(ctx context.Context, path string, dst any) bool {
	base := strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if base == "" {
		return false
	}
	u, err := url.Parse(base + path)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false
	}
	if key := strings.TrimSpace(s.AdminAPIKey); key != "" {
		req.Header.Set("X-API-Key", key)
	}
	hc := s.HTTPClient
	if hc == nil {
		hc = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return false
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err == nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, dst) == nil
	}
	return json.Unmarshal(raw, dst) == nil
}

// Sample queries local official ops endpoints and constructs a bounded OpsRealtimeSample.
// Returns nil when no endpoint responded successfully.
func (s *OpsSampler) Sample(ctx context.Context) *fleetproto.OpsRealtimeSample {
	if s == nil || strings.TrimSpace(s.BaseURL) == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	out := &fleetproto.OpsRealtimeSample{ObservedAt: s.now()}
	gotAny := false

	// 1. Concurrency
	var conc struct {
		Enabled  bool `json:"enabled"`
		Platform map[string]struct {
			Platform       string  `json:"platform"`
			CurrentInUse   int64   `json:"current_in_use"`
			MaxCapacity    int64   `json:"max_capacity"`
			LoadPercentage float64 `json:"load_percentage"`
			WaitingInQueue int64   `json:"waiting_in_queue"`
		} `json:"platform"`
		Group map[string]struct {
			GroupID        int64   `json:"group_id"`
			GroupName      string  `json:"group_name"`
			Platform       string  `json:"platform"`
			CurrentInUse   int64   `json:"current_in_use"`
			MaxCapacity    int64   `json:"max_capacity"`
			LoadPercentage float64 `json:"load_percentage"`
			WaitingInQueue int64   `json:"waiting_in_queue"`
		} `json:"group"`
		Account map[string]struct {
			AccountID      int64   `json:"account_id"`
			AccountName    string  `json:"account_name"`
			Platform       string  `json:"platform"`
			GroupID        int64   `json:"group_id"`
			GroupName      string  `json:"group_name"`
			CurrentInUse   int64   `json:"current_in_use"`
			MaxCapacity    int64   `json:"max_capacity"`
			LoadPercentage float64 `json:"load_percentage"`
			WaitingInQueue int64   `json:"waiting_in_queue"`
		} `json:"account"`
	}
	platMap := map[string]*fleetproto.OpsPlatformSample{}
	grpMap := map[int64]*fleetproto.OpsGroupSample{}
	accMap := map[int64]*fleetproto.OpsAccountSample{}

	if s.getData(cctx, "/api/v1/admin/ops/concurrency", &conc) {
		gotAny = true
		out.Enabled = conc.Enabled
		for k, p := range conc.Platform {
			name := strings.TrimSpace(p.Platform)
			if name == "" {
				name = k
			}
			platMap[name] = &fleetproto.OpsPlatformSample{
				Platform:       clampStr(name, 64),
				CurrentInUse:   nonNeg(p.CurrentInUse),
				MaxCapacity:    nonNeg(p.MaxCapacity),
				LoadPercentage: clampLoad(p.LoadPercentage),
				WaitingInQueue: nonNeg(p.WaitingInQueue),
			}
		}
		for _, g := range conc.Group {
			if g.GroupID < 0 {
				continue
			}
			grpMap[g.GroupID] = &fleetproto.OpsGroupSample{
				GroupID:        g.GroupID,
				GroupName:      clampStr(g.GroupName, 120),
				Platform:       clampStr(g.Platform, 64),
				CurrentInUse:   nonNeg(g.CurrentInUse),
				MaxCapacity:    nonNeg(g.MaxCapacity),
				LoadPercentage: clampLoad(g.LoadPercentage),
				WaitingInQueue: nonNeg(g.WaitingInQueue),
			}
		}
		for _, a := range conc.Account {
			if a.AccountID <= 0 {
				continue
			}
			accMap[a.AccountID] = &fleetproto.OpsAccountSample{
				AccountID:      a.AccountID,
				AccountName:    clampStr(a.AccountName, 120),
				Platform:       clampStr(a.Platform, 64),
				GroupID:        nonNeg(a.GroupID),
				GroupName:      clampStr(a.GroupName, 120),
				CurrentInUse:   nonNeg(a.CurrentInUse),
				MaxCapacity:    nonNeg(a.MaxCapacity),
				LoadPercentage: clampLoad(a.LoadPercentage),
				WaitingInQueue: nonNeg(a.WaitingInQueue),
			}
		}
	}

	// 2. Account availability (merge into platform/group/account slices).
	var avail struct {
		Enabled  bool `json:"enabled"`
		Platform map[string]struct {
			Platform       string `json:"platform"`
			TotalAccounts  int64  `json:"total_accounts"`
			AvailableCount int64  `json:"available_count"`
			RateLimitCount int64  `json:"rate_limit_count"`
			ErrorCount     int64  `json:"error_count"`
		} `json:"platform"`
		Group map[string]struct {
			GroupID        int64  `json:"group_id"`
			GroupName      string `json:"group_name"`
			Platform       string `json:"platform"`
			TotalAccounts  int64  `json:"total_accounts"`
			AvailableCount int64  `json:"available_count"`
			RateLimitCount int64  `json:"rate_limit_count"`
			ErrorCount     int64  `json:"error_count"`
		} `json:"group"`
		Account map[string]struct {
			AccountID              int64      `json:"account_id"`
			AccountName            string     `json:"account_name"`
			Platform               string     `json:"platform"`
			GroupID                int64      `json:"group_id"`
			GroupName              string     `json:"group_name"`
			Status                 string     `json:"status"`
			IsAvailable            bool       `json:"is_available"`
			IsRateLimited          bool       `json:"is_rate_limited"`
			IsOverloaded           bool       `json:"is_overloaded"`
			HasError               bool       `json:"has_error"`
			RateLimitResetAt       *time.Time `json:"rate_limit_reset_at"`
			RateLimitRemainingSec  *int64     `json:"rate_limit_remaining_sec"`
			OverloadUntil          *time.Time `json:"overload_until"`
			OverloadRemainingSec   *int64     `json:"overload_remaining_sec"`
			TempUnschedulableUntil *time.Time `json:"temp_unschedulable_until"`
		} `json:"account"`
	}
	if s.getData(cctx, "/api/v1/admin/ops/account-availability", &avail) {
		gotAny = true
		if avail.Enabled {
			out.Enabled = true
		}
		for k, p := range avail.Platform {
			name := strings.TrimSpace(p.Platform)
			if name == "" {
				name = k
			}
			dst := platMap[name]
			if dst == nil {
				dst = &fleetproto.OpsPlatformSample{Platform: clampStr(name, 64)}
				platMap[name] = dst
			}
			dst.TotalAccounts = nonNeg(p.TotalAccounts)
			dst.AvailableCount = nonNeg(p.AvailableCount)
			dst.RateLimitCount = nonNeg(p.RateLimitCount)
			dst.ErrorCount = nonNeg(p.ErrorCount)
		}
		for _, g := range avail.Group {
			if g.GroupID < 0 {
				continue
			}
			dst := grpMap[g.GroupID]
			if dst == nil {
				dst = &fleetproto.OpsGroupSample{
					GroupID:   g.GroupID,
					GroupName: clampStr(g.GroupName, 120),
					Platform:  clampStr(g.Platform, 64),
				}
				grpMap[g.GroupID] = dst
			}
			dst.TotalAccounts = nonNeg(g.TotalAccounts)
			dst.AvailableCount = nonNeg(g.AvailableCount)
			dst.RateLimitCount = nonNeg(g.RateLimitCount)
			dst.ErrorCount = nonNeg(g.ErrorCount)
		}
		for _, a := range avail.Account {
			if a.AccountID <= 0 {
				continue
			}
			dst := accMap[a.AccountID]
			if dst == nil {
				dst = &fleetproto.OpsAccountSample{
					AccountID:   a.AccountID,
					AccountName: clampStr(a.AccountName, 120),
					Platform:    clampStr(a.Platform, 64),
					GroupID:     nonNeg(a.GroupID),
					GroupName:   clampStr(a.GroupName, 120),
				}
				accMap[a.AccountID] = dst
			}
			dst.Status = clampStr(a.Status, 40)
			dst.IsAvailable = a.IsAvailable
			dst.IsRateLimited = a.IsRateLimited
			dst.IsOverloaded = a.IsOverloaded
			dst.HasError = a.HasError
			if a.RateLimitResetAt != nil {
				dst.RateLimitResetAt = a.RateLimitResetAt.UTC().Format(time.RFC3339)
			}
			if a.RateLimitRemainingSec != nil {
				dst.RateLimitRemainingSec = nonNeg(*a.RateLimitRemainingSec)
			}
			if a.OverloadUntil != nil {
				dst.OverloadUntil = a.OverloadUntil.UTC().Format(time.RFC3339)
			}
			if a.OverloadRemainingSec != nil {
				dst.OverloadRemainingSec = nonNeg(*a.OverloadRemainingSec)
			}
			if a.TempUnschedulableUntil != nil {
				dst.TempUnschedulableUntil = a.TempUnschedulableUntil.UTC().Format(time.RFC3339)
			}
		}
	}

	// 3. Active user concurrency
	var userConc struct {
		Enabled bool `json:"enabled"`
		User    map[string]struct {
			UserID         int64   `json:"user_id"`
			UserEmail      string  `json:"user_email"`
			Username       string  `json:"username"`
			CurrentInUse   int64   `json:"current_in_use"`
			MaxCapacity    int64   `json:"max_capacity"`
			LoadPercentage float64 `json:"load_percentage"`
			WaitingInQueue int64   `json:"waiting_in_queue"`
		} `json:"user"`
	}
	if s.getData(cctx, "/api/v1/admin/ops/user-concurrency", &userConc) {
		gotAny = true
		if userConc.Enabled {
			out.Enabled = true
		}
		users := make([]fleetproto.OpsUserSample, 0, len(userConc.User))
		for _, u := range userConc.User {
			if u.UserID <= 0 {
				continue
			}
			users = append(users, fleetproto.OpsUserSample{
				UserID:         u.UserID,
				UserEmail:      clampStr(u.UserEmail, 120),
				Username:       clampStr(u.Username, 80),
				CurrentInUse:   nonNeg(u.CurrentInUse),
				MaxCapacity:    nonNeg(u.MaxCapacity),
				LoadPercentage: clampLoad(u.LoadPercentage),
				WaitingInQueue: nonNeg(u.WaitingInQueue),
			})
		}
		sort.Slice(users, func(i, j int) bool {
			if users[i].CurrentInUse != users[j].CurrentInUse {
				return users[i].CurrentInUse > users[j].CurrentInUse
			}
			return users[i].UserID < users[j].UserID
		})
		if len(users) > fleetproto.MaxOpsUsers {
			users = users[:fleetproto.MaxOpsUsers]
		}
		out.Users = users
	}

	// 4. Realtime traffic (1m window)
	var rt struct {
		Enabled bool `json:"enabled"`
		Summary *struct {
			QPS fleetproto.OpsRateSample `json:"qps"`
			TPS fleetproto.OpsRateSample `json:"tps"`
		} `json:"summary"`
	}
	if s.getData(cctx, "/api/v1/admin/ops/realtime-traffic?window=1min", &rt) {
		gotAny = true
		if rt.Summary != nil {
			out.QPS = sanitizeRate(rt.Summary.QPS)
			out.TPS = sanitizeRate(rt.Summary.TPS)
		}
	}

	// 5. Short-window dashboard overview (5m)
	var ov struct {
		HealthScore        *float64 `json:"health_score"`
		SuccessCount       int64    `json:"success_count"`
		ErrorCountTotal    int64    `json:"error_count_total"`
		BusinessLimited    int64    `json:"business_limited_count"`
		ErrorCountSLA      int64    `json:"error_count_sla"`
		RequestCountTotal  int64    `json:"request_count_total"`
		RequestCountSLA    int64    `json:"request_count_sla"`
		TokenConsumed      int64    `json:"token_consumed"`
		SLA                float64  `json:"sla"`
		ErrorRate          float64  `json:"error_rate"`
		UpstreamErrorRate  float64  `json:"upstream_error_rate"`
		UpstreamExcl429529 int64    `json:"upstream_error_count_excl_429_529"`
		Upstream429Count   int64    `json:"upstream_429_count"`
		Upstream529Count   int64    `json:"upstream_529_count"`
		Duration           struct {
			P50 *float64 `json:"p50_ms"`
			P90 *float64 `json:"p90_ms"`
			P95 *float64 `json:"p95_ms"`
			P99 *float64 `json:"p99_ms"`
			Avg *float64 `json:"avg_ms"`
			Max *float64 `json:"max_ms"`
		} `json:"duration"`
		TTFT struct {
			P50 *float64 `json:"p50_ms"`
			P90 *float64 `json:"p90_ms"`
			P95 *float64 `json:"p95_ms"`
			P99 *float64 `json:"p99_ms"`
			Avg *float64 `json:"avg_ms"`
			Max *float64 `json:"max_ms"`
		} `json:"ttft"`
		SystemMetrics *struct {
			CPUUsagePercent    *float64 `json:"cpu_usage_percent"`
			MemoryUsedMB       *float64 `json:"memory_used_mb"`
			MemoryTotalMB      *float64 `json:"memory_total_mb"`
			MemoryUsagePercent *float64 `json:"memory_usage_percent"`
			DBOK               *bool    `json:"db_ok"`
			RedisOK            *bool    `json:"redis_ok"`
			GoroutineCount     *int64   `json:"goroutine_count"`
			ConcurrencyQueue   *int64   `json:"concurrency_queue_depth"`
			AccountSwitchCount *int64   `json:"account_switch_count"`
		} `json:"system_metrics"`
	}
	if s.getData(cctx, "/api/v1/admin/ops/dashboard/overview?time_range=5m", &ov) {
		gotAny = true
		out.HealthScore = optNonNeg(ov.HealthScore)
		out.SuccessCount = nonNeg(ov.SuccessCount)
		out.ErrorCountTotal = nonNeg(ov.ErrorCountTotal)
		out.BusinessLimited = nonNeg(ov.BusinessLimited)
		out.ErrorCountSLA = nonNeg(ov.ErrorCountSLA)
		out.RequestCountTotal = nonNeg(ov.RequestCountTotal)
		out.RequestCountSLA = nonNeg(ov.RequestCountSLA)
		out.TokenConsumed = nonNeg(ov.TokenConsumed)
		out.SLA = nonNegF(ov.SLA)
		out.ErrorRate = nonNegF(ov.ErrorRate)
		out.UpstreamErrorRate = nonNegF(ov.UpstreamErrorRate)
		out.UpstreamExcl429529 = nonNeg(ov.UpstreamExcl429529)
		out.Upstream429Count = nonNeg(ov.Upstream429Count)
		out.Upstream529Count = nonNeg(ov.Upstream529Count)
		out.DurationP50MS = optNonNeg(ov.Duration.P50)
		out.DurationP90MS = optNonNeg(ov.Duration.P90)
		out.DurationP95MS = optNonNeg(ov.Duration.P95)
		out.DurationP99MS = optNonNeg(ov.Duration.P99)
		out.DurationAvgMS = optNonNeg(ov.Duration.Avg)
		out.DurationMaxMS = optNonNeg(ov.Duration.Max)
		out.TTFTP50MS = optNonNeg(ov.TTFT.P50)
		out.TTFTP90MS = optNonNeg(ov.TTFT.P90)
		out.TTFTP95MS = optNonNeg(ov.TTFT.P95)
		out.TTFTP99MS = optNonNeg(ov.TTFT.P99)
		out.TTFTAvgMS = optNonNeg(ov.TTFT.Avg)
		out.TTFTMaxMS = optNonNeg(ov.TTFT.Max)
		if ov.SystemMetrics != nil {
			out.CPUUsagePercent = optNonNeg(ov.SystemMetrics.CPUUsagePercent)
			out.MemoryUsedMB = optNonNeg(ov.SystemMetrics.MemoryUsedMB)
			out.MemoryTotalMB = optNonNeg(ov.SystemMetrics.MemoryTotalMB)
			out.MemoryUsagePercent = optNonNeg(ov.SystemMetrics.MemoryUsagePercent)
			out.DBOK = ov.SystemMetrics.DBOK
			out.RedisOK = ov.SystemMetrics.RedisOK
			out.GoroutineCount = ov.SystemMetrics.GoroutineCount
			out.ConcurrencyQueue = ov.SystemMetrics.ConcurrencyQueue
			out.AccountSwitchCount = ov.SystemMetrics.AccountSwitchCount
		}
	}

	if !gotAny {
		return nil
	}

	for _, p := range platMap {
		out.Platforms = append(out.Platforms, *p)
	}
	sort.Slice(out.Platforms, func(i, j int) bool { return out.Platforms[i].Platform < out.Platforms[j].Platform })
	if len(out.Platforms) > fleetproto.MaxOpsPlatforms {
		out.Platforms = out.Platforms[:fleetproto.MaxOpsPlatforms]
	}

	for _, g := range grpMap {
		out.Groups = append(out.Groups, *g)
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		if out.Groups[i].CurrentInUse != out.Groups[j].CurrentInUse {
			return out.Groups[i].CurrentInUse > out.Groups[j].CurrentInUse
		}
		return out.Groups[i].GroupID < out.Groups[j].GroupID
	})
	if len(out.Groups) > fleetproto.MaxOpsGroups {
		out.Groups = out.Groups[:fleetproto.MaxOpsGroups]
	}

	for _, a := range accMap {
		out.Accounts = append(out.Accounts, *a)
	}
	sort.Slice(out.Accounts, func(i, j int) bool {
		if out.Accounts[i].HasError != out.Accounts[j].HasError {
			return out.Accounts[i].HasError
		}
		if out.Accounts[i].IsRateLimited != out.Accounts[j].IsRateLimited {
			return out.Accounts[i].IsRateLimited
		}
		if out.Accounts[i].CurrentInUse != out.Accounts[j].CurrentInUse {
			return out.Accounts[i].CurrentInUse > out.Accounts[j].CurrentInUse
		}
		return out.Accounts[i].AccountID < out.Accounts[j].AccountID
	})
	if len(out.Accounts) > fleetproto.MaxOpsAccounts {
		out.Accounts = out.Accounts[:fleetproto.MaxOpsAccounts]
	}

	return out
}

func clampStr(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func nonNeg(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func nonNegF(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

func optNonNeg(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
		return nil
	}
	cp := *v
	return &cp
}

func clampLoad(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 1000 {
		return 1000
	}
	return v
}

func sanitizeRate(r fleetproto.OpsRateSample) fleetproto.OpsRateSample {
	return fleetproto.OpsRateSample{
		Current: nonNegF(r.Current),
		Peak:    nonNegF(r.Peak),
		Avg:     nonNegF(r.Avg),
	}
}
