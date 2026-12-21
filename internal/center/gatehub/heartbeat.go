package gatehub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

type cachedObservation struct {
	Digest string                 `json:"digest"`
	SeenAt int64                  `json:"seen_at"`
	Host   *fleetproto.HostSample `json:"host,omitempty"`
}

func (h *Hub) readObservation(ctx context.Context, deviceID string) (*cachedObservation, error) {
	raw, ok, err := h.kv.Get(ctx, "gate:obs:"+deviceID)
	if err != nil || !ok {
		return nil, err
	}
	var obs cachedObservation
	if err := json.Unmarshal([]byte(raw), &obs); err != nil {
		return nil, nil
	}
	return &obs, nil
}

func (h *Hub) writeObservation(ctx context.Context, deviceID string, obs cachedObservation) error {
	raw, err := json.Marshal(obs)
	if err != nil {
		return err
	}
	return h.kv.Set(ctx, "gate:obs:"+deviceID, string(raw), ObservationTTL)
}

// HandleHeartbeat processes delta or full Gate heartbeats (with optional gzip).
// Steady-state unchanged heartbeats update only the TTL-bounded KV observation
// and perform zero database writes.
func (h *Hub) HandleHeartbeat(w http.ResponseWriter, r *http.Request) {
	dev, ok := DeviceFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
		return
	}
	var hb fleetproto.Heartbeat
	if err := decodeMaybeGzipJSON(r, &hb, fleetproto.MaxHeartbeatBytes); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidHeartbeat))
		return
	}
	now := h.nowFn().UTC()
	if err := fleetproto.ValidateHeartbeat(hb, now); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, fleetproto.ErrCodeInvalidHeartbeat))
		return
	}
	obs, err := h.readObservation(r.Context(), dev.DeviceID)
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "heartbeat_unavailable"))
		return
	}
	if obs == nil {
		obs = &cachedObservation{}
	}
	reply := fleetproto.HeartbeatReply{
		Protocol:         fleetproto.HeartbeatProtocol,
		CommandPublicKey: h.cmdPubB64,
		CommandKeyID:     h.cmdKeyID,
	}
	if origin := h.publicOrigin(); isValidPublicOrigin(origin) {
		reply.CenterURL = origin
	}

	if !hb.Full && obs.Digest != hb.Digest {
		obs.SeenAt = now.Unix()
		if hb.Host != nil {
			obs.Host = hb.Host
		}
		if err := h.writeObservation(r.Context(), dev.DeviceID, *obs); err != nil {
			platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "heartbeat_unavailable"))
			return
		}
		reply.NeedFull = true
		platform.WriteJSON(w, http.StatusOK, reply)
		return
	}

	if hb.Full {
		if err := h.applyFullSnapshot(r.Context(), dev, hb, now.Unix()); err != nil {
			platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "heartbeat_save_failed"))
			return
		}
		obs.Digest = hb.Digest
	}

	if hb.Ops != nil {
		h.RecordOpsRealtime(dev.SiteKey, hb.Ops)
	}

	if hb.Report != nil {
		h.reportMetrics.received.Add(1)
		if err := h.reportSink.HandleReport(r.Context(), dev.SiteKey, dev.DeviceID, *hb.Report); err != nil {
			h.reportMetrics.errors.Add(1)
			platform.WriteError(w, r, platform.Fail(http.StatusInternalServerError, "report_sink_failed"))
			return
		}
	}

	obs.SeenAt = now.Unix()
	if hb.Host != nil {
		obs.Host = hb.Host
	}
	if err := h.writeObservation(r.Context(), dev.DeviceID, *obs); err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "heartbeat_unavailable"))
		return
	}
	reply.Digest = hb.Digest
	platform.WriteJSON(w, http.StatusOK, reply)
}

