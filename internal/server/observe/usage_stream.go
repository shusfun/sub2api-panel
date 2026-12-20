package observe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func BuildUsageStreamSnapshot(s *core.Server) func(context.Context, string, string) ([]byte, error) {
	return func(ctx context.Context, _ string, rawQuery string) ([]byte, error) {
		query, err := url.ParseQuery(rawQuery)
		if err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if _, err := ParseUsageFilter(query, time.Now().In(s.UsageZone()), true); err != nil {
			return nil, err
		}
		var op platform.OperatorPrincipal
		if ref, ok := core.PrincipalRefFromContext(ctx); ok {
			op, err = s.ResolvePrincipal(ctx, ref)
			if err != nil {
				return nil, err
			}
		} else {
			actor, pErr := strconv.ParseInt(query.Get("actor"), 10, 64)
			if pErr != nil || actor < 1 {
				return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			op, err = s.ResolvePrincipalFromContext(ctx, actor)
			if err != nil {
				return nil, err
			}
		}
		if !platform.CanAny(op, platform.ActionSiteRead) {
			return nil, platform.Fail(http.StatusForbidden, "not_allowed")
		}
		summary, err := BuildAdminUsageSummary(s, ctx, op, query, 1)
		if err != nil {
			return nil, err
		}
		return json.Marshal(summary)
	}
}

func adminUsageStream(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		query, err := AdminUsageQuery(s, r.Context(), a, r.URL.Query())
		if err != nil {
			return err
		}
		if _, err := ParseUsageFilter(query, time.Now().In(s.UsageZone()), true); err != nil {
			return err
		}
		return openUsageStream(s, w, r, a, query, true)
	}
}

func openUsageStream(s *core.Server, w http.ResponseWriter, r *http.Request, a core.SessionAuth, query url.Values, admin bool) error {
	if s.UsageHub == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	ref := s.PrincipalRefFromAuth(a)
	cursor := query.Get("cursor")
	query.Del("cursor")
	if ref.Standalone {
		query.Del("actor")
	} else {
		query.Set("actor", strconv.FormatInt(a.Operator.ID, 10))
	}
	query.Set("admin", strconv.FormatBool(admin))
	scope := DashboardScopeForPrincipal(s, ref, query, admin)
	previous, err := ResumeUsage(r.Context(), s, scope, cursor)
	if err != nil {
		return err
	}
	ch, unsubscribe := s.UsageHub.Subscribe(core.WithPrincipalRef(r.Context(), ref), scope, "", query.Encode(), a.Operator.ID, platform.Meta(r.Context()))
	defer unsubscribe()
	flusher, ok := w.(http.Flusher)
	if !ok {
		return platform.Fail(http.StatusInternalServerError, "service_unavailable")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	response := http.NewResponseController(w)
	_ = response.SetWriteDeadline(time.Time{})
	flusher.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		var event core.UsageStreamEvent
		select {
		case <-r.Context().Done():
			return nil
		case <-heartbeat.C:
			event = core.UsageStreamEvent{Type: "heartbeat", ServerTime: time.Now().UTC().Format(time.RFC3339Nano)}
		case payload := <-ch:
			if json.Unmarshal(payload, &event) != nil {
				continue
			}
			if len(event.Snapshot) > 0 && string(event.Snapshot) != "null" {
				var next UsageSummary
				if json.Unmarshal(event.Snapshot, &next) == nil {
					if previous != nil && next.Start == previous.Start && next.End == previous.End {
						if cursor == event.Cursor {
							event.Type = "heartbeat"
						} else {
							event.Type, event.Base, event.Delta = "delta", cursor, usageChanges(previous, &next)
						}
						event.Snapshot = nil
					}
					nextCopy := next
					previous, cursor = &nextCopy, event.Cursor
				}
			}
		}
		payload, err := json.Marshal(event)
		if err != nil {
			return err
		}
		_ = response.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, payload); err != nil {
			return nil
		}
		flusher.Flush()
		_ = response.SetWriteDeadline(time.Time{})
		if event.Reason == "not_allowed" {
			return nil
		}
	}
}

func usageChanges(previous, next *UsageSummary) map[string]json.RawMessage {
	before, after := usageFields(previous), usageFields(next)
	changes := make(map[string]json.RawMessage)
	for key, value := range after {
		if !bytes.Equal(before[key], value) {
			changes[key] = value
		}
	}
	return changes
}

func usageFields(summary *UsageSummary) map[string]json.RawMessage {
	payload, _ := json.Marshal(summary)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(payload, &fields)
	return fields
}
