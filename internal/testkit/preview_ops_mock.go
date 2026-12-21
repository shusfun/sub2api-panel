package testkit

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func (f *fixture) servePreviewOpsExtended(w http.ResponseWriter, r *http.Request, path string) bool {
	now := time.Now().UTC()
	switch {
	case path == "/admin/ops/dashboard/overview":
		officialSuccess(w, map[string]any{
			"start_time": now.Add(-time.Hour).Format(time.RFC3339), "end_time": now.Format(time.RFC3339),
			"platform": r.URL.Query().Get("platform"), "group_id": nil, "health_score": 97.8,
			"success_count": 850, "error_count_total": 9, "business_limited_count": 3,
			"error_count_sla": 6, "request_count_total": 859, "request_count_sla": 856,
			"token_consumed": 368000, "sla": 99.3, "error_rate": 1.05, "upstream_error_rate": 0.7,
			"upstream_error_count_excl_429_529": 2, "upstream_429_count": 7, "upstream_529_count": 0,
			"qps":      map[string]any{"current": 3.4, "peak": 9.2, "avg": 2.4},
			"tps":      map[string]any{"current": 1420, "peak": 4800, "avg": 1080},
			"duration": map[string]any{"p50_ms": 540, "p90_ms": 1350, "p95_ms": 1950, "p99_ms": 3200, "avg_ms": 680, "max_ms": 4100},
			"ttft":     map[string]any{"p50_ms": 240, "p90_ms": 580, "p95_ms": 790, "p99_ms": 1150, "avg_ms": 310, "max_ms": 1520},
			"system_metrics": map[string]any{
				"cpu_usage_percent": 18.4, "memory_used_mb": 512, "memory_total_mb": 4096,
				"memory_usage_percent": 12.5, "db_ok": true, "redis_ok": true,
				"goroutine_count": 64, "concurrency_queue_depth": 1, "account_switch_count": 2,
			},
		})
		return true
	case path == "/admin/ops/dashboard/throughput-trend":
		pts := make([]any, 0, 12)
		for i := range 12 {
			ts := now.Add(time.Duration(i-11) * 5 * time.Minute).Format(time.RFC3339)
			reqCount := 45 + (i%5)*11
			pts = append(pts, map[string]any{
				"bucket_start": ts, "request_count": reqCount, "token_consumed": reqCount * 420,
				"switch_count": i % 3, "qps": float64(reqCount) / 30.0, "tps": float64(reqCount * 14),
			})
		}
		officialSuccess(w, map[string]any{
			"bucket": "5m", "points": pts,
			"by_platform": []any{
				map[string]any{"platform": "openai", "request_count": 480, "token_consumed": 212000},
				map[string]any{"platform": "anthropic", "request_count": 379, "token_consumed": 156000},
			},
		})
		return true
	case path == "/admin/ops/dashboard/error-trend":
		pts := make([]any, 0, 12)
		for i := range 12 {
			ts := now.Add(time.Duration(i-11) * 5 * time.Minute).Format(time.RFC3339)
			e := i % 3
			pts = append(pts, map[string]any{
				"bucket_start": ts, "error_count_total": e, "business_limited_count": e / 2,
				"error_count_sla": (e + 1) / 2, "upstream_error_count_excl_429_529": e / 3,
				"upstream_429_count": e, "upstream_529_count": 0,
			})
		}
		officialSuccess(w, map[string]any{"bucket": "5m", "points": pts})
		return true
	case path == "/admin/ops/dashboard/openai-token-stats":
		officialSuccess(w, map[string]any{
			"time_range": "1d", "start_time": now.Add(-24 * time.Hour).Format(time.RFC3339), "end_time": now.Format(time.RFC3339),
			"total": 2, "page": 1, "page_size": 20,
			"items": []any{
				map[string]any{"model": "gpt-5.2", "request_count": 412, "avg_tokens_per_sec": 68.4, "avg_first_token_ms": 230.5, "total_output_tokens": 182400, "avg_duration_ms": 820, "requests_with_first_token": 398},
				map[string]any{"model": "claude-sonnet-4-5", "request_count": 295, "avg_tokens_per_sec": 54.2, "avg_first_token_ms": 310.0, "total_output_tokens": 146800, "avg_duration_ms": 960, "requests_with_first_token": 286},
			},
		})
		return true
	case strings.HasPrefix(path, "/admin/ops/alert-events/") && !strings.HasSuffix(path, "/status") && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{
			"id": 31, "rule_id": 1, "severity": "P2", "status": "firing",
			"title": "上游 429 比例达 6.2%", "description": "OpenAI 号池触发限流预警",
			"metric_value": 6.2, "threshold_value": 5.0,
			"dimensions":  map[string]any{"platform": "openai", "group_id": 8, "group_name": "Example"},
			"fired_at":    now.Add(-4 * time.Minute).Format(time.RFC3339),
			"resolved_at": nil, "email_sent": false,
			"created_at": now.Add(-4 * time.Minute).Format(time.RFC3339),
		})
		return true
	case path == "/admin/ops/runtime/alert":
		if r.Method == http.MethodPut {
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			officialSuccess(w, in)
			return true
		}
		officialSuccess(w, map[string]any{
			"evaluation_interval_seconds": 30,
			"distributed_lock":            map[string]any{"enabled": true, "key": "ops:alert:eval", "ttl_seconds": 60},
			"silencing":                   map[string]any{"enabled": false, "global_until_rfc3339": "", "global_reason": "", "entries": []any{}},
			"thresholds":                  map[string]any{"sla_percent_min": 99.0, "ttft_p99_ms_max": 5000, "request_error_rate_percent_max": 5.0, "upstream_error_rate_percent_max": 5.0},
		})
		return true
	case path == "/admin/ops/system-logs":
		officialPage(w, map[string]any{
			"id": 101, "created_at": now.Add(-2 * time.Minute).Format(time.RFC3339),
			"host": "gw-node-1", "level": "warn", "component": "scheduler",
			"message":    "upstream rate limit encountered on account 5, retrying fallback",
			"request_id": "req-sys-001", "client_request_id": "cli-001",
			"user_id": 2, "api_key_id": 4, "account_id": 5,
			"platform": "openai", "model": "gpt-5.2",
			"extra": map[string]any{"secret": fixtureLeak},
		})
		return true
	case path == "/admin/ops/system-logs/cleanup" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"deleted": 12})
		return true
	case path == "/admin/ops/system-logs/health":
		officialSuccess(w, map[string]any{
			"queue_depth": 4, "queue_capacity": 1024, "dropped_count": 0,
			"write_failed_count": 0, "written_count": 14820, "avg_write_delay_ms": 6, "last_error": "",
		})
		return true
	case path == "/admin/ops/ingress-rejections":
		officialSuccess(w, map[string]any{
			"total": 2, "page": 1, "page_size": 20,
			"items": []any{
				map[string]any{"id": 1, "bucket_start": now.Add(-3 * time.Minute).Format(time.RFC3339), "reject_reason": "invalid_api_key", "route_family": "chat_completions", "protocol": "openai", "client_ip": "203.0.113.10", "request_count": 7, "first_seen": now.Add(-5 * time.Minute).Format(time.RFC3339), "last_seen": now.Add(-2 * time.Minute).Format(time.RFC3339)},
				map[string]any{"id": 2, "bucket_start": now.Add(-6 * time.Minute).Format(time.RFC3339), "reject_reason": "invalid_auth_rate_limited", "route_family": "messages", "protocol": "anthropic", "client_ip": "2001:db8:abcd:1234::55", "request_count": 15, "first_seen": now.Add(-8 * time.Minute).Format(time.RFC3339), "last_seen": now.Add(-4 * time.Minute).Format(time.RFC3339)},
			},
		})
		return true
	case path == "/admin/ops/ingress-rejections/health":
		officialSuccess(w, map[string]any{
			"cardinality": 48, "capacity": 8192, "pending_batches": 0, "pending_rows": 0,
			"overflowed_count": 0, "dropped_count": 0, "flushed_request_count": 3240, "flush_failure_count": 0, "accepting": true,
		})
		return true
	case path == "/admin/ops/auth-cache-invalidation/health":
		officialSuccess(w, map[string]any{
			"outbox":        map[string]any{"running": true, "processed": 4120, "failures": 0, "pending": 1, "oldest_lag": int64(120 * time.Millisecond), "healthy_sla": int64(30 * time.Second), "recovery_sla": int64(120 * time.Second), "max_attempts": 10},
			"subscriber":    map[string]any{"connected": true, "failures": 0},
			"lookup":        map[string]any{"total": 98230, "rejected": 4, "in_flight": 2, "capacity": 128},
			"invalid_abuse": map[string]any{"enabled": true, "tracked": 14, "capacity": 4096, "recorded": 182, "blocks": 3, "rejected": 11, "expired": 165, "overflowed": 0, "global_blocked": 0},
		})
		return true
	}
	return false
}

