package core

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
)

func TestStreamHubUnavailableReasons(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		want   string
		closed bool
	}{
		{name: "401 sign_in_required", err: platform.Fail(http.StatusUnauthorized, "sign_in_required"), want: "sign_in_required", closed: true},
		{name: "403 not_allowed", err: platform.Fail(http.StatusForbidden, "not_allowed"), want: "not_allowed", closed: true},
		{name: "503 upstream_error", err: platform.Fail(http.StatusServiceUnavailable, "service_unavailable"), want: "upstream_error", closed: false},
	}

	for _, tc := range cases {
		t.Run("usage/"+tc.name, func(t *testing.T) {
			hub := NewUsageStreamHub(func(context.Context, string) ([]byte, error) {
				return nil, tc.err
			})
			hub.Interval = 20 * time.Millisecond
			ch, unsub := hub.Subscribe(context.Background(), "scope-"+tc.name, "period=today", platform.CallMeta{Trace: "t1", Span: "s1"})
			defer unsub()
			select {
			case raw := <-ch:
				var ev UsageStreamEvent
				if err := json.Unmarshal(raw, &ev); err != nil {
					t.Fatalf("unmarshal event: %v", err)
				}
				if ev.Type != "unavailable" || ev.Reason != tc.want {
					t.Fatalf("got type=%q reason=%q, want unavailable/%q", ev.Type, ev.Reason, tc.want)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for usage unavailable event")
			}
		})

		t.Run("ops/"+tc.name, func(t *testing.T) {
			hub := NewOpsStreamHub(func(context.Context, string) ([]byte, error) {
				return nil, tc.err
			})
			hub.Interval = 20 * time.Millisecond
			mux := http.NewServeMux()
			mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
				_ = ServeSnapshotStream(w, r, hub, "ops-"+tc.name, "time_range=1h")
			})
			ts := httptest.NewServer(mux)
			defer ts.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/stream", nil)
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			scanner := bufio.NewScanner(resp.Body)
			var evName, data string
			for scanner.Scan() {
				line := scanner.Text()
				if line == "" {
					if evName != "" || data != "" {
						break
					}
					continue
				}
				if rest, ok := strings.CutPrefix(line, "event: "); ok {
					evName = rest
				} else if rest, ok := strings.CutPrefix(line, "data: "); ok {
					data = rest
				}
			}
			var ev OpsStreamEvent
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				t.Fatalf("unmarshal ops event %q: %v", data, err)
			}
			if evName != "unavailable" || ev.Type != "unavailable" || ev.Reason != tc.want {
				t.Fatalf("got event=%q type=%q reason=%q, want unavailable/%q", evName, ev.Type, ev.Reason, tc.want)
			}
			if tc.closed {
				if scanner.Scan() {
					t.Fatalf("expected SSE stream to close after %s, got %q", tc.want, scanner.Text())
				}
			}
		})
	}
}
