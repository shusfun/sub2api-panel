package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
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

// ResolveSiteID extracts the target site ID from query ("site" or "site_id") or
// path value ("site_id"), enforces operator site permissions (returning 403
// "forbidden" on unauthorized access), and falls back to the unique authorized
// or online site when the parameter is omitted.
func (s *Server) ResolveSiteID(ctx context.Context, r *http.Request, op platform.OperatorPrincipal) (int64, error) {
	if r == nil {
		return 0, platform.FailField("site", "缺少 site 参数")
	}

	var raw string
	var provided bool
	if r.URL != nil {
		q := r.URL.Query()
		if q.Has("site") {
			raw = q.Get("site")
			provided = true
		} else if q.Has("site_id") {
			raw = q.Get("site_id")
			provided = true
		}
	}
	if !provided {
		if pv := r.PathValue("site_id"); pv != "" {
			raw = pv
			provided = true
		}
	}

	if provided {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return 0, platform.FailField("site", "site 参数不能为空且必须为正整数")
		}
		siteID, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil || siteID <= 0 {
			return 0, platform.FailField("site", "site 参数必须为正整数")
		}
		if !platform.Can(op, platform.ActionSiteRead, siteID) {
			return 0, platform.Fail(http.StatusForbidden, "forbidden")
		}
		return siteID, nil
	}

	allSites, allowedIDs := platform.AllowedSiteIDs(op, platform.ActionSiteRead)
	if !allSites && len(allowedIDs) == 0 {
		return 0, platform.Fail(http.StatusForbidden, "forbidden")
	}

	if s == nil || s.Database == nil {
		if !allSites && len(allowedIDs) == 1 {
			return allowedIDs[0], nil
		}
		return 0, platform.FailField("site", "缺少 site 参数")
	}

	q := s.Database.Site.Query()
	if !allSites {
		intIDs := make([]int, 0, len(allowedIDs))
		for _, id := range allowedIDs {
			intIDs = append(intIDs, int(id))
		}
		q = q.Where(site.IDIn(intIDs...))
	}
	rows, err := q.Select(site.FieldID, site.FieldSiteKey).Limit(1000).All(ctx)
	if err != nil {
		return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if len(rows) == 1 {
		onlyID := int64(rows[0].ID)
		if !platform.Can(op, platform.ActionSiteRead, onlyID) {
			return 0, platform.Fail(http.StatusForbidden, "forbidden")
		}
		return onlyID, nil
	}
	if len(rows) > 1 {
		keyToID := make(map[string]int64, len(rows))
		keys := make([]string, 0, len(rows))
		for _, row := range rows {
			if row.SiteKey == "" {
				continue
			}
			keyToID[row.SiteKey] = int64(row.ID)
			keys = append(keys, row.SiteKey)
		}
		if len(keys) > 0 {
			cutoff := time.Now().Add(-fleetproto.OfflineAfter).Unix()
			devs, err := s.Database.GateDevice.Query().
				Where(
					gatedevice.SiteKeyIn(keys...),
					gatedevice.StatusEQ(gatedevice.StatusActive),
					gatedevice.LastSeenAtGTE(cutoff),
				).
				Select(gatedevice.FieldSiteKey).
				All(ctx)
			if err != nil {
				return 0, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			onlineSites := make(map[int64]struct{}, len(devs))
			for _, dev := range devs {
				if sid, ok := keyToID[dev.SiteKey]; ok {
					onlineSites[sid] = struct{}{}
				}
			}
			if len(onlineSites) == 1 {
				for onlyID := range onlineSites {
					if !platform.Can(op, platform.ActionSiteRead, onlyID) {
						return 0, platform.Fail(http.StatusForbidden, "forbidden")
					}
					return onlyID, nil
				}
			}
		}
	}

	return 0, platform.FailField("site", "缺少 site 参数")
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
	case "sitecall_kind_mismatch":
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	default:
		return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
	}
}
