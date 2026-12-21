package observe

import (
	"sort"
	"time"

	"sub2api-panel/internal/center/gatehub"
)

func overlayLiveOpsOverview(view *opsOverviewView, entries []gatehub.OpsRealtimeEntry, timeRange string) {
	if view == nil || len(entries) == 0 {
		return
	}
	var qps, tps opsRateView
	var reqTotal, reqSLA, succ, errTotal, bizLim, errSLA, tok, upExcl, up429, up529 int64
	var slaSum, errRateSum, upErrRateSum, hsSum float64
	var hsCount int
	var durAvgSum, durP50Sum, durP95Sum, durP99Sum float64
	var durAvgN, durP50N, durP95N, durP99N int
	var ttftAvgSum, ttftP50Sum, ttftP95Sum, ttftP99Sum float64
	var ttftAvgN, ttftP50N, ttftP95N, ttftP99N int
	var sysCPU, sysMemUsed, sysMemTotal, sysMemPct float64
	var sysCPUN, sysMemN int
	var sysGoroutines, sysQueue, sysSwitch int64
	var sysDBOK, sysRedisOK *bool
	hasSys := false
	sampleCount := 0

	tpByBucket := make(map[string]*opsThroughputPoint)
	errByBucket := make(map[string]*opsErrorTrendPoint)

	for _, e := range entries {
		sm := e.Sample
		if sm == nil {
			continue
		}
		sampleCount++
		qps.Current += sm.QPS.Current
		qps.Peak += sm.QPS.Peak
		qps.Avg += sm.QPS.Avg
		tps.Current += sm.TPS.Current
		tps.Peak += sm.TPS.Peak
		tps.Avg += sm.TPS.Avg
		reqTotal += sm.RequestCountTotal
		reqSLA += sm.RequestCountSLA
		succ += sm.SuccessCount
		errTotal += sm.ErrorCountTotal
		bizLim += sm.BusinessLimited
		errSLA += sm.ErrorCountSLA
		tok += sm.TokenConsumed
		upExcl += sm.UpstreamExcl429529
		up429 += sm.Upstream429Count
		up529 += sm.Upstream529Count
		slaSum += sm.SLA
		errRateSum += sm.ErrorRate
		upErrRateSum += sm.UpstreamErrorRate
		if sm.HealthScore != nil {
			hsSum += *sm.HealthScore
			hsCount++
		}
		if sm.DurationAvgMS != nil {
			durAvgSum += *sm.DurationAvgMS
			durAvgN++
		}
		if sm.DurationP50MS != nil {
			durP50Sum += *sm.DurationP50MS
			durP50N++
		}
		if sm.DurationP95MS != nil {
			durP95Sum += *sm.DurationP95MS
			durP95N++
		}
		if sm.DurationP99MS != nil {
			durP99Sum += *sm.DurationP99MS
			durP99N++
		}
		if sm.TTFTAvgMS != nil {
			ttftAvgSum += *sm.TTFTAvgMS
			ttftAvgN++
		}
		if sm.TTFTP50MS != nil {
			ttftP50Sum += *sm.TTFTP50MS
			ttftP50N++
		}
		if sm.TTFTP95MS != nil {
			ttftP95Sum += *sm.TTFTP95MS
			ttftP95N++
		}
		if sm.TTFTP99MS != nil {
			ttftP99Sum += *sm.TTFTP99MS
			ttftP99N++
		}
		if sm.CPUUsagePercent != nil {
			sysCPU += *sm.CPUUsagePercent
			sysCPUN++
			hasSys = true
		}
		if sm.MemoryUsedMB != nil {
			sysMemUsed += *sm.MemoryUsedMB
			sysMemN++
			hasSys = true
		}
		if sm.MemoryTotalMB != nil {
			sysMemTotal += *sm.MemoryTotalMB
			hasSys = true
		}
		if sm.MemoryUsagePercent != nil {
			sysMemPct += *sm.MemoryUsagePercent
			hasSys = true
		}
		if sm.GoroutineCount != nil {
			sysGoroutines += *sm.GoroutineCount
			hasSys = true
		}
		if sm.ConcurrencyQueue != nil {
			sysQueue += *sm.ConcurrencyQueue
			hasSys = true
		}
		if sm.AccountSwitchCount != nil {
			sysSwitch += *sm.AccountSwitchCount
			hasSys = true
		}
		if sm.DBOK != nil {
			v := *sm.DBOK
			if sysDBOK == nil {
				sysDBOK = &v
			} else {
				both := *sysDBOK && v
				sysDBOK = &both
			}
			hasSys = true
		}
		if sm.RedisOK != nil {
			v := *sm.RedisOK
			if sysRedisOK == nil {
				sysRedisOK = &v
			} else {
				both := *sysRedisOK && v
				sysRedisOK = &both
			}
			hasSys = true
		}

		for _, pt := range e.History {
			key := pt.ObservedAt.UTC().Truncate(10 * time.Second).Format(time.RFC3339)
			tp := tpByBucket[key]
			if tp == nil {
				tp = &opsThroughputPoint{BucketStart: key}
				tpByBucket[key] = tp
			}
			tp.RequestCount += pt.RequestCount
			tp.TokenConsumed += pt.TokenConsumed
			tp.SwitchCount += pt.AccountSwitchCount
			tp.QPS += pt.QPS
			tp.TPS += pt.TPS

			ep := errByBucket[key]
			if ep == nil {
				ep = &opsErrorTrendPoint{BucketStart: key}
				errByBucket[key] = ep
			}
			ep.ErrorCountTotal += pt.ErrorCountTotal
			ep.BusinessLimited += pt.BusinessLimited
			ep.ErrorCountSLA += pt.ErrorCountSLA
			ep.UpstreamExcl429529 += pt.UpstreamExcl429529
			ep.Upstream429Count += pt.Upstream429Count
			ep.Upstream529Count += pt.Upstream529Count
		}
	}
	if sampleCount == 0 {
		return
	}
	view.Overview.QPS = qps
	view.Overview.TPS = tps
	if reqTotal > 0 || errTotal > 0 || succ > 0 {
		view.Overview.RequestCountTotal = reqTotal
		view.Overview.RequestCountSLA = reqSLA
		view.Overview.SuccessCount = succ
		view.Overview.ErrorCountTotal = errTotal
		view.Overview.BusinessLimited = bizLim
		view.Overview.ErrorCountSLA = errSLA
		view.Overview.TokenConsumed = tok
		view.Overview.UpstreamExcl429529 = upExcl
		view.Overview.Upstream429Count = up429
		view.Overview.Upstream529Count = up529
		view.Overview.SLA = slaSum / float64(sampleCount)
		view.Overview.ErrorRate = errRateSum / float64(sampleCount)
		view.Overview.UpstreamErrorRate = upErrRateSum / float64(sampleCount)
	}
	if hsCount > 0 {
		v := hsSum / float64(hsCount)
		view.Overview.HealthScore = &v
	}
	if durAvgN > 0 {
		v := durAvgSum / float64(durAvgN)
		view.Overview.Duration.Avg = &v
	}
	if durP50N > 0 {
		v := durP50Sum / float64(durP50N)
		view.Overview.Duration.P50 = &v
	}
	if durP95N > 0 {
		v := durP95Sum / float64(durP95N)
		view.Overview.Duration.P95 = &v
	}
	if durP99N > 0 {
		v := durP99Sum / float64(durP99N)
		view.Overview.Duration.P99 = &v
	}
	if ttftAvgN > 0 {
		v := ttftAvgSum / float64(ttftAvgN)
		view.Overview.TTFT.Avg = &v
	}
	if ttftP50N > 0 {
		v := ttftP50Sum / float64(ttftP50N)
		view.Overview.TTFT.P50 = &v
	}
	if ttftP95N > 0 {
		v := ttftP95Sum / float64(ttftP95N)
		view.Overview.TTFT.P95 = &v
	}
	if ttftP99N > 0 {
		v := ttftP99Sum / float64(ttftP99N)
		view.Overview.TTFT.P99 = &v
	}
	view.TTFT = view.Overview.TTFT
	if hasSys {
		sys := &opsSystemMetricsView{
			DBOK:               sysDBOK,
			RedisOK:            sysRedisOK,
			GoroutineCount:     &sysGoroutines,
			ConcurrencyQueue:   &sysQueue,
			AccountSwitchCount: &sysSwitch,
		}
		if sysCPUN > 0 {
			v := sysCPU / float64(sysCPUN)
			sys.CPUUsagePercent = &v
		}
		if sysMemN > 0 {
			sys.MemoryUsedMB = &sysMemUsed
			if sysMemTotal > 0 {
				sys.MemoryTotalMB = &sysMemTotal
				pct := sysMemUsed * 100.0 / sysMemTotal
				sys.MemoryUsagePercent = &pct
			} else if sysMemPct > 0 {
				pct := sysMemPct / float64(sysMemN)
				sys.MemoryUsagePercent = &pct
			}
		}
		view.Overview.SystemMetrics = sys
	}
	if len(tpByBucket) > 0 && (timeRange == "5m" || timeRange == "30m" || len(view.ThroughputPoints) == 0) {
		keys := make([]string, 0, len(tpByBucket))
		for k := range tpByBucket {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pts := make([]opsThroughputPoint, 0, len(keys))
		for _, k := range keys {
			pts = append(pts, *tpByBucket[k])
		}
		view.ThroughputPoints = pts
	}
	if len(errByBucket) > 0 {
		keys := make([]string, 0, len(errByBucket))
		for k := range errByBucket {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pts := make([]opsErrorTrendPoint, 0, len(keys))
		for _, k := range keys {
			pts = append(pts, *errByBucket[k])
		}
		view.ErrorPoints = pts
	}
}
