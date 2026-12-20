package observe

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type opsRateView struct {
	Current float64 `json:"current"`
	Peak    float64 `json:"peak"`
	Avg     float64 `json:"avg"`
}

type opsPercentilesView struct {
	P50 *float64 `json:"p50_ms"`
	P90 *float64 `json:"p90_ms"`
	P95 *float64 `json:"p95_ms"`
	P99 *float64 `json:"p99_ms"`
	Avg *float64 `json:"avg_ms"`
	Max *float64 `json:"max_ms"`
}

type opsSystemMetricsView struct {
	CPUUsagePercent    *float64 `json:"cpu_usage_percent"`
	MemoryUsedMB       *float64 `json:"memory_used_mb"`
	MemoryTotalMB      *float64 `json:"memory_total_mb"`
	MemoryUsagePercent *float64 `json:"memory_usage_percent"`
	DBOK               *bool    `json:"db_ok"`
	RedisOK            *bool    `json:"redis_ok"`
	GoroutineCount     *int64   `json:"goroutine_count"`
	ConcurrencyQueue   *int64   `json:"concurrency_queue_depth"`
	AccountSwitchCount *int64   `json:"account_switch_count"`
}

type opsOverviewSummary struct {
	StartTime          string                `json:"start_time"`
	EndTime            string                `json:"end_time"`
	Platform           string                `json:"platform"`
	GroupID            *int64                `json:"group_id"`
	HealthScore        *float64              `json:"health_score"`
	SuccessCount       int64                 `json:"success_count"`
	ErrorCountTotal    int64                 `json:"error_count_total"`
	BusinessLimited    int64                 `json:"business_limited_count"`
	ErrorCountSLA      int64                 `json:"error_count_sla"`
	RequestCountTotal  int64                 `json:"request_count_total"`
	RequestCountSLA    int64                 `json:"request_count_sla"`
	TokenConsumed      int64                 `json:"token_consumed"`
	SLA                float64               `json:"sla"`
	ErrorRate          float64               `json:"error_rate"`
	UpstreamErrorRate  float64               `json:"upstream_error_rate"`
	UpstreamExcl429529 int64                 `json:"upstream_error_count_excl_429_529"`
	Upstream429Count   int64                 `json:"upstream_429_count"`
	Upstream529Count   int64                 `json:"upstream_529_count"`
	QPS                opsRateView           `json:"qps"`
	TPS                opsRateView           `json:"tps"`
	Duration           opsPercentilesView    `json:"duration"`
	TTFT               opsPercentilesView    `json:"ttft"`
	SystemMetrics      *opsSystemMetricsView `json:"system_metrics"`
}

type opsThroughputPoint struct {
	BucketStart   string  `json:"bucket_start"`
	RequestCount  int64   `json:"request_count"`
	TokenConsumed int64   `json:"token_consumed"`
	SwitchCount   int64   `json:"switch_count"`
	QPS           float64 `json:"qps"`
	TPS           float64 `json:"tps"`
}

type opsErrorTrendPoint struct {
	BucketStart        string `json:"bucket_start"`
	ErrorCountTotal    int64  `json:"error_count_total"`
	BusinessLimited    int64  `json:"business_limited_count"`
	ErrorCountSLA      int64  `json:"error_count_sla"`
	UpstreamExcl429529 int64  `json:"upstream_error_count_excl_429_529"`
	Upstream429Count   int64  `json:"upstream_429_count"`
	Upstream529Count   int64  `json:"upstream_529_count"`
}

type opsLatencyBucket struct {
	Range string `json:"range"`
	Count int64  `json:"count"`
}

type opsErrorDistributionItem struct {
	StatusCode      int   `json:"status_code"`
	Total           int64 `json:"total"`
	SLA             int64 `json:"sla"`
	BusinessLimited int64 `json:"business_limited"`
}

type opsOverviewView struct {
	GeneratedAt       string                     `json:"generated_at"`
	Overview          opsOverviewSummary         `json:"overview"`
	ThroughputPoints  []opsThroughputPoint       `json:"throughput_points"`
	ErrorPoints       []opsErrorTrendPoint       `json:"error_points"`
	LatencyBuckets    []opsLatencyBucket         `json:"latency_buckets"`
	LLMLatencyBuckets []opsLatencyBucket         `json:"llm_latency_buckets"`
	TTFT              opsPercentilesView         `json:"ttft"`
	TTFTBuckets       []opsLatencyBucket         `json:"ttft_buckets"`
	ErrorDistribution []opsErrorDistributionItem `json:"error_distribution"`
}

