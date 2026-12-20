package observe

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

type fakeStandaloneObsDriver struct {
	siteID  int64
	siteKey string
}

func (d *fakeStandaloneObsDriver) Close() error                       { return nil }
func (d *fakeStandaloneObsDriver) Dialect() string                    { return dialect.Postgres }
func (d *fakeStandaloneObsDriver) Tx(context.Context) (dialect.Tx, error) { return nil, errors.New("no tx") }
func (d *fakeStandaloneObsDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeStandaloneObsDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if strings.Contains(query, `"sites"`) {
		if strings.Contains(query, `"site_key" =`) {
			argSlice, _ := args.([]any)
			var rows [][]any
			if len(argSlice) > 0 && argSlice[0] == d.siteKey {
				rows = append(rows, []any{d.siteID})
			}
			*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{site.FieldID}, data: rows}}
			return nil
		}
		if strings.Contains(query, `"site_key"`) {
			*out = entsql.Rows{ColumnScanner: &fakeObsRows{
				cols: []string{site.FieldID, site.FieldSiteKey},
				data: [][]any{{d.siteID, d.siteKey}},
			}}
			return nil
		}
		*out = entsql.Rows{ColumnScanner: &fakeObsRows{
			cols: []string{site.FieldID},
			data: [][]any{{d.siteID}},
		}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{"id"}, data: nil}}
	return nil
}

type sseEvent struct {
	Event string
	Data  string
}

func readNextSSEEvent(t *testing.T, scanner *bufio.Scanner) sseEvent {
	t.Helper()
	var ev sseEvent
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if ev.Event != "" || ev.Data != "" {
				return ev
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "event: "); ok {
			ev.Event = rest
		} else if rest, ok := strings.CutPrefix(line, "data: "); ok {
			ev.Data = rest
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read SSE event: %v", err)
	}
	t.Fatal("SSE stream ended before expected event")
	return ev
}

func newStandaloneObserveServer(t *testing.T) (*core.Server, *standalone.SessionManager, *httptest.Server, *standalone.Session, string) {
	t.Helper()
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(officialSrv.Close)

	oc, err := official.NewClient(officialSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := standalone.NewSessionManager(nil, platform.NewSecretBox("observe-standalone-secret-32-by!"), oc)
	drv := &fakeStandaloneObsDriver{siteID: 1, siteKey: "site-local"}
	s := &core.Server{
		Role:               core.DeployRoleStandalone,
		Origin:             "https://site.example.test",
		OfficialClient:     oc,
		StandaloneSessions: mgr,
		Database:           ent.NewClient(ent.Driver(drv)),
	}
	s.SetStandaloneSiteKey("site-local")
	s.UsageHub = core.NewUsageStreamHub(BuildUsageStreamSnapshot(s))
	s.UsageHub.Interval = 25 * time.Millisecond
	s.OpsHub = core.NewOpsStreamHub(BuildOpsStreamSnapshot(s))
	s.OpsHub.Interval = 25 * time.Millisecond

	cookie, sess, err := mgr.Create(context.Background(), time.Now(), standalone.Identity{
		UserID:      1,
		Role:        standalone.RoleAdmin,
		Email:       "admin@site.test",
		DisplayName: "Site Admin",
	}, standalone.Tokens{Access: "at-admin"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return s, mgr, ts, sess, cookie
}

func TestStandaloneUsageAndOpsStreamSnapshotAndRevocation(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "usage", path: "/api/admin/usage/stream?period=today&granularity=hour"},
		{name: "ops", path: "/api/admin/ops/stream?time_range=1h"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, mgr, ts, sess, cookie := newStandaloneObserveServer(t)

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: cookie})
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 SSE response, got %d", resp.StatusCode)
			}

			scanner := bufio.NewScanner(resp.Body)
			scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			first := readNextSSEEvent(t, scanner)
			if first.Event != "snapshot" {
				t.Fatalf("expected first SSE event=snapshot, got %+v", first)
			}
			var firstPayload struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal([]byte(first.Data), &firstPayload); err != nil || firstPayload.Type != "snapshot" {
				t.Fatalf("unexpected first snapshot payload: %s (%v)", first.Data, err)
			}

			// Revoke session and verify the open SSE stream emits unavailable/sign_in_required and terminates.
			mgr.Revoke(context.Background(), sess)
			second := readNextSSEEvent(t, scanner)
			if second.Event != "unavailable" {
				t.Fatalf("expected unavailable event after revoke, got %+v", second)
			}
			var errPayload struct {
				Type   string `json:"type"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal([]byte(second.Data), &errPayload); err != nil || errPayload.Reason != "sign_in_required" {
				t.Fatalf("expected reason=sign_in_required after revoke, got %s (%v)", second.Data, err)
			}
			if scanner.Scan() {
				t.Fatalf("expected stream to close after unavailable/sign_in_required, got extra line: %q", scanner.Text())
			}

			// Reopening with the revoked cookie fails immediately with HTTP 401.
			reopenReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+tc.path, nil)
			reopenReq.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: cookie})
			reopenResp, err := ts.Client().Do(reopenReq)
			if err != nil {
				t.Fatal(err)
			}
			reopenResp.Body.Close()
			if reopenResp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("expected 401 on revoked reopen, got %d", reopenResp.StatusCode)
			}
		})
	}
}

func TestStandaloneAndCenterObserveScopeKeysDiffer(t *testing.T) {
	s, _, _, sess, _ := newStandaloneObserveServer(t)
	q := url.Values{"period": {"today"}, "granularity": {"hour"}, "user_id": {"all"}}
	centerRef := core.CenterPrincipalRef(1)
	standaloneRef := core.StandalonePrincipalRef(sess)

	centerUsageScope := DashboardScopeForPrincipal(s, centerRef, q, true)
	standaloneUsageScope := DashboardScopeForPrincipal(s, standaloneRef, q, true)
	if centerUsageScope == standaloneUsageScope {
		t.Fatalf("usage stream scope must separate standalone and center: %s", centerUsageScope)
	}

	opsQuery := url.Values{"time_range": {"1h"}}
	if core.PrincipalScope(centerRef, "ops|"+opsQuery.Encode()) == core.PrincipalScope(standaloneRef, "ops|"+opsQuery.Encode()) {
		t.Fatal("ops stream scope must separate standalone and center")
	}
}
