package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

func (s *Server) siteCallRegistry() *sitecall.Registry {
	if s != nil && s.SiteCalls != nil {
		return s.SiteCalls
	}
	return sitecall.DefaultRegistry()
}

// ResolveSiteID extracts the target site ID strictly from the "site_key" query
// parameter, validates syntax with platform.IsFleetSegmentID (400), resolves the
// internal ID via platform.LookupSiteIDByKey (404 when missing), and enforces
// operator ActionSiteRead permission (403 "forbidden" when unauthorized).
//
// Legacy numeric "site" / "site_id" query parameters and path "site_id" values
// are explicitly rejected with 400.
//
// Omitted "site_key" no longer falls back to a unique authorized or online site:
// this stays strictly equivalent to the frontend empty state ("请先选择一个站点"),
// preventing accidental reads or writes against an implicit site when a second
// site is added or comes online. Operators without any ActionSiteRead grant
// still receive 403 "forbidden".
func (s *Server) ResolveSiteID(ctx context.Context, r *http.Request, op platform.OperatorPrincipal) (int64, error) {
	if r == nil || r.URL == nil {
		return 0, platform.FailField("site_key", "缺少 site_key 参数")
	}

	q := r.URL.Query()
	if q.Has("site") || q.Has("site_id") || r.PathValue("site_id") != "" {
		return 0, platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
	}
	if s != nil && s.IsStandalone() {
		return s.resolveStandaloneSiteIDForRequest(ctx, q, op)
	}
	if !q.Has("site_key") {
		allSites, allowedIDs := platform.AllowedSiteIDs(op, platform.ActionSiteRead)
		if !allSites && len(allowedIDs) == 0 {
			return 0, platform.Fail(http.StatusForbidden, "forbidden")
		}
		return 0, platform.FailField("site_key", "缺少 site_key 参数")
	}

	raw := strings.TrimSpace(q.Get("site_key"))
	if !platform.IsFleetSegmentID(raw) {
		return 0, platform.FailField("site_key", "site_key 参数不合法")
	}
	if s == nil || s.Database == nil {
		return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	siteID, err := platform.LookupSiteIDByKey(ctx, s.Database, raw)
	if err != nil {
		return 0, err
	}
	if !platform.Can(op, platform.ActionSiteRead, siteID) {
		return 0, platform.Fail(http.StatusForbidden, "forbidden")
	}
	return siteID, nil
}

// SiteQuery dispatches a signed CommandSiteQuery ("site.query") to the target
// site's Gate and decodes the response through the allowlisted sitecall mapper.
func (s *Server) SiteQuery(ctx context.Context, siteID int64, endpointID string, pathParams map[string]string, query map[string][]string, timeout time.Duration) (any, error) {
	if s == nil || s.GateHub == nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if siteID <= 0 {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	params := fleetproto.SiteCallParams{
		EndpointID: endpointID,
		PathParams: pathParams,
		Query:      flattenQuery(query),
	}
	if err := params.Validate(); err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	raw, err := s.GateHub.Call(ctx, siteID, fleetproto.CommandSiteQuery, params, timeout)
	if err != nil {
		return nil, mapSiteCallError(err)
	}
	out, err := s.siteCallRegistry().Map(endpointID, raw)
	if err != nil {
		return nil, mapSiteCallError(err)
	}
	return out, nil
}

// SiteMutate dispatches a signed CommandSiteMutate ("site.mutate") to the target
// site's Gate with optional caller-supplied idempotency opID and decodes the
// response through the allowlisted sitecall mapper.
func (s *Server) SiteMutate(ctx context.Context, siteID int64, endpointID string, pathParams map[string]string, query map[string][]string, body any, opID string, timeout time.Duration) (any, error) {
	if s == nil || s.GateHub == nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if siteID <= 0 {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	var rawBody json.RawMessage
	switch v := body.(type) {
	case nil:
	case json.RawMessage:
		rawBody = v
	case []byte:
		rawBody = json.RawMessage(v)
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		rawBody = encoded
	}
	params := fleetproto.SiteCallParams{
		EndpointID: endpointID,
		PathParams: pathParams,
		Query:      flattenQuery(query),
		Body:       rawBody,
	}
	if err := params.Validate(); err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if trimmedOpID := strings.TrimSpace(opID); trimmedOpID != "" {
		if len(trimmedOpID) < 8 || len(trimmedOpID) > 128 || strings.ContainsAny(trimmedOpID, " \t\r\n/\\") {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		ctx = gatehub.WithCallOpID(ctx, trimmedOpID)
	}
	raw, err := s.GateHub.Call(ctx, siteID, fleetproto.CommandSiteMutate, params, timeout)
	if err != nil {
		return nil, mapSiteCallError(err)
	}
	out, err := s.siteCallRegistry().Map(endpointID, raw)
	if err != nil {
		return nil, mapSiteCallError(err)
	}
	return out, nil
}

func flattenQuery(query map[string][]string) map[string]string {
	if len(query) == 0 {
		return nil
	}
	out := make(map[string]string, len(query))
	for k, vals := range query {
		if len(vals) == 0 {
			continue
		}
		if len(vals) == 1 {
			out[k] = vals[0]
		} else {
			out[k] = strings.Join(vals, ",")
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mapSiteCallError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, gatehub.ErrSiteNotFound):
		return platform.Fail(http.StatusNotFound, "not_found")
	case errors.Is(err, gatehub.ErrGateOffline):
		return platform.Fail(http.StatusServiceUnavailable, "gate_offline")
	case errors.Is(err, gatehub.ErrGateTimeout):
		return platform.Fail(http.StatusGatewayTimeout, "gate_timeout")
	case errors.Is(err, gatehub.ErrTooManyCalls):
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	case errors.Is(err, sitecall.ErrNoMapper):
		return platform.Fail(http.StatusNotImplemented, "not_implemented")
	case errors.Is(err, sitecall.ErrInvalidPayload), errors.Is(err, sitecall.ErrUpstreamEnvelope):
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	var ce *gatehub.CallError
	if errors.As(err, &ce) {
		return mapCallError(ce)
	}
	var prob *platform.Problem
	if errors.As(err, &prob) {
		return prob
	}
	return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
}

func mapCallError(ce *gatehub.CallError) error {
	// Never propagate raw upstream messages; match only known controlled codes.
	code := ce.Code
	if code == "" || code == "command_failed" {
		code = ce.Message
	}
	switch code {
	case "upstream_bad_request", "sitecall_invalid_params", "sitecall_invalid_path_param", "sitecall_invalid_body":
		return platform.Fail(http.StatusBadRequest, "operation_rejected")
	case "upstream_unauthorized":
		return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
	case "site_step_up_required":
		return platform.Fail(http.StatusConflict, "site_step_up_required")
	case "channel_monitor_disabled":
		return platform.Fail(http.StatusForbidden, "channel_monitor_disabled")
	case "upstream_forbidden":
		return platform.Fail(http.StatusForbidden, "not_allowed")
	case "upstream_not_found":
		return platform.Fail(http.StatusNotFound, "not_found")
	case "upstream_conflict":
		return platform.Fail(http.StatusConflict, "conflict")
	case "upstream_rate_limited":
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	case "upstream_timeout", fleetproto.ErrCodeCommandExpired:
		return platform.Fail(http.StatusGatewayTimeout, "gate_timeout")
	case "upstream_unavailable", "sitecall_admin_key_missing", "sitecall_config_invalid":
		return platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	case "sitecall_unknown_endpoint":
		return platform.Fail(http.StatusNotImplemented, "not_implemented")
	case "sitecall_response_too_large", "sitecall_invalid_response", "upstream_error":
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	case "plugin_stage_unavailable":
		return platform.Fail(http.StatusBadGateway, "plugin_stage_unavailable")
	case "plugin_stage_hash_mismatch":
		return platform.Fail(http.StatusConflict, "plugin_stage_hash_mismatch")
	case "sitecall_kind_mismatch":
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	default:
		return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
	}
}