func validOpsTimeRange(value string) bool {
	switch value {
	case "", "5m", "30m", "1h", "6h", "24h":
		return true
	default:
		return false
	}
}

func parseOpsScopeQuery(raw url.Values) (url.Values, error) {
	out := url.Values{}
	timeRange := strings.TrimSpace(raw.Get("time_range"))
	if !validOpsTimeRange(timeRange) {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if timeRange == "" {
		timeRange = "1h"
	}
	out.Set("time_range", timeRange)
	if plat := strings.TrimSpace(raw.Get("platform")); plat != "" {
		if len(plat) > 50 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		out.Set("platform", plat)
	}
	if groupRaw := strings.TrimSpace(raw.Get("group_id")); groupRaw != "" {
		groupID, err := strconv.ParseInt(groupRaw, 10, 64)
		if err != nil || groupID < 1 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		out.Set("group_id", strconv.FormatInt(groupID, 10))
	}
	if raw.Has("site") || raw.Has("site_id") {
		return nil, platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
	}
	if raw.Has("site_key") {
		out.Set("site_key", strings.TrimSpace(raw.Get("site_key")))
	}
	return out, nil
}

func opsOverview(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		params, err := parseOpsScopeQuery(r.URL.Query())
		if err != nil {
			return err
		}
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, params)
		if err != nil {
			return err
		}
		view, err := fetchOpsOverview(s, r.Context(), allSites, siteIDs, params)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

// fetchOpsOverview constructs operational overview metrics strictly from center DB
// tables (Site health snapshots, UsageHour rollups, and PatrolRun latency samples).
func fetchOpsOverview(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, params url.Values) (opsOverviewView, error) {
	now := time.Now().UTC()
	timeRange := params.Get("time_range")
	window := opsTimeWindow(timeRange)
	start := now.Add(-window)
	var groupFilter *int64
	if raw := params.Get("group_id"); raw != "" {
		if gid, err := strconv.ParseInt(raw, 10, 64); err == nil && gid > 0 {
			groupFilter = &gid
		}
	}

	view := opsOverviewView{
		GeneratedAt: now.Format(time.RFC3339),
		Overview: opsOverviewSummary{
			StartTime: start.Format(time.RFC3339),
			EndTime:   now.Format(time.RFC3339),
			Platform:  params.Get("platform"),
			GroupID:   groupFilter,
		},
		ThroughputPoints:  []opsThroughputPoint{},
		ErrorPoints:       []opsErrorTrendPoint{},
		LatencyBuckets:    []opsLatencyBucket{},
		LLMLatencyBuckets: []opsLatencyBucket{},
		TTFTBuckets:       []opsLatencyBucket{},
		ErrorDistribution: []opsErrorDistributionItem{},
	}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return view, nil
	}

	// Site gateway health metrics from center Site snapshots.
	sq := s.Database.Site.Query().Where(site.LastHealthAtGT(0))
	if !allSites {
		intIDs := make([]int, 0, len(siteIDs))
		for _, id := range siteIDs {
			intIDs = append(intIDs, int(id))
		}
		sq = sq.Where(site.IDIn(intIDs...))
	}
	if sites, err := sq.Select(site.FieldGatewayErrorRatePpm, site.FieldGatewayLatencyMs).Limit(1000).All(ctx); err == nil && len(sites) > 0 {
		var errPPMSum, latSum int64
		for _, st := range sites {
			errPPMSum += st.GatewayErrorRatePpm
			latSum += st.GatewayLatencyMs
		}
		avgErrPct := float64(errPPMSum/int64(len(sites))) / 10000.0
		view.Overview.ErrorRate = avgErrPct
		view.Overview.SLA = max(0, 100.0-avgErrPct)
		score := view.Overview.SLA
		view.Overview.HealthScore = &score
		if avgLat := float64(latSum) / float64(len(sites)); avgLat > 0 {
			view.Overview.Duration.Avg = &avgLat
		}
		dbOK := true
		view.Overview.SystemMetrics = &opsSystemMetricsView{DBOK: &dbOK}
	}

	// Throughput & totals from UsageHour rollups.
	startHour := start.Truncate(time.Hour).Unix()
	hq := s.Database.UsageHour.Query().Where(usagehour.HourGTE(startHour))
	if !allSites {
		hq = hq.Where(usagehour.SiteIDIn(siteIDs...))
	}
	if groupFilter != nil {
		hq = hq.Where(usagehour.GroupIDEQ(*groupFilter))
	}
	if rows, err := hq.Limit(50000).All(ctx); err == nil {
		byHour := make(map[int64]*opsThroughputPoint)
		var totalReqs, totalTokens int64
		for _, r := range rows {
			tok := r.InputTokens + r.OutputTokens + r.CacheReadTokens + r.CacheWriteTokens
			totalReqs += r.Requests
			totalTokens += tok
			pt := byHour[r.Hour]
			if pt == nil {
				pt = &opsThroughputPoint{BucketStart: time.Unix(r.Hour, 0).UTC().Format(time.RFC3339)}
				byHour[r.Hour] = pt
			}
			pt.RequestCount += r.Requests
			pt.TokenConsumed += tok
		}
		hours := make([]int64, 0, len(byHour))
		for h := range byHour {
			hours = append(hours, h)
		}
		sort.Slice(hours, func(i, j int) bool { return hours[i] < hours[j] })
		var peakQPS, peakTPS float64
		for _, h := range hours {
			pt := byHour[h]
			pt.QPS = float64(pt.RequestCount) / 3600.0
			pt.TPS = float64(pt.TokenConsumed) / 3600.0
			if pt.QPS > peakQPS {
				peakQPS = pt.QPS
			}
			if pt.TPS > peakTPS {
				peakTPS = pt.TPS
			}
			view.ThroughputPoints = append(view.ThroughputPoints, *pt)
		}
		view.Overview.RequestCountTotal = totalReqs
		view.Overview.RequestCountSLA = totalReqs
		view.Overview.SuccessCount = totalReqs
		view.Overview.TokenConsumed = totalTokens
		winSec := max(1.0, window.Seconds())
		avgQPS := float64(totalReqs) / winSec
		avgTPS := float64(totalTokens) / winSec
		view.Overview.QPS = opsRateView{Current: avgQPS, Peak: peakQPS, Avg: avgQPS}
		view.Overview.TPS = opsRateView{Current: avgTPS, Peak: peakTPS, Avg: avgTPS}
	}

	// Latency & TTFT percentiles from recent PatrolRun samples when present.
	pq := s.Database.PatrolRun.Query().Where(patrolrun.CreatedAtGTE(start), patrolrun.VerdictNEQ("skipped_idle"))
	if groupFilter != nil {
		pq = pq.Where(patrolrun.GroupIDEQ(*groupFilter))
	}
	if runs, err := pq.Select(patrolrun.FieldDurationMs, patrolrun.FieldTtftMs).Limit(2000).All(ctx); err == nil && len(runs) > 0 {
		durSamples := make([]float64, 0, len(runs))
		ttftSamples := make([]float64, 0, len(runs))
		durCounts := make([]int64, len(llmLatencyBucketDefs))
		for _, run := range runs {
			if run.DurationMs > 0 {
				durSamples = append(durSamples, float64(run.DurationMs))
				for i, def := range llmLatencyBucketDefs {
					if def.HighMs < 0 || run.DurationMs < def.HighMs {
						durCounts[i]++
						break
					}
				}
			}
			if run.TtftMs > 0 {
				ttftSamples = append(ttftSamples, float64(run.TtftMs))
			}
		}
		if len(durSamples) > 0 {
			view.Overview.Duration = computePercentiles(durSamples)
			for i, def := range llmLatencyBucketDefs {
				b := opsLatencyBucket{Range: def.Label, Count: durCounts[i]}
				view.LatencyBuckets = append(view.LatencyBuckets, b)
				view.LLMLatencyBuckets = append(view.LLMLatencyBuckets, b)
			}
		}
		if len(ttftSamples) > 0 {
			view.Overview.TTFT = computePercentiles(ttftSamples)
		}
	}
	view.TTFT = view.Overview.TTFT
	view.TTFTBuckets = buildTTFTBuckets(view.Overview.TTFT, view.Overview.SuccessCount, view.Overview.RequestCountTotal)
	normalizeOpsOverviewRates(&view.Overview)
	return view, nil
}

