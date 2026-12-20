package gatehub

import (
	"context"
	"errors"
	"strings"

	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/internal/fleetproto"
)

// MaxPresenceBatch caps the number of device IDs queried in one Presence call
// so memory usage and KV round-trips stay strictly bounded.
const MaxPresenceBatch = 1024

// DevicePresence reports real-time Gate liveness read from the TTL-bounded KV
// observation store (Redis with platform.RedisPrefix in multi-instance deployments,
// or bounded in-memory KV when Redis is absent). DB last_seen_at is never used
// to judge online/offline state.
type DevicePresence struct {
	Online     bool
	LastSeenAt int64
}

// Presence batch-reads real-time heartbeat observations for deviceIDs and evaluates
// liveness against fleetproto.OfflineAfter. Empty and duplicate IDs are skipped,
// batches larger than MaxPresenceBatch are truncated, and KV read errors fail closed
// (Online=false).
func (h *Hub) Presence(ctx context.Context, deviceIDs []string) map[string]DevicePresence {
	if h == nil || h.kv == nil || len(deviceIDs) == 0 {
		return map[string]DevicePresence{}
	}
	limit := len(deviceIDs)
	if limit > MaxPresenceBatch {
		limit = MaxPresenceBatch
	}
	seen := make(map[string]struct{}, limit)
	unique := make([]string, 0, limit)
	for _, raw := range deviceIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
		if len(unique) >= MaxPresenceBatch {
			break
		}
	}
	out := make(map[string]DevicePresence, len(unique))
	if len(unique) == 0 {
		return out
	}
	nowUnix := h.nowFn().UTC().Unix()
	offlineSec := int64(fleetproto.OfflineAfter.Seconds())
	for _, id := range unique {
		obs, err := h.readObservation(ctx, id)
		if err != nil || obs == nil || obs.SeenAt <= 0 {
			out[id] = DevicePresence{}
			continue
		}
		out[id] = DevicePresence{
			Online:     nowUnix-obs.SeenAt < offlineSec,
			LastSeenAt: obs.SeenAt,
		}
	}
	return out
}

// IsSiteOnline checks real-time Gate presence for siteID without falling back
// to DB last_seen_at.
func (h *Hub) IsSiteOnline(ctx context.Context, siteID int64) (bool, error) {
	if h == nil || h.store == nil || siteID <= 0 {
		return false, ErrGateOffline
	}
	resolver, ok := h.store.(SiteResolver)
	if !ok {
		return false, errors.New("gatehub store does not support site ID lookup")
	}
	siteRec, err := resolver.GetSiteByID(ctx, siteID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, ErrSiteNotFound
		}
		return false, err
	}
	dev, err := resolver.GetActiveDeviceBySiteKey(ctx, siteRec.SiteKey)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if dev == nil || dev.Status != string(gatedevice.StatusActive) || dev.DeviceID == "" {
		return false, nil
	}
	pres := h.Presence(ctx, []string{dev.DeviceID})
	return pres[dev.DeviceID].Online, nil
}
