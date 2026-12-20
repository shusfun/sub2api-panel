package gate

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"runtime"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
)

// ExecutorFunc handles a verified, non-expired, deduplicated command envelope.
// Implementations return JSON result bytes or an error.
type ExecutorFunc func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error)

// ExecutorRegistry stores command handlers keyed by CommandKind.
type ExecutorRegistry struct {
	mu       sync.RWMutex
	handlers map[fleetproto.CommandKind]ExecutorFunc
}

// NewExecutorRegistry creates an empty ExecutorRegistry.
func NewExecutorRegistry() *ExecutorRegistry {
	return &ExecutorRegistry{handlers: map[fleetproto.CommandKind]ExecutorFunc{}}
}

func newExecutorRegistry() *ExecutorRegistry {
	return NewExecutorRegistry()
}

// Register binds fn to kind. Passing nil removes the handler.
func (r *ExecutorRegistry) Register(kind fleetproto.CommandKind, fn ExecutorFunc) {
	r.mu.Lock()
	if fn == nil {
		delete(r.handlers, kind)
	} else {
		r.handlers[kind] = fn
	}
	r.mu.Unlock()
}

// Get returns the executor registered for kind, if any.
func (r *ExecutorRegistry) Get(kind fleetproto.CommandKind) (ExecutorFunc, bool) {
	return r.get(kind)
}

func (r *ExecutorRegistry) get(kind fleetproto.CommandKind) (ExecutorFunc, bool) {
	r.mu.RLock()
	fn, ok := r.handlers[kind]
	r.mu.RUnlock()
	return fn, ok
}

func (r *ExecutorRegistry) kinds() []fleetproto.CommandKind {
	r.mu.RLock()
	out := make([]fleetproto.CommandKind, 0, len(r.handlers))
	for kind := range r.handlers {
		out = append(out, kind)
	}
	r.mu.RUnlock()
	return out
}

type workerRunner struct {
	mu          sync.Mutex
	running     map[string]context.CancelFunc
	wg          sync.WaitGroup
	concurrency int
	slotCh      chan struct{}
}

func newWorkerRunner(concurrency int) *workerRunner {
	if concurrency <= 0 {
		concurrency = 4
	}
	return &workerRunner{
		running:     map[string]context.CancelFunc{},
		concurrency: concurrency,
		slotCh:      make(chan struct{}, 1),
	}
}

func (w *workerRunner) stop() {
	w.mu.Lock()
	for _, cancel := range w.running {
		cancel()
	}
	w.mu.Unlock()
	w.wg.Wait()
}

func (w *workerRunner) cancelID(commandID string) {
	w.mu.Lock()
	cancel := w.running[commandID]
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *workerRunner) snapshot() (inFlight []string, free int) {
	w.mu.Lock()
	out := make([]string, 0, len(w.running))
	for id := range w.running {
		out = append(out, id)
	}
	free = w.concurrency - len(w.running)
	if free < 0 {
		free = 0
	}
	w.mu.Unlock()
	return out, free
}

func (w *workerRunner) waitForSlot(ctx context.Context) bool {
	for {
		w.mu.Lock()
		hasSlot := len(w.running) < w.concurrency
		w.mu.Unlock()
		if hasSlot {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-w.slotCh:
		}
	}
}

func (w *workerRunner) signalSlot() {
	select {
	case w.slotCh <- struct{}{}:
	default:
	}
}

func (w *workerRunner) start(ctx context.Context, cmd fleetproto.CommandEnvelope, run func(context.Context, fleetproto.CommandEnvelope)) (started bool, full bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.running[cmd.CommandID]; exists {
		return false, false
	}
	if len(w.running) >= w.concurrency {
		return false, true
	}
	deadline := time.Unix(cmd.ExpiresAt, 0)
	jobCtx, cancel := context.WithDeadline(ctx, deadline)
	w.running[cmd.CommandID] = cancel
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer cancel()
		defer func() {
			w.mu.Lock()
			delete(w.running, cmd.CommandID)
			w.mu.Unlock()
			w.signalSlot()
		}()
		run(jobCtx, cmd)
	}()
	return true, false
}

