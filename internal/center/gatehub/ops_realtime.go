package gatehub

import (
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	// OpsRealtimeTTL expires stale site ops samples when a Gate stops reporting.
	OpsRealtimeTTL = 5 * time.Minute
	// maxOpsCacheSites bounds center memory across multi-site fleets.
	maxOpsCacheSites = 512
	// maxOpsHistoryPoints keeps a small ring of recent samples for live trend charts.
	maxOpsHistoryPoints = 30
)

// OpsTrendPoint is a compact point stored in the bounded in-memory ring buffer.
type OpsTrendPoint struct {
	ObservedAt         time.Time `json:"observed_at"`
	QPS                float64   `json:"qps"`
	TPS                float64   `json:"tps"`
	RequestCount       int64     `json:"request_count"`
	TokenConsumed      int64     `json:"token_consumed"`
	ErrorCountTotal    int64     `json:"error_count_total"`
	BusinessLimited    int64     `json:"business_limited_count"`
	ErrorCountSLA      int64     `json:"error_count_sla"`
	UpstreamExcl429529 int64     `json:"upstream_error_count_excl_429_529"`
	Upstream429Count   int64     `json:"upstream_429_count"`
	Upstream529Count   int64     `json:"upstream_529_count"`
	AccountSwitchCount int64     `json:"account_switch_count"`
}

// OpsRealtimeEntry holds the latest sample and bounded history for a single site.
type OpsRealtimeEntry struct {
	SiteKey string
	Digest  string
	SeenAt  time.Time
	Sample  *fleetproto.OpsRealtimeSample
	History []OpsTrendPoint
}

type opsRealtimeCache struct {
	mu      sync.RWMutex
	entries map[string]*opsCacheSlot
}

type opsCacheSlot struct {
	siteKey string
	digest  string
	seenAt  time.Time
	sample  *fleetproto.OpsRealtimeSample
	history []OpsTrendPoint
}

func newOpsRealtimeCache() *opsRealtimeCache {
	return &opsRealtimeCache{
		entries: make(map[string]*opsCacheSlot),
	}
}

func (c *opsRealtimeCache) put(siteKey string, sample *fleetproto.OpsRealtimeSample, now time.Time) {
	if c == nil || siteKey == "" || sample == nil {
		return
	}
	digest := fleetproto.OpsSampleDigest(sample)
	cp := *sample
	var switches int64
	if sample.AccountSwitchCount != nil {
		switches = *sample.AccountSwitchCount
	}
	pt := OpsTrendPoint{
		ObservedAt:         sample.ObservedAt,
		QPS:                sample.QPS.Current,
		TPS:                sample.TPS.Current,
		RequestCount:       sample.RequestCountTotal,
		TokenConsumed:      sample.TokenConsumed,
		ErrorCountTotal:    sample.ErrorCountTotal,
		BusinessLimited:    sample.BusinessLimited,
		ErrorCountSLA:      sample.ErrorCountSLA,
		UpstreamExcl429529: sample.UpstreamExcl429529,
		Upstream429Count:   sample.Upstream429Count,
		Upstream529Count:   sample.Upstream529Count,
		AccountSwitchCount: switches,
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	slot := c.entries[siteKey]
	if slot != nil && slot.digest == digest {
		// Unchanged sample only refreshes TTL timestamp (zero allocation / no history churn).
		slot.seenAt = now
		return
	}
	if slot == nil {
		if len(c.entries) >= maxOpsCacheSites {
			// Evict the oldest slot (prefer expired first) to keep memory strictly bounded.
			var oldestKey string
			var oldestTime time.Time
			for k, v := range c.entries {
				if oldestKey == "" || v.seenAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.seenAt
				}
			}
			if oldestKey != "" {
				delete(c.entries, oldestKey)
			}
		}
		slot = &opsCacheSlot{siteKey: siteKey}
		c.entries[siteKey] = slot
	}
	slot.digest = digest
	slot.seenAt = now
	slot.sample = &cp
	if len(slot.history) >= maxOpsHistoryPoints {
		copy(slot.history, slot.history[1:])
		slot.history[len(slot.history)-1] = pt
	} else {
		slot.history = append(slot.history, pt)
	}
}

func (c *opsRealtimeCache) get(siteKey string, now time.Time) (OpsRealtimeEntry, bool) {
	if c == nil || siteKey == "" {
		return OpsRealtimeEntry{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	slot := c.entries[siteKey]
	if slot == nil || slot.sample == nil || now.Sub(slot.seenAt) > OpsRealtimeTTL {
		return OpsRealtimeEntry{}, false
	}
	cp := *slot.sample
	hist := make([]OpsTrendPoint, len(slot.history))
	copy(hist, slot.history)
	return OpsRealtimeEntry{
		SiteKey: slot.siteKey,
		Digest:  slot.digest,
		SeenAt:  slot.seenAt,
		Sample:  &cp,
		History: hist,
	}, true
}

func (c *opsRealtimeCache) list(siteKeys []string, now time.Time) []OpsRealtimeEntry {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []OpsRealtimeEntry
	if len(siteKeys) == 0 {
		out = make([]OpsRealtimeEntry, 0, len(c.entries))
		for _, slot := range c.entries {
			if slot == nil || slot.sample == nil || now.Sub(slot.seenAt) > OpsRealtimeTTL {
				continue
			}
			cp := *slot.sample
			hist := make([]OpsTrendPoint, len(slot.history))
			copy(hist, slot.history)
			out = append(out, OpsRealtimeEntry{
				SiteKey: slot.siteKey,
				Digest:  slot.digest,
				SeenAt:  slot.seenAt,
				Sample:  &cp,
				History: hist,
			})
		}
		return out
	}
	out = make([]OpsRealtimeEntry, 0, len(siteKeys))
	for _, key := range siteKeys {
		slot := c.entries[key]
		if slot == nil || slot.sample == nil || now.Sub(slot.seenAt) > OpsRealtimeTTL {
			continue
		}
		cp := *slot.sample
		hist := make([]OpsTrendPoint, len(slot.history))
		copy(hist, slot.history)
		out = append(out, OpsRealtimeEntry{
			SiteKey: slot.siteKey,
			Digest:  slot.digest,
			SeenAt:  slot.seenAt,
			Sample:  &cp,
			History: hist,
		})
	}
	return out
}

// GetOpsRealtime returns the latest fresh real-time ops sample for siteKey.
func (h *Hub) GetOpsRealtime(siteKey string) (OpsRealtimeEntry, bool) {
	if h == nil || h.opsCache == nil {
		return OpsRealtimeEntry{}, false
	}
	return h.opsCache.get(siteKey, h.nowFn().UTC())
}

// ListOpsRealtime returns fresh real-time ops samples for siteKeys (or all cached sites if empty).
func (h *Hub) ListOpsRealtime(siteKeys []string) []OpsRealtimeEntry {
	if h == nil || h.opsCache == nil {
		return nil
	}
	return h.opsCache.list(siteKeys, h.nowFn().UTC())
}

// RecordOpsRealtime stores a validated sample (used by heartbeat ingest and tests).
func (h *Hub) RecordOpsRealtime(siteKey string, sample *fleetproto.OpsRealtimeSample) {
	if h == nil || h.opsCache == nil || sample == nil {
		return
	}
	h.opsCache.put(siteKey, sample, h.nowFn().UTC())
}
