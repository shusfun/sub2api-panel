package gatehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	// DefaultCallTimeout bounds synchronous Call waits when caller passes timeout <= 0.
	DefaultCallTimeout = 15 * time.Second
	// MaxCallTimeout prevents callers from pinning synchronous waiters indefinitely.
	MaxCallTimeout = 2 * time.Minute
	// defaultCallPollInterval is the fallback DB poll cadence for multi-instance result delivery.
	defaultCallPollInterval = 250 * time.Millisecond
	// minCallCommandTTL ensures signed command expiry always exceeds IssuedAt even for short test timeouts.
	minCallCommandTTL = 15 * time.Second
	// maxResultWaiters caps concurrent in-process synchronous waiters to keep memory strictly bounded.
	maxResultWaiters = 1024
)

var (
	// ErrSiteNotFound indicates no managed site exists for the supplied numeric site ID.
	ErrSiteNotFound = errors.New("未找到对应站点")
	// ErrGateOffline indicates the target site's Gate is offline, missing, or revoked.
	ErrGateOffline = errors.New("站点 Gate 离线")
	// ErrGateTimeout indicates the target site's Gate did not report a result before timeout.
	ErrGateTimeout = errors.New("站点 Gate 未在时限内响应")
	// ErrTooManyCalls indicates the in-process synchronous waiter table reached its hard bound.
	ErrTooManyCalls = errors.New("同步站点调用并发已达上限")
)

// CallError represents a terminal command failure returned by Gate or center lifecycle.
type CallError struct {
	Code      string
	Message   string
	CommandID string
	OpID      string
}

func (e *CallError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("gate call failed (%s): %s", e.Code, e.Message)
	}
	return fmt.Sprintf("gate call failed (%s)", e.Code)
}

// SiteResolver maps a numeric site ID to its site record and active Gate device.
// Implemented by entStore and test memStore without breaking external Store implementations.
type SiteResolver interface {
	GetSiteByID(ctx context.Context, siteID int64) (*SiteRecord, error)
	GetActiveDeviceBySiteKey(ctx context.Context, siteKey string) (*DeviceRecord, error)
}

// ResultNotifier provides optional cross-instance wakeups (e.g. Redis Pub/Sub)
// when a command reaches a terminal state. Single-instance deployments rely on
// the bounded in-process wait set plus periodic result-table polling fallback.
type ResultNotifier interface {
	Publish(ctx context.Context, commandID string)
	Subscribe(ctx context.Context, commandID string) (<-chan struct{}, func())
}

type callOpIDKey struct{}

// WithCallOpID attaches a caller-supplied idempotency op_id (8..128 chars) to ctx.
// Callers executing site.mutate should pass a stable op_id matching their audit record.
func WithCallOpID(ctx context.Context, opID string) context.Context {
	return context.WithValue(ctx, callOpIDKey{}, strings.TrimSpace(opID))
}

// CallOpIDFromContext returns the idempotency op_id attached to ctx, if any.
func CallOpIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(callOpIDKey{}).(string)
	return v
}