func (a *Agent) pollOnce(ctx context.Context, w *workerRunner) error {
	if a.isRevoked() {
		return ErrGateRevoked
	}
	// Do not long-poll with zero free capacity: wait until a worker releases a
	// slot so InFlight always leaves room for center to lease new commands.
	if !w.waitForSlot(ctx) {
		return ctx.Err()
	}
	if a.isRevoked() {
		return ErrGateRevoked
	}
	inFlight, _ := w.snapshot()
	req := fleetproto.PollRequest{
		Protocol:       fleetproto.ProtocolVersion,
		Version:        a.version,
		Arch:           runtime.GOARCH,
		SupportedKinds: a.registry.kinds(),
		InFlight:       inFlight,
		Concurrency:    w.concurrency,
	}
	var reply fleetproto.PollResponse
	if _, err := a.center.Call(ctx, http.MethodPost, "/gate/poll", req, &reply); err != nil {
		return err
	}
	if reply.Protocol != fleetproto.ProtocolVersion || reply.HeartbeatProtocol != fleetproto.HeartbeatProtocol {
		return errors.New("unsupported poll protocol version")
	}
	for _, id := range reply.Cancel {
		w.cancelID(id)
	}
	for _, cmd := range reply.Commands {
		if err := a.validateIncomingCommand(cmd); err != nil {
			a.reportRejectedCommand(ctx, cmd, err)
			continue
		}
		if started, full := w.start(ctx, cmd, a.executeCommand); !started && full {
			slog.Warn("gate dropped leased command due to full worker pool", "command_id", cmd.CommandID, "op_id", cmd.OpID)
		}
	}
	return nil
}

// validateIncomingCommand verifies structural bounds, expiry, trusted center
// Ed25519 signature, device/site binding, and non-revoked status.
func (a *Agent) validateIncomingCommand(cmd fleetproto.CommandEnvelope) error {
	if a.isRevoked() {
		return ErrGateRevoked
	}
	now := a.nowFn()
	if err := fleetproto.ValidateCommandEnvelope(cmd, now); err != nil {
		return err
	}
	if cmd.DeviceID != a.cfg.DeviceID || cmd.SiteKey != a.cfg.SiteKey {
		return errors.New("command target mismatch")
	}
	pub, keyID := a.center.CommandPublicKey()
	if len(pub) == 0 {
		return errors.New("command signing key unavailable")
	}
	if keyID != "" && cmd.KeyID != keyID {
		return errors.New(fleetproto.ErrCodeSignatureInvalid)
	}
	if err := fleetproto.VerifyCommandSignature(cmd, pub); err != nil {
		return errors.New(fleetproto.ErrCodeSignatureInvalid)
	}
	return nil
}

func (a *Agent) reportRejectedCommand(ctx context.Context, cmd fleetproto.CommandEnvelope, reason error) {
	if cmd.CommandID == "" || cmd.Attempt < 1 || cmd.LeaseToken == "" {
		return
	}
	code := fleetproto.ErrCodeInvalidCommand
	switch reason.Error() {
	case fleetproto.ErrCodeCommandExpired:
		code = fleetproto.ErrCodeCommandExpired
	case fleetproto.ErrCodeSignatureInvalid:
		code = fleetproto.ErrCodeSignatureInvalid
	case fleetproto.ErrCodeDuplicateOperation:
		code = fleetproto.ErrCodeDuplicateOperation
	}
	repCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	req := fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		OK:         false,
		Error:      &fleetproto.CommandError{Code: code, Message: reason.Error()},
		FinishedAt: a.nowFn().Unix(),
	}
	_, _ = a.center.Call(repCtx, http.MethodPost, "/gate/commands/"+cmd.CommandID+"/result", req, nil)
}