// normalizeOpsOverviewRates 在信任边界统一百分比口径（0~1 比率转 0~100 百分数）。
func normalizeOpsOverviewRates(ov *opsOverviewSummary) {
	if ov == nil {
		return
	}
	if ov.SLA > 0 && ov.SLA <= 1 {
		if ov.RequestCountTotal == 0 || (ov.SuccessCount > 0 && float64(ov.SuccessCount)/float64(ov.RequestCountTotal) > 0.02) {
			ov.SLA *= 100
		}
	}
	if ov.ErrorRate > 0 && ov.ErrorRate <= 1 && ov.RequestCountTotal > 0 {
		ratio := float64(ov.ErrorCountTotal) / float64(ov.RequestCountTotal)
		if math.Abs(ov.ErrorRate-ratio) < math.Abs(ov.ErrorRate-ratio*100) {
			ov.ErrorRate *= 100
		}
	}
	if ov.UpstreamErrorRate > 0 && ov.UpstreamErrorRate <= 1 && ov.RequestCountTotal > 0 {
		upErrs := ov.UpstreamExcl429529 + ov.Upstream429Count + ov.Upstream529Count
		ratio := float64(upErrs) / float64(ov.RequestCountTotal)
		if ratio > 0 && math.Abs(ov.UpstreamErrorRate-ratio) < math.Abs(ov.UpstreamErrorRate-ratio*100) {
			ov.UpstreamErrorRate *= 100
		}
	}
}

