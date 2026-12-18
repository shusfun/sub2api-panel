package observe

import (
	"context"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/usagelog"
)

var llmLatencyBucketDefs = []struct {
	Label  string
	LowMs  int64
	HighMs int64 // -1 means unbounded
}{
	{Label: "<1s", LowMs: 0, HighMs: 1000},
	{Label: "1-3s", LowMs: 1000, HighMs: 3000},
	{Label: "3-10s", LowMs: 3000, HighMs: 10000},
	{Label: "10-30s", LowMs: 10000, HighMs: 30000},
	{Label: "30s+", LowMs: 30000, HighMs: -1},
}

var ttftBucketDefs = []struct {
	Label  string
	LowMs  int64
	HighMs int64 // -1 means unbounded
}{
	{Label: "<200ms", LowMs: 0, HighMs: 200},
	{Label: "200-500ms", LowMs: 200, HighMs: 500},
	{Label: "500ms-1s", LowMs: 500, HighMs: 1000},
	{Label: "1-3s", LowMs: 1000, HighMs: 3000},
	{Label: "3s+", LowMs: 3000, HighMs: -1},
}

func opsTimeWindow(timeRange string) time.Duration {
	switch timeRange {
	case "5m":
		return 5 * time.Minute
	case "30m":
		return 30 * time.Minute
	case "6h":
		return 6 * time.Hour
	case "24h":
		return 24 * time.Hour
	default:
		return time.Hour
	}
}

func buildLLMLatencyBuckets(ctx context.Context, s *core.Server, params url.Values, upstreamHist []opsLatencyBucket) ([]opsLatencyBucket, *opsPercentilesView) {
	if s != nil && s.OfficialDB != nil && (params.Get("platform") == "" || params.Get("group_id") != "") {
		since := time.Now().Add(-opsTimeWindow(params.Get("time_range")))
		q := s.OfficialDB.UsageLog.Query().Where(usagelog.CreatedAtGTE(since))
		if rawGroup := params.Get("group_id"); rawGroup != "" {
			if gid, err := strconv.ParseInt(rawGroup, 10, 64); err == nil && gid > 0 {
				q = q.Where(usagelog.GroupIDEQ(gid))
			}
		}
		if rows, err := q.Select(usagelog.FieldDurationMs).All(ctx); err == nil && len(rows) > 0 {
			counts := make([]int64, len(llmLatencyBucketDefs))
			samples := make([]float64, 0, len(rows))
			for _, row := range rows {
				if row.DurationMs == nil || *row.DurationMs < 0 {
					continue
				}
				ms := int64(*row.DurationMs)
				samples = append(samples, float64(ms))
				switch {
				case ms < 1000:
					counts[0]++
				case ms < 3000:
					counts[1]++
				case ms < 10000:
					counts[2]++
				case ms < 30000:
					counts[3]++
				default:
					counts[4]++
				}
			}
			if len(samples) > 0 {
				buckets := make([]opsLatencyBucket, len(llmLatencyBucketDefs))
				for i, def := range llmLatencyBucketDefs {
					buckets[i] = opsLatencyBucket{Range: def.Label, Count: counts[i]}
				}
				pct := computePercentiles(samples)
				return buckets, &pct
			}
		}
	}
	return mergeHistogramToLLMBuckets(upstreamHist), nil
}

