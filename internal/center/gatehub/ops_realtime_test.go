package gatehub

import (
	"fmt"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

func TestOpsRealtimeCacheBoundedAndZeroIdleChurn(t *testing.T) {
	now := time.Now().UTC()
	cache := newOpsRealtimeCache()

	s := &fleetproto.OpsRealtimeSample{
		ObservedAt: now,
		Enabled:    true,
		QPS:        fleetproto.OpsRateSample{Current: 1.5, Peak: 3.0, Avg: 1.2},
	}
	cache.put("site-a", s, now)
	// Identical sample with newer timestamp refreshes seenAt without appending duplicate history.
	sSame := *s
	sSame.ObservedAt = now.Add(5 * time.Second)
	cache.put("site-a", &sSame, now.Add(5*time.Second))

	entry, ok := cache.get("site-a", now.Add(6*time.Second))
	if !ok || len(entry.History) != 1 {
		t.Fatalf("expected 1 history point for unchanged sample, got ok=%v len=%d", ok, len(entry.History))
	}

	// Ring buffer stays bounded to maxOpsHistoryPoints.
	for i := 1; i <= maxOpsHistoryPoints+10; i++ {
		next := *s
		next.QPS.Current = float64(i)
		next.ObservedAt = now.Add(time.Duration(i) * time.Second)
		cache.put("site-a", &next, next.ObservedAt)
	}
	entry, ok = cache.get("site-a", now.Add(time.Duration(maxOpsHistoryPoints+10)*time.Second))
	if !ok || len(entry.History) != maxOpsHistoryPoints {
		t.Fatalf("expected history bounded to %d, got %d", maxOpsHistoryPoints, len(entry.History))
	}

	// Expired entries are not returned.
	if _, ok := cache.get("site-a", now.Add(OpsRealtimeTTL+time.Hour)); ok {
		t.Fatal("expected expired entry to be hidden")
	}

	// Total site count stays bounded to maxOpsCacheSites.
	for i := 0; i < maxOpsCacheSites+25; i++ {
		ts := now.Add(time.Duration(i) * time.Millisecond)
		sample := *s
		sample.ObservedAt = ts
		cache.put(fmt.Sprintf("site-%d", i), &sample, ts)
	}
	if len(cache.entries) > maxOpsCacheSites {
		t.Fatalf("expected cache size <= %d, got %d", maxOpsCacheSites, len(cache.entries))
	}
}