func (a *Agent) executeCommand(ctx context.Context, cmd fleetproto.CommandEnvelope) {
	// Record op_id idempotency barrier before crossing into any side-effect executor.
	a.mu.Lock()
	if a.st.Revoked {
		a.mu.Unlock()
		return
	}
	now := a.nowFn()
	if _, dup := a.st.SeenOps[cmd.OpID]; dup {
		a.mu.Unlock()
		a.reportRejectedCommand(ctx, cmd, errors.New(fleetproto.ErrCodeDuplicateOperation))
		return
	}
	a.st.prune(now)
	a.st.SeenOps[cmd.OpID] = SeenOp{
		CommandID: cmd.CommandID,
		Status:    "running",
		At:        now.Unix(),
	}
	if err := a.st.save(a.paths.State); err != nil {
		delete(a.st.SeenOps, cmd.OpID)
		a.mu.Unlock()
		slog.Error("gate state save failed before command", "command_id", cmd.CommandID, "error", err)
		return
	}
	a.mu.Unlock()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	leaseReq := fleetproto.CommandLeaseRequest{Attempt: cmd.Attempt, LeaseToken: cmd.LeaseToken}
	if _, err := a.center.Call(ctx, http.MethodPost, "/gate/commands/"+cmd.CommandID+"/renew", leaseReq, nil); err != nil {
		a.markOpStatus(cmd.OpID, cmd.CommandID, "failed")
		return
	}

	execCtx := WithTaskLease(ctx, TaskLease{
		CommandID:  cmd.CommandID,
		OpID:       cmd.OpID,
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
	})

	progress := func(stage string) {
		pCtx, pCancel := context.WithTimeout(execCtx, 3*time.Second)
		defer pCancel()
		req := fleetproto.CommandProgressRequest{
			Attempt:    cmd.Attempt,
			LeaseToken: cmd.LeaseToken,
			Stage:      stage,
		}
		if code, _ := a.center.Call(pCtx, http.MethodPost, "/gate/commands/"+cmd.CommandID+"/progress", req, nil); code == http.StatusConflict {
			cancel()
		}
	}
	progress("executing")

	renewDone := make(chan struct{})
	defer close(renewDone)
	go func() {
		ticker := time.NewTicker(fleetproto.DefaultCommandRenewEvery)
		defer ticker.Stop()
		for {
			select {
			case <-renewDone:
				return
			case <-execCtx.Done():
				return
			case <-ticker.C:
				if _, err := a.center.Call(execCtx, http.MethodPost, "/gate/commands/"+cmd.CommandID+"/renew", leaseReq, nil); err != nil {
					cancel()
					return
				}
			}
		}
	}()

	handler, ok := a.registry.get(cmd.Kind)
	resReq := fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		FinishedAt: a.nowFn().Unix(),
	}
	if !ok {
		resReq.OK = false
		resReq.Error = &fleetproto.CommandError{Code: "unsupported_command", Message: string(cmd.Kind)}
	} else {
		raw, err := handler(execCtx, cmd)
		resReq.FinishedAt = a.nowFn().Unix()
		if err != nil {
			resReq.OK = false
			var cmdErr *fleetproto.CommandError
			if errors.As(err, &cmdErr) && cmdErr != nil && cmdErr.Code != "" {
				resReq.Error = &fleetproto.CommandError{
					Code:      cmdErr.Code,
					Message:   trimErrMessage(cmdErr.Message),
					Retryable: cmdErr.Retryable,
				}
			} else {
				code := "command_failed"
				if errors.Is(execCtx.Err(), context.Canceled) {
					code = "command_cancelled"
				} else if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
					code = fleetproto.ErrCodeCommandExpired
				}
				resReq.Error = &fleetproto.CommandError{Code: code, Message: trimErrMessage(err.Error())}
			}
		} else {
			resReq.OK = true
			if len(raw) == 0 {
				raw = json.RawMessage(`{}`)
			}
			if len(raw) > fleetproto.MaxPayloadBytes {
				resReq.OK = false
				resReq.Error = &fleetproto.CommandError{Code: "result_too_large", Message: "command result exceeded limit"}
			} else {
				resReq.Result = raw
			}
		}
	}

	status := "succeeded"
	if !resReq.OK {
		status = "failed"
	}
	a.markOpStatus(cmd.OpID, cmd.CommandID, status)

	reportCtx := execCtx
	if execCtx.Err() != nil {
		var rCancel context.CancelFunc
		reportCtx, rCancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer rCancel()
	}
	for attempt := 0; attempt < 3; attempt++ {
		code, err := a.center.Call(reportCtx, http.MethodPost, "/gate/commands/"+cmd.CommandID+"/result", resReq, nil)
		if err == nil || code == http.StatusConflict {
			return
		}
		sleepCtx(reportCtx, time.Second)
	}
}

func (a *Agent) markOpStatus(opID, commandID, status string) {
	a.mu.Lock()
	a.st.SeenOps[opID] = SeenOp{
		CommandID: commandID,
		Status:    status,
		At:        a.nowFn().Unix(),
	}
	_ = a.st.save(a.paths.State)
	a.mu.Unlock()
}

func trimErrMessage(msg string) string {
	if len(msg) > 512 {
		return msg[:512]
	}
	return msg
}
