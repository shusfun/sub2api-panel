package observe

import (
	"math"
	"testing"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
)

func TestNormalizeOpsOverviewRates(t *testing.T) {
	t.Run("converts ratio to percent", func(t *testing.T) {
		ov := opsOverviewSummary{
			RequestCountTotal: 244,
			SuccessCount:      209,
			ErrorCountTotal:   35,
			Upstream429Count:  12,
			SLA:               0.8566,
			ErrorRate:         0.1434,
			UpstreamErrorRate: 0.0492,
		}
		normalizeOpsOverviewRates(&ov)
		if math.Abs(ov.SLA-85.66) > 0.01 {
			t.Fatalf("expected SLA 85.66, got %v", ov.SLA)
		}
		if math.Abs(ov.ErrorRate-14.34) > 0.01 {
			t.Fatalf("expected ErrorRate 14.34, got %v", ov.ErrorRate)
		}
		if math.Abs(ov.UpstreamErrorRate-4.92) > 0.01 {
			t.Fatalf("expected UpstreamErrorRate 4.92, got %v", ov.UpstreamErrorRate)
		}
	})

	t.Run("preserves already-percent values", func(t *testing.T) {
		ov := opsOverviewSummary{
			RequestCountTotal: 420,
			SuccessCount:      418,
			ErrorCountTotal:   2,
			Upstream429Count:  1,
			SLA:               99.53,
			ErrorRate:         0.47,
			UpstreamErrorRate: 0.24,
		}
		normalizeOpsOverviewRates(&ov)
		if math.Abs(ov.SLA-99.53) > 0.01 {
			t.Fatalf("expected SLA 99.53, got %v", ov.SLA)
		}
		if math.Abs(ov.ErrorRate-0.47) > 0.01 {
			t.Fatalf("expected ErrorRate 0.47, got %v", ov.ErrorRate)
		}
		if math.Abs(ov.UpstreamErrorRate-0.24) > 0.01 {
			t.Fatalf("expected UpstreamErrorRate 0.24, got %v", ov.UpstreamErrorRate)
		}
	})
}

func TestValidOpsAlertRule(t *testing.T) {
	base := opsAlertRule{
		Name:             "高错误率",
		MetricType:       "error_rate",
		Operator:         ">",
		Threshold:        5,
		WindowMinutes:    5,
		SustainedMinutes: 1,
		CooldownMinutes:  30,
		Severity:         "P2",
	}
	for _, sev := range []string{"P0", "P1", "P2", "P3"} {
		r := base
		r.Severity = sev
		if !validOpsAlertRule(r) {
			t.Fatalf("expected severity %s to be valid", sev)
		}
	}
	for metric := range validOpsAlertMetricTypes {
		r := base
		r.MetricType = metric
		r.Threshold = 50
		if !validOpsAlertRule(r) {
			t.Fatalf("expected metric_type %s to be valid", metric)
		}
	}
	cases := []struct {
		name   string
		mutate func(*opsAlertRule)
	}{
		{"negative threshold", func(r *opsAlertRule) { r.Threshold = -1 }},
		{"NaN threshold", func(r *opsAlertRule) { r.Threshold = math.NaN() }},
		{"Inf threshold", func(r *opsAlertRule) { r.Threshold = math.Inf(1) }},
		{"rate over 100", func(r *opsAlertRule) { r.Threshold = 100.1 }},
		{"cpu percent over 100", func(r *opsAlertRule) { r.MetricType = "cpu_usage_percent"; r.Threshold = 101 }},
		{"account error ratio over 100", func(r *opsAlertRule) { r.MetricType = "account_error_ratio"; r.Threshold = 101 }},
		{"legacy severity critical", func(r *opsAlertRule) { r.Severity = "critical" }},
		{"legacy severity warning", func(r *opsAlertRule) { r.Severity = "warning" }},
		{"legacy severity info", func(r *opsAlertRule) { r.Severity = "info" }},
		{"unknown metric type", func(r *opsAlertRule) { r.MetricType = "made_up_metric" }},
		{"invalid window minutes 15", func(r *opsAlertRule) { r.WindowMinutes = 15 }},
		{"zero sustained minutes", func(r *opsAlertRule) { r.SustainedMinutes = 0 }},
		{"cooldown over 1440", func(r *opsAlertRule) { r.CooldownMinutes = 1441 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := base
			tc.mutate(&bad)
			if validOpsAlertRule(bad) {
				t.Fatalf("expected rule to be rejected for %s", tc.name)
			}
		})
	}
	countRule := base
	countRule.MetricType = "concurrency_queue_depth"
	countRule.Threshold = 250
	if !validOpsAlertRule(countRule) {
		t.Fatal("expected non-rate metric threshold > 100 to be valid")
	}
}