func computePercentiles(samples []float64) opsPercentilesView {
	if len(samples) == 0 {
		return opsPercentilesView{}
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	var sum float64
	for _, v := range sorted {
		sum += v
	}
	pick := func(p float64) *float64 {
		idx := int(math.Ceil(p*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		v := math.Round(sorted[idx]*100) / 100
		return &v
	}
	avgVal := math.Round((sum/float64(len(sorted)))*100) / 100
	maxVal := sorted[len(sorted)-1]
	return opsPercentilesView{
		P50: pick(0.50),
		P90: pick(0.90),
		P95: pick(0.95),
		P99: pick(0.99),
		Avg: &avgVal,
		Max: &maxVal,
	}
}

func mergeHistogramToLLMBuckets(hist []opsLatencyBucket) []opsLatencyBucket {
	counts := make([]int64, len(llmLatencyBucketDefs))
	for _, b := range hist {
		if b.Count <= 0 {
			continue
		}
		low, high, ok := parseLatencyRangeMs(b.Range)
		if !ok {
			counts[len(counts)-1] += b.Count
			continue
		}
		if high < 0 {
			idx := len(llmLatencyBucketDefs) - 1
			for i, def := range llmLatencyBucketDefs {
				if def.HighMs < 0 || low < def.HighMs {
					idx = i
					break
				}
			}
			counts[idx] += b.Count
			continue
		}
		totalSpan := high - low
		if totalSpan <= 0 {
			idx := len(llmLatencyBucketDefs) - 1
			for i, def := range llmLatencyBucketDefs {
				if def.HighMs < 0 || low < def.HighMs {
					idx = i
					break
				}
			}
			counts[idx] += b.Count
			continue
		}
		overlaps := make([]int64, len(llmLatencyBucketDefs))
		bestIdx := 0
		var bestOverlap int64 = -1
		var assigned int64
		for i, def := range llmLatencyBucketDefs {
			oLow := max(low, def.LowMs)
			oHigh := high
			if def.HighMs >= 0 && def.HighMs < oHigh {
				oHigh = def.HighMs
			}
			if oHigh > oLow {
				ov := oHigh - oLow
				overlaps[i] = ov
				if ov > bestOverlap {
					bestOverlap = ov
					bestIdx = i
				}
				part := (b.Count * ov) / totalSpan
				counts[i] += part
				assigned += part
			}
		}
		if rem := b.Count - assigned; rem > 0 {
			counts[bestIdx] += rem
		}
	}
	out := make([]opsLatencyBucket, len(llmLatencyBucketDefs))
	for i, def := range llmLatencyBucketDefs {
		out[i] = opsLatencyBucket{Range: def.Label, Count: counts[i]}
	}
	return out
}

func parseLatencyRangeMs(raw string) (int64, int64, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, 0, false
	}
	if strings.HasPrefix(s, "<=") {
		v, ok := parseDurationTokenMs(strings.TrimPrefix(s, "<="), "")
		return 0, v, ok
	}
	if strings.HasPrefix(s, "<") {
		v, ok := parseDurationTokenMs(strings.TrimPrefix(s, "<"), "")
		return 0, v, ok
	}
	if strings.HasPrefix(s, ">=") {
		v, ok := parseDurationTokenMs(strings.TrimPrefix(s, ">="), "")
		return v, -1, ok
	}
	if strings.HasPrefix(s, ">") {
		v, ok := parseDurationTokenMs(strings.TrimPrefix(s, ">"), "")
		return v, -1, ok
	}
	if strings.HasSuffix(s, "+") {
		v, ok := parseDurationTokenMs(strings.TrimSuffix(s, "+"), "")
		return v, -1, ok
	}
	parts := strings.Split(s, "-")
	if len(parts) != 2 {
		return 0, 0, false
	}
	rightUnit := detectDurationUnit(parts[1])
	low, ok1 := parseDurationTokenMs(parts[0], rightUnit)
	high, ok2 := parseDurationTokenMs(parts[1], "")
	if !ok1 || !ok2 || high < low {
		return 0, 0, false
	}
	return low, high, true
}

func detectDurationUnit(tok string) string {
	t := strings.TrimSpace(tok)
	if strings.HasSuffix(t, "ms") {
		return "ms"
	}
	if strings.HasSuffix(t, "s") {
		return "s"
	}
	return ""
}

func parseDurationTokenMs(tok, fallbackUnit string) (int64, bool) {
	t := strings.TrimSpace(tok)
	unit := detectDurationUnit(t)
	if unit != "" {
		t = strings.TrimSpace(strings.TrimSuffix(t, unit))
	} else {
		unit = fallbackUnit
	}
	val, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0, false
	}
	if unit == "s" {
		return int64(math.Round(val * 1000)), true
	}
	return int64(math.Round(val)), true
}

func buildTTFTBuckets(ttft opsPercentilesView, successCount, totalCount int64) []opsLatencyBucket {
	out := make([]opsLatencyBucket, len(ttftBucketDefs))
	for i, def := range ttftBucketDefs {
		out[i].Range = def.Label
	}
	sampleTotal := successCount
	if sampleTotal <= 0 {
		sampleTotal = totalCount
	}
	if sampleTotal <= 0 {
		return out
	}
	type cdfPoint struct {
		ms float64
		q  float64
	}
	points := []cdfPoint{{ms: 0, q: 0}}
	addPoint := func(ptr *float64, q float64) {
		if ptr == nil || *ptr < 0 {
			return
		}
		ms := *ptr
		if ms < points[len(points)-1].ms {
			ms = points[len(points)-1].ms
		}
		points = append(points, cdfPoint{ms: ms, q: q})
	}
	addPoint(ttft.P50, 0.50)
	addPoint(ttft.P90, 0.90)
	addPoint(ttft.P95, 0.95)
	addPoint(ttft.P99, 0.99)
	if ttft.Max != nil && *ttft.Max >= points[len(points)-1].ms {
		points = append(points, cdfPoint{ms: *ttft.Max, q: 1.0})
	} else if len(points) > 1 && points[len(points)-1].q < 1.0 {
		points = append(points, cdfPoint{ms: points[len(points)-1].ms * 1.25, q: 1.0})
	}
	if len(points) <= 1 {
		if ttft.Avg != nil && *ttft.Avg >= 0 {
			for i, def := range ttftBucketDefs {
				if def.HighMs < 0 || *ttft.Avg < float64(def.HighMs) {
					out[i].Count = sampleTotal
					break
				}
			}
		}
		return out
	}
	evalCDF := func(ms float64) float64 {
		if ms <= 0 {
			return 0
		}
		for i := 1; i < len(points); i++ {
			if ms <= points[i].ms {
				span := points[i].ms - points[i-1].ms
				if span <= 0 {
					return points[i].q
				}
				frac := (ms - points[i-1].ms) / span
				return points[i-1].q + frac*(points[i].q-points[i-1].q)
			}
		}
		return 1.0
	}
	var assigned int64
	prevQ := 0.0
	for i, def := range ttftBucketDefs {
		nextQ := 1.0
		if def.HighMs >= 0 {
			nextQ = evalCDF(float64(def.HighMs))
		}
		share := max(0, nextQ-prevQ)
		prevQ = nextQ
		if i == len(ttftBucketDefs)-1 {
			out[i].Count = max(0, sampleTotal-assigned)
		} else {
			c := int64(math.Round(float64(sampleTotal) * share))
			if assigned+c > sampleTotal {
				c = sampleTotal - assigned
			}
			out[i].Count = c
			assigned += c
		}
	}
	return out
}

func parseRemainingSeconds(raw string, now time.Time) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			rem := int64(math.Ceil(t.Sub(now).Seconds()))
			if rem < 0 {
				return 0
			}
			return rem
		}
	}
	return 0
}

func recentAccountTrafficShares(ctx context.Context, s *core.Server, groupID int64, now time.Time) (map[int64]float64, bool) {
	if s == nil || s.OfficialDB == nil {
		return nil, false
	}
	since := now.Add(-5 * time.Minute)
	q := s.OfficialDB.UsageLog.Query().Where(usagelog.CreatedAtGTE(since))
	if groupID > 0 {
		q = q.Where(usagelog.GroupIDEQ(groupID))
	}
	var rows []struct {
		AccountID int64 `json:"account_id"`
		Count     int64 `json:"count"`
	}
	if err := q.GroupBy(usagelog.FieldAccountID).Aggregate(officialent.Count()).Scan(ctx, &rows); err != nil {
		return nil, false
	}
	var total int64
	for _, r := range rows {
		if r.AccountID > 0 && r.Count > 0 {
			total += r.Count
		}
	}
	shares := make(map[int64]float64, len(rows))
	if total > 0 {
		for _, r := range rows {
			if r.AccountID > 0 && r.Count > 0 {
				shares[r.AccountID] = math.Round((float64(r.Count)/float64(total))*10000) / 100
			}
		}
	}
	return shares, true
}