func BuildOpsStreamSnapshot(s *core.Server) func(context.Context, string, string) ([]byte, error) {
	return func(ctx context.Context, _ string, rawQuery string) ([]byte, error) {
		query, err := url.ParseQuery(rawQuery)
		if err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		var op platform.OperatorPrincipal
		if ref, ok := core.PrincipalRefFromContext(ctx); ok {
			op, err = s.ResolvePrincipal(ctx, ref)
			if err != nil {
				return nil, err
			}
		} else {
			actor, pErr := strconv.ParseInt(query.Get("actor"), 10, 64)
			if pErr != nil || actor < 1 {
				return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			op, err = s.ResolvePrincipalFromContext(ctx, actor)
			if err != nil {
				return nil, err
			}
		}
		if !platform.CanAny(op, platform.ActionSiteRead) {
			return nil, platform.Fail(http.StatusForbidden, "not_allowed")
		}
		query.Del("actor")
		allSites, siteIDs, err := resolveObserveSiteScope(ctx, s, op, query)
		if err != nil {
			return nil, err
		}
		result, err := fetchOpsConcurrency(s, ctx, allSites, siteIDs, query)
		if err != nil {
			return nil, err
		}
		result.Timestamp = ""
		charts, err := fetchOpsOverview(s, ctx, allSites, siteIDs, query)
		if err != nil {
			return nil, err
		}
		charts.GeneratedAt = ""
		return json.Marshal(struct {
			opsConcurrencyView
			Charts opsOverviewView `json:"charts"`
		}{result, charts})
	}
}

func opsStream(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if s.OpsHub == nil {
			return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		params, err := parseOpsScopeQuery(r.URL.Query())
		if err != nil {
			return err
		}
		if _, _, err := resolveObserveSiteScope(r.Context(), s, a.Operator, params); err != nil {
			return err
		}
		ref := s.PrincipalRefFromAuth(a)
		if ref.Standalone {
			params.Del("actor")
		} else {
			params.Set("actor", strconv.FormatInt(a.Operator.ID, 10))
		}
		scope := core.PrincipalScope(ref, "ops|"+params.Encode())
		r = r.WithContext(core.WithPrincipalRef(r.Context(), ref))
		return core.ServeSnapshotStream(w, r, s.OpsHub, scope, "", params.Encode())
	}
}
