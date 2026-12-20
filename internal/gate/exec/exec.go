// Package exec implements Gate-side business command executors that call the
// local official Sub2API admin API using the host-local admin key and probe
// public upstream endpoints via the SSRF-safe public dialer.
package exec

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/platform"
)

// Deps supplies host-local dependencies to Gate command executors.
type Deps struct {
	OfficialBaseURL  string
	AdminKey         string
	OfficialClient   *http.Client
	PublicHTTPClient *http.Client
	PublicDialer     *platform.PublicDialer
	IdempotencyStore IdempotencyStore
	Logger           *slog.Logger
	Now              func() time.Time
}

type runtime struct {
	official        *officialClient
	pubHTTP         *http.Client
	pubDial         platform.PublicDialer
	customPubClient bool
	idem            IdempotencyStore
	log             *slog.Logger
	now             func() time.Time
}

// Register binds all built-in business command executors and invokes the
// reserved site executor registration hook on reg.
func Register(reg *gate.ExecutorRegistry, deps Deps) {
	if reg == nil {
		return
	}
	rt := newRuntime(deps)
	reg.Register(fleetproto.CommandAccountAction, rt.wrap(rt.handleAccountAction))
	reg.Register(fleetproto.CommandAccountProbeSync, rt.wrap(rt.handleAccountProbeSync))
	reg.Register(fleetproto.CommandUserAction, rt.wrap(rt.handleUserAction))
	reg.Register(fleetproto.CommandRedeemIssue, rt.wrap(rt.handleRedeemIssue))
	reg.Register(fleetproto.CommandSiteHealthCheck, rt.wrap(rt.handleSiteHealthCheck))
	reg.Register(fleetproto.CommandExitProbe, rt.wrap(rt.handleExitProbe))
	registerSiteExecutors(reg, deps)
}

func newRuntime(deps Deps) *runtime {
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	idem := deps.IdempotencyStore
	if idem == nil {
		idem = NewMemoryIdempotencyStore(nowFn)
	}
	var dialer platform.PublicDialer
	if deps.PublicDialer != nil {
		dialer = *deps.PublicDialer
	}
	pubHTTP := deps.PublicHTTPClient
	customPubClient := pubHTTP != nil
	if pubHTTP == nil {
		if deps.PublicDialer != nil {
			tr := &http.Transport{
				Proxy:                 nil,
				DialContext:           dialer.DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
				IdleConnTimeout:       30 * time.Second,
				MaxIdleConnsPerHost:   4,
			}
			pubHTTP = &http.Client{
				Timeout:   15 * time.Second,
				Transport: tr,
				CheckRedirect: func(req *http.Request, via []*http.Request) error {
					if len(via) >= 3 {
						return platform.ErrPublicRedirectLimit
					}
					_, err := platform.ValidatePublicURL(req.URL.String(), false)
					return err
				},
			}
		} else {
			pubHTTP = platform.NewPublicHTTPClient(15*time.Second, 3)
		}
	}
	return &runtime{
		official:        newOfficialClient(deps.OfficialBaseURL, deps.AdminKey, deps.OfficialClient, log),
		pubHTTP:         pubHTTP,
		pubDial:         dialer,
		customPubClient: customPubClient,
		idem:            idem,
		log:             log,
		now:             nowFn,
	}
}

type handlerFunc func(ctx context.Context, cmd fleetproto.CommandEnvelope) (res json.RawMessage, replayRes json.RawMessage, err error)

// wrap enforces op_id idempotency (with in-flight barrier), never caches
// one-time secrets in the replay payload, and ensures every returned error is a
// sanitized *fleetproto.CommandError.
func (rt *runtime) wrap(fn handlerFunc) gate.ExecutorFunc {
	return func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		opID := strings.TrimSpace(cmd.OpID)
		if opID == "" {
			return nil, newCmdError(errCodeInvalidInput, "op_id is required", false)
		}
		rec, acquired := rt.idem.TryAcquire(opID)
		if !acquired {
			if rec.InFlight {
				return nil, newCmdError(fleetproto.ErrCodeDuplicateOperation, "operation already in progress", true)
			}
			if rec.Err != nil {
				return nil, rec.Err
			}
			if len(rec.ReplayResult) > 0 {
				return rec.ReplayResult, nil
			}
			return json.RawMessage(`{"replayed":true}`), nil
		}

		res, replayRes, err := fn(ctx, cmd)
		if err != nil {
			cmdErr := toCommandError(err)
			rt.idem.Complete(opID, nil, cmdErr)
			return nil, cmdErr
		}
		if len(res) == 0 {
			res = json.RawMessage(`{}`)
		}
		if len(replayRes) == 0 {
			replayRes = res
		}
		rt.idem.Complete(opID, replayRes, nil)
		return res, nil
	}
}

func newCmdError(code, msg string, retryable bool) *fleetproto.CommandError {
	return &fleetproto.CommandError{
		Code:      code,
		Message:   msg,
		Retryable: retryable,
	}
}

func toCommandError(err error) *fleetproto.CommandError {
	if err == nil {
		return nil
	}
	var ce *fleetproto.CommandError
	if errors.As(err, &ce) && ce != nil && ce.Code != "" {
		return ce
	}
	return newCmdError("command_failed", "command execution failed", false)
}

func marshalJSON(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, newCmdError("internal_error", "failed to encode result", false)
	}
	return raw, nil
}
