package observe

import (
	"math"
	"testing"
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
		Name:          "高错误率",
		MetricType:    "error_rate",
		Operator:      ">",
		Threshold:     5,
		WindowMinutes: 5,
		Severity:      "warning",
	}
	if !validOpsAlertRule(base) {
		t.Fatal("expected valid base rule")
	}
	cases := []struct {
		name   string
		mutate func(*opsAlertRule)
	}{
		{"negative threshold", func(r *opsAlertRule) { r.Threshold = -1 }},
		{"NaN threshold", func(r *opsAlertRule) { r.Threshold = math.NaN() }},
		{"Inf threshold", func(r *opsAlertRule) { r.Threshold = math.Inf(1) }},
		{"rate over 100", func(r *opsAlertRule) { r.Threshold = 100.1 }},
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