// Call signs and enqueues a command for siteID with an idempotent op_id, verifies
// the site's Gate is online, and synchronously waits for a terminal result using
// in-process notification, optional cross-instance notification, and DB polling fallback.
//
// Security note: callers invoking CommandSiteMutate ("site.mutate") MUST enforce
// operator permission checks, TOTP step-up verification (when sensitive), and audit
// logging prior to calling Call. Call logs the op_id and command_id for audit correlation.
func (h *Hub) Call(ctx context.Context, siteID int64, kind fleetproto.CommandKind, params any, timeout time.Duration) (json.RawMessage, error) {
	if siteID <= 0 {
		return nil, errors.New("invalid site_id")
	}
	if !fleetproto.ValidCommandKind(kind) {
		return nil, errors.New("unknown command kind")
	}
	if err := validateCallParams(kind, params); err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = DefaultCallTimeout
	}
	if timeout > MaxCallTimeout {
		timeout = MaxCallTimeout
	}

	opID := CallOpIDFromContext(ctx)
	if opID == "" {
		opID = "call_" + randomHexToken(12)
	} else if len(opID) < 8 || len(opID) > 128 || strings.ContainsAny(opID, " \t\r\n/\\") {
		return nil, errors.New("invalid op_id")
	}

	resolver, ok := h.store.(SiteResolver)
	if !ok {
		return nil, errors.New("gatehub store does not support site ID lookup")
	}
	siteRec, err := resolver.GetSiteByID(ctx, siteID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrSiteNotFound
		}
		return nil, err
	}
	dev, err := resolver.GetActiveDeviceBySiteKey(ctx, siteRec.SiteKey)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrGateOffline
		}
		return nil, err
	}
	if dev.Status != "active" || !h.isDeviceOnline(ctx, dev) {
		return nil, ErrGateOffline
	}

	ttl := timeout + 5*time.Second
	if ttl < minCallCommandTTL {
		ttl = minCallCommandTTL
	}
	ttl = time.Duration(math.Ceil(ttl.Seconds())) * time.Second

	rec, created, err := h.EnqueueCommand(ctx, dev.DeviceID, opID, kind, params, ttl)
	if err != nil {
		return nil, err
	}
	slog.Info("gatehub call dispatched",
		"op_id", rec.OpID,
		"command_id", rec.CommandID,
		"site_id", siteID,
		"site_key", dev.SiteKey,
		"kind", kind,
		"replayed", !created,
	)

	// Fast path: idempotent replay may already have a terminal result stored.
	if res, done, err := h.evalCommandTerminal(ctx, rec); done {
		return res, err
	}

	localCh, unregLocal, err := h.resultWaiters.register(rec.CommandID)
	if err != nil {
		return nil, err
	}
	defer func() { unregLocal() }()

	var remoteCh <-chan struct{}
	if h.resultNotifier != nil {
		var unregRemote func()
		remoteCh, unregRemote = h.resultNotifier.Subscribe(ctx, rec.CommandID)
		if unregRemote != nil {
			defer unregRemote()
		}
	}

	// Re-check once after registering waiters to close the check-then-wait race window.
	if cur, qerr := h.store.GetCommand(ctx, rec.CommandID); qerr == nil {
		if res, done, err := h.evalCommandTerminal(ctx, cur); done {
			return res, err
		}
	}

	pollEvery := h.callPollInterval
	if pollEvery <= 0 {
		pollEvery = defaultCallPollInterval
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			// Final lookup avoids reporting timeout when result landed concurrently.
			if cur, qerr := h.store.GetCommand(ctx, rec.CommandID); qerr == nil {
				if res, done, err := h.evalCommandTerminal(ctx, cur); done {
					return res, err
				}
			}
			return nil, ErrGateTimeout
		case <-localCh:
			cur, qerr := h.store.GetCommand(ctx, rec.CommandID)
			if qerr != nil {
				return nil, qerr
			}
			if res, done, err := h.evalCommandTerminal(ctx, cur); done {
				return res, err
			}
			// Re-arm local waiter only if a spurious wakeup occurred.
			unregLocal()
			localCh, unregLocal = h.resultWaiters.reregister(rec.CommandID)
		case <-remoteCh:
			cur, qerr := h.store.GetCommand(ctx, rec.CommandID)
			if qerr != nil {
				return nil, qerr
			}
			if res, done, err := h.evalCommandTerminal(ctx, cur); done {
				return res, err
			}
			remoteCh = nil // avoid busy loop if channel was closed; polling fallback takes over
		case <-ticker.C:
			cur, qerr := h.store.GetCommand(ctx, rec.CommandID)
			if qerr != nil {
				continue
			}
			if res, done, err := h.evalCommandTerminal(ctx, cur); done {
				return res, err
			}
		}
	}
}

func (h *Hub) isDeviceOnline(ctx context.Context, dev *DeviceRecord) bool {
	lastSeen := dev.LastSeenAt
	if obs, err := h.readObservation(ctx, dev.DeviceID); err == nil && obs != nil && obs.SeenAt > lastSeen {
		lastSeen = obs.SeenAt
	}
	if lastSeen <= 0 {
		return false
	}
	offlineSec := int64(fleetproto.OfflineAfter.Seconds())
	return h.nowFn().Unix()-lastSeen < offlineSec
}

