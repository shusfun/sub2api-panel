package exec

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

type healthCheckResult struct {
	Status     string `json:"status"` // healthy, unhealthy
	HTTPStatus int    `json:"http_status,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
}

func (rt *runtime) handleSiteHealthCheck(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, json.RawMessage, error) {
	if len(strings.TrimSpace(string(cmd.Payload))) > 0 {
		var empty struct{}
		if err := decodeStrict(cmd.Payload, &empty); err != nil {
			return nil, nil, err
		}
	}
	start := rt.now()
	hc := rt.official.withTimeout(5 * time.Second)
	resp, err := hc.open(ctx, http.MethodGet, "/health", "", nil)
	latency := rt.now().Sub(start).Milliseconds()
	if err != nil {
		res := healthCheckResult{Status: "unhealthy", LatencyMS: latency}
		raw, mErr := marshalJSON(res)
		return raw, raw, mErr
	}
	defer resp.Body.Close()

	status := "healthy"
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		status = "unhealthy"
	}
	raw, err := marshalJSON(healthCheckResult{
		Status:     status,
		HTTPStatus: resp.StatusCode,
		LatencyMS:  latency,
	})
	return raw, raw, err
}

type exitProbePayload struct {
	URL       string `json:"url"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

type exitProbeResult struct {
	Host       string `json:"host"`
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	ErrorCode  string `json:"error_code,omitempty"`
}

func (rt *runtime) handleExitProbe(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, json.RawMessage, error) {
	var in exitProbePayload
	if err := decodeStrict(cmd.Payload, &in); err != nil {
		return nil, nil, err
	}
	u, err := platform.ValidatePublicURL(in.URL, false)
	if err != nil {
		return nil, nil, newCmdError(errCodeInvalidInput, err.Error(), false)
	}
	timeout := 5 * time.Second
	if in.TimeoutMS != 0 {
		if in.TimeoutMS < 500 || in.TimeoutMS > 15_000 {
			return nil, nil, newCmdError(errCodeInvalidInput, "timeout_ms must be between 500 and 15000", false)
		}
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Pre-resolve with the public dialer so private DNS rebinding fails immediately
	// with a controlled error even before dialing.
	if !rt.customPubClient {
		if _, err := rt.pubDial.ResolvePublic(probeCtx, u.Hostname()); err != nil {
			if errors.Is(err, platform.ErrPublicURLPrivate) {
				return nil, nil, newCmdError(errCodeInvalidInput, err.Error(), false)
			}
			raw, mErr := marshalJSON(exitProbeResult{
				Host:      u.Hostname(),
				Reachable: false,
				ErrorCode: errCodeProbeFailed,
			})
			return raw, raw, mErr
		}
	}

	start := rt.now()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, u.String(), nil)
	if err != nil {
		return nil, nil, newCmdError(errCodeInvalidInput, "invalid probe url", false)
	}
	resp, err := rt.pubHTTP.Do(req)
	if err == nil && resp.StatusCode == http.StatusMethodNotAllowed {
		_ = resp.Body.Close()
		reqGet, rErr := http.NewRequestWithContext(probeCtx, http.MethodGet, u.String(), nil)
		if rErr == nil {
			resp, err = rt.pubHTTP.Do(reqGet)
		}
	}
	latency := rt.now().Sub(start).Milliseconds()
	if err != nil {
		code := errCodeProbeFailed
		switch {
		case errors.Is(err, platform.ErrPublicURLPrivate):
			code = "public_url_private"
		case errors.Is(err, platform.ErrPublicRedirectLimit):
			code = "public_redirect_limit"
		case errors.Is(err, context.DeadlineExceeded):
			code = "probe_timeout"
		}
		rt.log.Warn("exit probe failed", "op_id", cmd.OpID, "host", u.Hostname(), "error_code", code)
		raw, mErr := marshalJSON(exitProbeResult{
			Host:      u.Hostname(),
			Reachable: false,
			LatencyMS: latency,
			ErrorCode: code,
		})
		return raw, raw, mErr
	}
	defer resp.Body.Close()

	raw, err := marshalJSON(exitProbeResult{
		Host:       u.Hostname(),
		Reachable:  true,
		StatusCode: resp.StatusCode,
		LatencyMS:  latency,
	})
	return raw, raw, err
}