func buildPreviewOpsSample(spec previewSiteSpec, tick int64) *fleetproto.OpsRealtimeSample {
	now := time.Now().UTC()
	seed := int64(len(spec.siteKey))
	wave := math.Sin(float64(tick+seed) * 0.7)
	inUseOpenAI := max(int64(1), int64(4+math.Round(wave*3)))
	inUseAnthropic := max(int64(0), int64(2+math.Round(math.Cos(float64(tick+seed)*0.5)*2)))
	waiting := int64(0)
	if (tick+seed)%5 == 0 {
		waiting = 2
	}
	qpsCur := math.Round((2.8+float64(inUseOpenAI+inUseAnthropic)*0.45)*100) / 100
	tpsCur := math.Round((950+float64(inUseOpenAI+inUseAnthropic)*210)*10) / 10
	cpu := math.Round((14.0+float64(inUseOpenAI+inUseAnthropic)*2.6)*10) / 10
	memUsed := 512.0 + float64((tick+seed)%6)*8.0
	memTotal := 4096.0
	memPct := math.Round((memUsed*100/memTotal)*10) / 10
	durAvg := 520.0 + float64((tick+seed)%5)*65.0
	durP50 := durAvg * 0.85
	durP95 := durAvg * 2.1
	durP99 := durAvg * 3.1
	ttftAvg := 210.0 + float64((tick+seed)%4)*28.0
	ttftP50 := ttftAvg * 0.8
	ttftP95 := ttftAvg * 1.9
	ttftP99 := ttftAvg * 2.6
	hs := math.Round((98.6-float64(waiting)*1.2)*10) / 10
	dbOK := true
	redisOK := true
	goroutines := int64(58 + (tick+seed)%14)
	queueDepth := waiting
	switches := (tick + seed) % 4
	errCount := (tick + seed) % 3
	reqCount := int64(820) + (tick%12)*17

	return &fleetproto.OpsRealtimeSample{
		ObservedAt:         now,
		Enabled:            true,
		QPS:                fleetproto.OpsRateSample{Current: qpsCur, Peak: qpsCur + 4.2, Avg: math.Round((qpsCur*0.78)*100) / 100},
		TPS:                fleetproto.OpsRateSample{Current: tpsCur, Peak: tpsCur + 1800, Avg: math.Round((tpsCur*0.81)*10) / 10},
		HealthScore:        &hs,
		SuccessCount:       reqCount - errCount,
		ErrorCountTotal:    errCount,
		BusinessLimited:    errCount / 2,
		ErrorCountSLA:      (errCount + 1) / 2,
		RequestCountTotal:  reqCount,
		RequestCountSLA:    reqCount - errCount/2,
		TokenConsumed:      reqCount * 425,
		SLA:                math.Round((float64(reqCount-errCount)*100/float64(reqCount))*100) / 100,
		ErrorRate:          math.Round((float64(errCount)*100/float64(reqCount))*100) / 100,
		UpstreamErrorRate:  math.Round((float64(errCount)*70/float64(reqCount))*100) / 100,
		Upstream429Count:   errCount,
		DurationAvgMS:      &durAvg,
		DurationP50MS:      &durP50,
		DurationP95MS:      &durP95,
		DurationP99MS:      &durP99,
		TTFTAvgMS:          &ttftAvg,
		TTFTP50MS:          &ttftP50,
		TTFTP95MS:          &ttftP95,
		TTFTP99MS:          &ttftP99,
		CPUUsagePercent:    &cpu,
		MemoryUsedMB:       &memUsed,
		MemoryTotalMB:      &memTotal,
		MemoryUsagePercent: &memPct,
		DBOK:               &dbOK,
		RedisOK:            &redisOK,
		GoroutineCount:     &goroutines,
		ConcurrencyQueue:   &queueDepth,
		AccountSwitchCount: &switches,
		Platforms: []fleetproto.OpsPlatformSample{
			{Platform: "openai", CurrentInUse: inUseOpenAI, MaxCapacity: 20, LoadPercentage: float64(inUseOpenAI) * 5, WaitingInQueue: waiting, TotalAccounts: 4, AvailableCount: 3, RateLimitCount: 1, ErrorCount: 0},
			{Platform: "anthropic", CurrentInUse: inUseAnthropic, MaxCapacity: 15, LoadPercentage: math.Round(float64(inUseAnthropic)*1000/15) / 10, WaitingInQueue: 0, TotalAccounts: 3, AvailableCount: 3, RateLimitCount: 0, ErrorCount: 0},
		},
		Groups: []fleetproto.OpsGroupSample{
			{GroupID: 8, GroupName: fmt.Sprintf("%s-主力分组", spec.hostname), Platform: "openai", CurrentInUse: inUseOpenAI, MaxCapacity: 20, LoadPercentage: float64(inUseOpenAI) * 5, WaitingInQueue: waiting, TotalAccounts: 4, AvailableCount: 3, RateLimitCount: 1, ErrorCount: 0},
			{GroupID: 12, GroupName: fmt.Sprintf("%s-备用分组", spec.hostname), Platform: "anthropic", CurrentInUse: inUseAnthropic, MaxCapacity: 15, LoadPercentage: math.Round(float64(inUseAnthropic)*1000/15) / 10, WaitingInQueue: 0, TotalAccounts: 3, AvailableCount: 3, RateLimitCount: 0, ErrorCount: 0},
		},
		Accounts: []fleetproto.OpsAccountSample{
			{AccountID: 5, AccountName: "OpenAI-主力-01", Platform: "openai", GroupID: 8, GroupName: "主力分组", Status: "active", CurrentInUse: inUseOpenAI, MaxCapacity: 10, LoadPercentage: float64(inUseOpenAI) * 10, WaitingInQueue: waiting, IsAvailable: true},
			{AccountID: 6, AccountName: "Anthropic-备用-01", Platform: "anthropic", GroupID: 12, GroupName: "备用分组", Status: "active", CurrentInUse: inUseAnthropic, MaxCapacity: 10, LoadPercentage: float64(inUseAnthropic) * 10, WaitingInQueue: 0, IsAvailable: true},
		},
		Users: []fleetproto.OpsUserSample{
			{UserID: 2, UserEmail: "user@example.test", Username: "demo", CurrentInUse: max(int64(1), inUseOpenAI-1), MaxCapacity: 8, LoadPercentage: float64(max(int64(1), inUseOpenAI-1)) * 12.5, WaitingInQueue: waiting},
		},
	}
}