func (h *Hub) applyFullSnapshot(ctx context.Context, dev *DeviceRecord, hb fleetproto.Heartbeat, nowUnix int64) error {
	suMap := selfUpdateToMap(hb.SelfUpdate)
	nextMissing := canonicalCaps(hb.MissingCapabilities)
	devChanged := dev.Version != hb.Version ||
		dev.Arch != hb.Arch ||
		dev.Hostname != hb.Hostname ||
		dev.CenterURL != hb.CenterURL ||
		dev.DeployMode != hb.DeployMode ||
		dev.Sub2APIVersion != hb.Sub2APIVersion ||
		dev.LastDigest != hb.Digest ||
		dev.LastSeenAt == 0 ||
		!equalJSONIgnoringTime(dev.SelfUpdate, suMap) ||
		!slices.Equal(canonicalCaps(dev.MissingCapabilities), nextMissing)

	if devChanged {
		upd := *dev
		upd.Version = hb.Version
		upd.Arch = hb.Arch
		upd.Hostname = hb.Hostname
		upd.CenterURL = hb.CenterURL
		upd.DeployMode = hb.DeployMode
		upd.Sub2APIVersion = hb.Sub2APIVersion
		upd.LastDigest = hb.Digest
		if dev.LastSeenAt == 0 {
			upd.LastSeenAt = nowUnix
		}
		upd.SelfUpdate = suMap
		upd.MissingCapabilities = nextMissing
		upd.UpdatedAt = nowUnix
		if err := h.store.UpdateDeviceSnapshot(ctx, upd); err != nil {
			return err
		}
	}

	siteRec, err := h.store.GetSite(ctx, dev.SiteKey)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	nextSite := *siteRec
	siteChanged := false
	if hb.DeployMode != "" && nextSite.DeployMode != hb.DeployMode {
		nextSite.DeployMode = hb.DeployMode
		siteChanged = true
	}
	if hb.Sub2APIVersion != "" && nextSite.Sub2APIVersion != hb.Sub2APIVersion {
		nextSite.Sub2APIVersion = hb.Sub2APIVersion
		siteChanged = true
	}
	if hb.Health != nil {
		healthAt := hb.Health.ObservedAt.Unix()
		if healthAt <= 0 {
			healthAt = nowUnix
		}
		if nextSite.HealthStatus != hb.Health.Status ||
			nextSite.HealthError != hb.Health.Error ||
			nextSite.GatewayErrorRatePPM != hb.Health.GatewayErrorRatePPM ||
			nextSite.GatewayLatencyMS != hb.Health.GatewayLatencyMS ||
			nextSite.ConfigDriftCount != hb.Health.ConfigDriftCount {
			nextSite.HealthStatus = hb.Health.Status
			nextSite.HealthError = hb.Health.Error
			nextSite.LastHealthAt = healthAt
			nextSite.GatewayErrorRatePPM = hb.Health.GatewayErrorRatePPM
			nextSite.GatewayLatencyMS = hb.Health.GatewayLatencyMS
			nextSite.ConfigDriftCount = hb.Health.ConfigDriftCount
			siteChanged = true
		}
	}
	if siteChanged {
		nextSite.UpdatedAt = nowUnix
		return h.store.UpdateSiteSnapshot(ctx, nextSite)
	}
	return nil
}

// CheckpointOfflineGates persists final last_seen_at once when an active device
// exceeds the offline threshold, avoiding per-heartbeat database writes.
func (h *Hub) CheckpointOfflineGates(ctx context.Context, now time.Time) error {
	devices, err := h.store.ListActiveDevices(ctx)
	if err != nil {
		return err
	}
	offlineSec := int64(fleetproto.OfflineAfter.Seconds())
	for _, dev := range devices {
		obs, err := h.readObservation(ctx, dev.DeviceID)
		if err != nil || obs == nil || obs.SeenAt <= 0 {
			continue
		}
		if now.Unix()-obs.SeenAt < offlineSec {
			continue
		}
		if _, err := h.store.UpdateDeviceLastSeenIfOlder(ctx, dev.DeviceID, obs.SeenAt); err != nil {
			return err
		}
	}
	return nil
}

func decodeMaybeGzipJSON(r *http.Request, out any, maxBytes int64) error {
	defer func() { _ = r.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > maxBytes {
		return errors.New("payload exceeds size limit")
	}
	if r.Header.Get("Content-Encoding") == "gzip" {
		raw, err = fleetproto.GzipDecode(raw, maxBytes)
		if err != nil {
			return err
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("trailing json data")
	}
	return nil
}

func selfUpdateToMap(su *fleetproto.SelfUpdateStatus) map[string]any {
	if su == nil {
		return nil
	}
	return map[string]any{
		"version": su.Version,
		"state":   su.State,
		"done":    su.Done,
		"total":   su.Total,
		"speed":   su.Speed,
		"source":  su.Source,
		"error":   su.Error,
		"at":      su.At,
	}
}

func equalJSONIgnoringTime(a, b map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	strip := func(in map[string]any) string {
		if len(in) == 0 {
			return ""
		}
		cp := make(map[string]any, len(in))
		for k, v := range in {
			if k != "at" {
				cp[k] = v
			}
		}
		raw, _ := json.Marshal(cp)
		return string(raw)
	}
	return strip(a) == strip(b)
}

func canonicalCaps(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}
