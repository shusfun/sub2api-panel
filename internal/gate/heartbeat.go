package gate

import (
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
)

// HeartbeatState tracks the last acknowledged snapshot digest and calibration times
// so unchanged heartbeats transmit only a compact digest (delta) while periodically
// sending a full calibration snapshot.
type HeartbeatState struct {
	mu        sync.Mutex
	digest    string
	fullAt    time.Time
	sampleAt  time.Time
	opsDigest string
	opsAt     time.Time
}

// Reset clears acknowledged digest state so the next heartbeat sends a full snapshot.
func (h *HeartbeatState) Reset() {
	h.mu.Lock()
	h.digest = ""
	h.fullAt = time.Time{}
	h.sampleAt = time.Time{}
	h.opsDigest = ""
	h.opsAt = time.Time{}
	h.mu.Unlock()
}

// Prepare builds the wire heartbeat payload (full or delta) for snapshot at time now.
func (h *HeartbeatState) Prepare(snapshot fleetproto.Heartbeat, now time.Time, fullEvery, sampleEvery time.Duration) (fleetproto.Heartbeat, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if fullEvery <= 0 {
		fullEvery = fleetproto.HeartbeatFullEvery
	}
	if sampleEvery <= 0 {
		sampleEvery = fleetproto.HostSampleEvery
	}
	digest, err := fleetproto.HeartbeatDigest(snapshot)
	if err != nil {
		return fleetproto.Heartbeat{}, err
	}
	full := h.digest == "" || h.digest != digest || now.Sub(h.fullAt) >= fullEvery
	wire := fleetproto.Heartbeat{
		Protocol: fleetproto.HeartbeatProtocol,
		Digest:   digest,
		Full:     full,
		Report:   snapshot.Report,
	}
	if full {
		wire = snapshot
		wire.Protocol = fleetproto.HeartbeatProtocol
		wire.Digest = digest
		wire.Full = true
	}
	wire.Host = nil
	if snapshot.Host != nil && (h.sampleAt.IsZero() || now.Sub(h.sampleAt) >= sampleEvery) {
		cp := *snapshot.Host
		wire.Host = &cp
	}
	wire.Ops = nil
	if snapshot.Ops != nil {
		opsDig := fleetproto.OpsSampleDigest(snapshot.Ops)
		if opsDig != "" && (h.opsDigest == "" || opsDig != h.opsDigest || now.Sub(h.opsAt) >= fleetproto.OpsRefreshEvery) {
			cp := *snapshot.Ops
			wire.Ops = &cp
		}
	}
	return wire, nil
}

// Acknowledge updates local digest and calibration timestamps after center responds.
func (h *HeartbeatState) Acknowledge(sent fleetproto.Heartbeat, reply fleetproto.HeartbeatReply, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if reply.NeedFull {
		h.digest = ""
		h.opsDigest = ""
		return
	}
	if sent.Protocol != fleetproto.HeartbeatProtocol || reply.Digest != sent.Digest {
		return
	}
	h.digest = sent.Digest
	if sent.Full {
		h.fullAt = now
	}
	if sent.Host != nil {
		h.sampleAt = now
	}
	if sent.Ops != nil {
		h.opsDigest = fleetproto.OpsSampleDigest(sent.Ops)
		h.opsAt = now
	}
}