func (h *Hub) notifyCommandResult(ctx context.Context, commandID string) {
	h.resultWaiters.notify(commandID)
	if h.resultNotifier != nil {
		h.resultNotifier.Publish(ctx, commandID)
	}
}

func (h *Hub) evalCommandTerminal(ctx context.Context, rec *CommandRecord) (json.RawMessage, bool, error) {
	switch rec.Status {
	case fleetproto.CommandStatusSucceeded:
		if raw, ok := h.takeTransientResult(ctx, rec, isOneTimeRedactedResult(rec)); ok {
			return raw, true, nil
		}
		if len(rec.Result) == 0 {
			return json.RawMessage(`{}`), true, nil
		}
		return rec.Result, true, nil
	case fleetproto.CommandStatusFailed:
		code := rec.ErrorCode
		if code == "" {
			code = "command_failed"
		}
		return nil, true, &CallError{
			Code:      code,
			Message:   rec.ErrorMessage,
			CommandID: rec.CommandID,
			OpID:      rec.OpID,
		}
	case fleetproto.CommandStatusExpired:
		return nil, true, &CallError{
			Code:      fleetproto.ErrCodeCommandExpired,
			CommandID: rec.CommandID,
			OpID:      rec.OpID,
		}
	case fleetproto.CommandStatusCancelled:
		return nil, true, &CallError{
			Code:      "command_cancelled",
			CommandID: rec.CommandID,
			OpID:      rec.OpID,
		}
	default:
		return nil, false, nil
	}
}

func validateCallParams(kind fleetproto.CommandKind, params any) error {
	if kind != fleetproto.CommandSiteQuery && kind != fleetproto.CommandSiteMutate {
		return nil
	}
	switch v := params.(type) {
	case fleetproto.SiteCallParams:
		return v.Validate()
	case *fleetproto.SiteCallParams:
		if v == nil {
			return errors.New("sitecall params required")
		}
		return v.Validate()
	case json.RawMessage:
		var p fleetproto.SiteCallParams
		dec := json.NewDecoder(strings.NewReader(string(v)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return errors.New("invalid sitecall params")
		}
		if err := dec.Decode(new(any)); err != nil && !errors.Is(err, io.EOF) {
			return errors.New("invalid sitecall params")
		}
		return p.Validate()
	default:
		return errors.New("site.query/site.mutate require fleetproto.SiteCallParams")
	}
}

// resultWaitSet tracks bounded in-process waiters keyed by command_id.
// All channels are removed when the caller returns or when notified.
type resultWaitSet struct {
	mu       sync.Mutex
	max      int
	channels map[string]chan struct{}
}

func newResultWaitSet(max int) *resultWaitSet {
	if max <= 0 {
		max = maxResultWaiters
	}
	return &resultWaitSet{
		max:      max,
		channels: make(map[string]chan struct{}),
	}
}

func (w *resultWaitSet) register(commandID string) (<-chan struct{}, func(), error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ch, ok := w.channels[commandID]; ok {
		return ch, func() {}, nil
	}
	if len(w.channels) >= w.max {
		return nil, nil, ErrTooManyCalls
	}
	ch := make(chan struct{})
	w.channels[commandID] = ch
	return ch, func() {
		w.mu.Lock()
		if cur, ok := w.channels[commandID]; ok && cur == ch {
			delete(w.channels, commandID)
		}
		w.mu.Unlock()
	}, nil
}

func (w *resultWaitSet) reregister(commandID string) (<-chan struct{}, func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ch, ok := w.channels[commandID]; ok {
		return ch, func() {}
	}
	if len(w.channels) >= w.max {
		return nil, func() {}
	}
	ch := make(chan struct{})
	w.channels[commandID] = ch
	return ch, func() {
		w.mu.Lock()
		if cur, ok := w.channels[commandID]; ok && cur == ch {
			delete(w.channels, commandID)
		}
		w.mu.Unlock()
	}
}

func (w *resultWaitSet) notify(commandID string) {
	w.mu.Lock()
	if ch, ok := w.channels[commandID]; ok {
		close(ch)
		delete(w.channels, commandID)
	}
	w.mu.Unlock()
}

func (w *resultWaitSet) len() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.channels)
}
