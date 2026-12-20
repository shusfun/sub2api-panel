package upgrade

import (
	"fmt"
	"time"
)

const (
	// DefaultHealthGateWindow is the observation period after each wave completes.
	DefaultHealthGateWindow = 10 * time.Minute
	// MaxErrorRateIncreasePPM allows at most +1 percentage point (+10,000 ppm) over baseline.
	MaxErrorRateIncreasePPM int64 = 10_000
	// MaxLatencyIncreasePct allows at most +20% P95 latency increase over baseline.
	MaxLatencyIncreasePct int64 = 20
)

// GateSample carries a site's Gate-reported metrics used by the health gate.
type GateSample struct {
	SiteID      int64
	SiteName    string
	ErrorPPM    int64
	LatencyMS   int64
	ProbeOK     *bool // nil means real probe result has not arrived yet
	HealthState string
}

// HealthGateResult is the outcome of evaluating one wave against its pre-upgrade baseline.
type HealthGateResult struct {
	Status string // pending, passed, failed
	Detail string
}

// EvaluateHealthGate enforces ADR 0012 upgrade health criteria for every site in a wave:
//   - gateway error rate <= baseline + 1 percentage point (10,000 ppm)
//   - P95 latency increase <= 20% over baseline (when baseline > 0)
//   - real synthetic probe request succeeded (ProbeOK == true)
func EvaluateHealthGate(sites []WaveSiteState, samples map[int64]GateSample, now, deadline time.Time) HealthGateResult {
	if len(sites) == 0 {
		return HealthGateResult{Status: "failed", Detail: "wave has no sites"}
	}
	waitingProbe := false
	for _, st := range sites {
		smp, ok := samples[st.SiteID]
		if !ok {
			if !now.Before(deadline) {
				return HealthGateResult{
					Status: "failed",
					Detail: fmt.Sprintf("site %s missing health gate metrics at deadline", st.SiteName),
				}
			}
			waitingProbe = true
			continue
		}
		if smp.HealthState == "unhealthy" {
			return HealthGateResult{
				Status: "failed",
				Detail: fmt.Sprintf("site %s reported unhealthy", st.SiteName),
			}
		}
		maxErr := st.BaselineErrorPPM + MaxErrorRateIncreasePPM
		if smp.ErrorPPM > maxErr {
			return HealthGateResult{
				Status: "failed",
				Detail: fmt.Sprintf("site %s error rate %dppm exceeds limit %dppm", st.SiteName, smp.ErrorPPM, maxErr),
			}
		}
		if st.BaselineLatencyMS > 0 {
			// Integer check: current * 100 <= baseline * (100 + 20)
			if smp.LatencyMS*100 > st.BaselineLatencyMS*(100+MaxLatencyIncreasePct) {
				return HealthGateResult{
					Status: "failed",
					Detail: fmt.Sprintf("site %s p95 latency %dms exceeds +20%% of baseline %dms", st.SiteName, smp.LatencyMS, st.BaselineLatencyMS),
				}
			}
		}
		if smp.ProbeOK == nil {
			waitingProbe = true
			continue
		}
		if !*smp.ProbeOK {
			return HealthGateResult{
				Status: "failed",
				Detail: fmt.Sprintf("site %s synthetic probe failed", st.SiteName),
			}
		}
	}
	if waitingProbe {
		if !now.Before(deadline) {
			return HealthGateResult{
				Status: "failed",
				Detail: "health gate timed out waiting for synthetic probe result",
			}
		}
		return HealthGateResult{
			Status: "pending",
			Detail: "waiting for post-upgrade probe and metrics window",
		}
	}
	if now.Before(deadline) {
		return HealthGateResult{
			Status: "pending",
			Detail: "observing post-upgrade health gate window",
		}
	}
	return HealthGateResult{
		Status: "passed",
		Detail: "all sites passed error rate, p95 latency, and synthetic probe gates",
	}
}