func TestMaskClientIPForDisplay(t *testing.T) {
	if got := maskClientIPForDisplay("203.0.113.42"); got != "203.0.113.0/24" {
		t.Fatalf("expected IPv4 masked to /24, got %q", got)
	}
	if got := maskClientIPForDisplay("::ffff:203.0.113.42"); got != "203.0.113.0/24" {
		t.Fatalf("expected IPv4-mapped IPv6 masked to /24, got %q", got)
	}
	if got := maskClientIPForDisplay("2001:db8:abcd:1234:5678::9"); got != "2001:db8:abcd:1234::/64" {
		t.Fatalf("expected IPv6 masked to /64, got %q", got)
	}
	if got := maskClientIPForDisplay("2001:db8:abcd:1234::/64"); got != "2001:db8:abcd:1234::/64" {
		t.Fatalf("expected IPv6 /64 prefix preserved, got %q", got)
	}
	if got := maskClientIPForDisplay("bad-ip"); got != "" {
		t.Fatalf("expected invalid IP masked to empty, got %q", got)
	}
	if got := maskClientIPForDisplay(""); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
}

func TestMergeLiveOpsConcurrencyAndOverview(t *testing.T) {
	now := time.Now().UTC()
	cpu := 22.5
	hs := 97.2
	entries := []gatehub.OpsRealtimeEntry{
		{
			SiteKey: "site-a",
			Sample: &fleetproto.OpsRealtimeSample{
				ObservedAt:        now,
				Enabled:           true,
				QPS:               fleetproto.OpsRateSample{Current: 2.5, Peak: 6.0, Avg: 2.0},
				TPS:               fleetproto.OpsRateSample{Current: 800, Peak: 2000, Avg: 700},
				HealthScore:       &hs,
				RequestCountTotal: 100,
				SuccessCount:      98,
				ErrorCountTotal:   2,
				SLA:               98.0,
				CPUUsagePercent:   &cpu,
				Platforms:         []fleetproto.OpsPlatformSample{{Platform: "openai", CurrentInUse: 3, MaxCapacity: 10, WaitingInQueue: 1, TotalAccounts: 2, AvailableCount: 2}},
				Users:             []fleetproto.OpsUserSample{{UserID: 7, UserEmail: "u@example.test", CurrentInUse: 2, MaxCapacity: 5}},
			},
			History: []gatehub.OpsTrendPoint{
				{ObservedAt: now, QPS: 2.5, TPS: 800, RequestCount: 100, ErrorCountTotal: 2, Upstream429Count: 1},
			},
		},
		{
			SiteKey: "site-b",
			Sample: &fleetproto.OpsRealtimeSample{
				ObservedAt:        now,
				Enabled:           true,
				QPS:               fleetproto.OpsRateSample{Current: 1.5, Peak: 4.0, Avg: 1.0},
				TPS:               fleetproto.OpsRateSample{Current: 400, Peak: 1000, Avg: 300},
				RequestCountTotal: 50,
				SuccessCount:      50,
				SLA:               100.0,
				Platforms:         []fleetproto.OpsPlatformSample{{Platform: "openai", CurrentInUse: 2, MaxCapacity: 10, TotalAccounts: 2, AvailableCount: 2}},
			},
		},
	}

	conc := mergeLiveOpsConcurrency(entries, "", 0)
	if !conc.Enabled || conc.QPS.Current != 4.0 || len(conc.Platforms) != 1 || conc.Platforms[0].CurrentInUse != 5 || conc.Platforms[0].WaitingInQueue != 1 || len(conc.Users) != 1 {
		t.Fatalf("unexpected merged concurrency: %+v", conc)
	}

	var ov opsOverviewView
	overlayLiveOpsOverview(&ov, entries, "5m")
	if ov.Overview.RequestCountTotal != 150 || ov.Overview.QPS.Current != 4.0 || len(ov.ThroughputPoints) != 1 || len(ov.ErrorPoints) != 1 {
		t.Fatalf("unexpected overlaid overview: %+v", ov)
	}
}
