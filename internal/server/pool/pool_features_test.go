package pool

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
)

func upstreamEnvelope(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
}

type fakeRows struct {
	cols []string
	data [][]any
	idx  int
}

func (f *fakeRows) Close() error                       { return nil }
func (f *fakeRows) ColumnTypes() ([]*stdsql.ColumnType, error) { return nil, nil }
func (f *fakeRows) Columns() ([]string, error)         { return f.cols, nil }
func (f *fakeRows) Err() error                         { return nil }
func (f *fakeRows) NextResultSet() bool                { return false }
func (f *fakeRows) Next() bool {
	if f.idx >= len(f.data) {
		return false
	}
	f.idx++
	return true
}

func (f *fakeRows) Scan(dest ...any) error {
	row := f.data[f.idx-1]
	for i := range dest {
		val := row[i]
		if scanner, ok := dest[i].(stdsql.Scanner); ok {
			if err := scanner.Scan(val); err != nil {
				return err
			}
			continue
		}
		if val == nil {
			continue
		}
		dv := reflect.ValueOf(dest[i])
		if dv.Kind() != reflect.Ptr {
			continue
		}
		target := dv.Elem()
		rv := reflect.ValueOf(val)
		if target.Kind() == reflect.Ptr {
			ptr := reflect.New(target.Type().Elem())
			if rv.Type().AssignableTo(target.Type().Elem()) {
				ptr.Elem().Set(rv)
			} else if rv.Type().ConvertibleTo(target.Type().Elem()) {
				ptr.Elem().Set(rv.Convert(target.Type().Elem()))
			}
			target.Set(ptr)
			continue
		}
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else if rv.Type().ConvertibleTo(target.Type()) {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeEntDriver struct {
	queryFn func(query string, args any) (cols []string, rows [][]any, err error)
}

func (d *fakeEntDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeEntDriver) Tx(context.Context) (dialect.Tx, error)     { return nil, errors.New("no tx") }
func (d *fakeEntDriver) Close() error                               { return nil }
func (d *fakeEntDriver) Dialect() string                            { return dialect.Postgres }
func (d *fakeEntDriver) Query(_ context.Context, query string, args, v any) error {
	cols, rows, err := d.queryFn(query, args)
	if err != nil {
		return err
	}
	if out, ok := v.(*entsql.Rows); ok {
		*out = entsql.Rows{ColumnScanner: &fakeRows{cols: cols, data: rows}}
	}
	return nil
}

func TestAdminGroupStatsComputesRealKeysAndUsageWithoutMockEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/groups/8/stats":
			t.Fatalf("must not call deprecated mock /admin/groups/8/stats")
		case "/api/v1/admin/groups/8/api-keys":
			q := r.URL.Query()
			if q.Get("page_size") == "1" {
				upstreamEnvelope(w, map[string]any{
					"items": []map[string]any{{"id": 1, "status": "active"}},
					"total": 3, "pages": 3,
				})
				return
			}
			upstreamEnvelope(w, map[string]any{
				"items": []map[string]any{
					{"id": 1, "status": "active"},
					{"id": 2, "status": "inactive"},
					{"id": 3, "status": "active"},
				},
				"total": 3, "pages": 1,
			})
		case "/api/v1/admin/groups/usage-summary":
			upstreamEnvelope(w, []map[string]any{{"group_id": 8, "today_cost": 2.5, "total_cost": 88.4}})
		case "/api/v1/admin/usage":
			upstreamEnvelope(w, map[string]any{"items": []any{}, "total": 456, "pages": 456})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/groups/8/stats", nil)
	req.SetPathValue("id", "8")
	rec := httptest.NewRecorder()
	if err := h.adminGroupStats(rec, req, core.SessionAuth{Tokens: platform.Credentials{Access: "tok"}}); err != nil {
		t.Fatalf("adminGroupStats error: %v", err)
	}
	var got adminGroupStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TotalKeys != 3 || got.ActiveKeys != 2 || got.TotalRequests != 456 || got.TotalCost != 88.4 {
		t.Fatalf("unexpected stats: %+v", got)
	}
}

func TestAdminGroupStatsUsesOfficialDBWhenAvailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/groups/8/api-keys":
			upstreamEnvelope(w, map[string]any{
				"items": []map[string]any{{"id": 1, "status": "inactive"}},
				"total": 1, "pages": 1,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	offDB := officialent.NewClient(officialent.Driver(&fakeEntDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			if strings.Contains(query, "usage_logs") {
				return []string{"requests", "cost"}, [][]any{{int64(321), 19.75}}, nil
			}
			return nil, nil, nil
		},
	}))

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL), OfficialDB: offDB}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/groups/8/stats", nil)
	req.SetPathValue("id", "8")
	rec := httptest.NewRecorder()
	if err := h.adminGroupStats(rec, req, core.SessionAuth{Tokens: platform.Credentials{Access: "tok"}}); err != nil {
		t.Fatalf("adminGroupStats error: %v", err)
	}
	var got adminGroupStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TotalKeys != 1 || got.ActiveKeys != 0 || got.TotalRequests != 321 || got.TotalCost != 19.75 {
		t.Fatalf("unexpected official db stats: %+v", got)
	}
}

func TestEnrichAdminGroupsHealthFallbackToPatrolAndOfficialDB(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/groups/capacity-summary":
			upstreamEnvelope(w, []any{})
		case "/api/v1/admin/groups/usage-summary":
			upstreamEnvelope(w, []any{})
		case "/api/v1/channel-monitor-v2/matrix":
			s := 97.0
			upstreamEnvelope(w, map[string]any{
				"items": []any{
					map[string]any{"group_id": 1, "health": map[string]any{"overall": "healthy", "score": s}},
					map[string]any{"group_id": 2, "health": map[string]any{"overall": "unavailable", "score": nil}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	now := time.Now().UTC()
	panelDB := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			if strings.Contains(query, "patrol_runs") {
				return []string{"id", "policy_id", "group_id", "group_name", "account_id", "account_name", "trigger", "verdict", "engine", "model", "effort", "active_users", "window_requests", "duration_ms", "ttft_ms", "input_tokens", "output_tokens", "reasoning_tokens", "cached_tokens", "estimated_micros", "confidence", "predicted_model", "summary", "reply_excerpt", "created_at"},
					[][]any{
						{1, nil, int64(2), "G2", int64(0), "", "scheduled", "ok", "lmfpd", "m", "", 0, int64(0), int64(100), int64(50), int64(1), int64(1), int64(0), int64(0), int64(0), nil, "", "", "", now},
						{2, nil, int64(2), "G2", int64(0), "", "scheduled", "degraded", "lmfpd", "m", "", 0, int64(0), int64(100), int64(50), int64(1), int64(1), int64(0), int64(0), int64(0), nil, "", "", "", now},
						{3, nil, int64(3), "G3", int64(0), "", "scheduled", "failed", "lmfpd", "m", "", 0, int64(0), int64(100), int64(50), int64(1), int64(1), int64(0), int64(0), int64(0), nil, "", "", "", now},
					}, nil
			}
			return nil, nil, nil
		},
	}))
	offDB := officialent.NewClient(officialent.Driver(&fakeEntDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			if strings.Contains(query, "usage_logs") {
				return []string{"group_id", "account_id", "count"}, [][]any{{int64(2), int64(55), int64(90)}}, nil
			}
			if strings.Contains(query, "ops_error_logs") {
				return []string{"account_id", "count"}, [][]any{{int64(55), int64(10)}}, nil
			}
			return nil, nil, nil
		},
	}))

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL), Database: panelDB, OfficialDB: offDB}}
	items := []adminGroupView{
		{ID: 1, Name: "G1", Health: "unavailable"},
		{ID: 2, Name: "G2", Health: "unavailable"},
		{ID: 3, Name: "G3", Health: "unavailable"},
	}
	got := h.enrichAdminGroups(httptest.NewRequest(http.MethodGet, "/api/admin/groups", nil), "tok", items)
	if got[0].Health != "healthy" || got[0].HealthScore == nil || *got[0].HealthScore != 97 {
		t.Fatalf("group 1 should keep monitor-v2 score: %+v", got[0])
	}
	// Group 2: OfficialDB = 90/100 = 90.0; PatrolRun = (100+60)/2 = 80.0; 0.7*90 + 0.3*80 = 87.0 -> warning
	if got[1].Health != "warning" || got[1].HealthScore == nil || *got[1].HealthScore != 87 {
		t.Fatalf("group 2 expected warning/87, got: %+v", got[1])
	}
	// Group 3: PatrolRun failed = 0 -> critical
	if got[2].Health != "critical" || got[2].HealthScore == nil || *got[2].HealthScore != 0 {
		t.Fatalf("group 3 expected critical/0, got: %+v", got[2])
	}
}

func TestAccountModelsDriftDetection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/accounts/5":
			upstreamEnvelope(w, map[string]any{
				"id": 5, "name": "Acc-5", "platform": "anthropic", "type": "apikey", "status": "active", "schedulable": true,
				"credentials": map[string]any{
					"model_mapping": map[string]string{
						"claude-sonnet-4-5": "claude-sonnet-4-5-20250929",
						"claude-legacy":     "claude-3-opus-retired",
					},
				},
				"extra": map[string]any{
					"model_allowlist": []string{"claude-sonnet-4-5", "gpt-retired"},
				},
			})
		case "/api/v1/admin/accounts/5/models":
			upstreamEnvelope(w, []map[string]any{
				{"id": "claude-sonnet-4-5-20250929", "display_name": "Claude Sonnet 4.5"},
				{"id": "claude-opus-4-6", "display_name": "Claude Opus 4.6"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/accounts/5/models/drift", nil)
	req.SetPathValue("id", "5")
	rec := httptest.NewRecorder()
	if err := h.adminAccountModelsDrift(rec, req, core.SessionAuth{Tokens: platform.Credentials{Access: "tok"}}); err != nil {
		t.Fatalf("drift error: %v", err)
	}
	var got AccountModelDriftView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UpstreamCount != 2 || got.MappedCount != 3 || got.MatchedCount != 1 {
		t.Fatalf("unexpected drift counts: %+v", got)
	}
	if !reflect.DeepEqual(got.MissingUpstream, []string{"claude-3-opus-retired", "gpt-retired"}) {
		t.Fatalf("unexpected missing_upstream: %v", got.MissingUpstream)
	}
	if !reflect.DeepEqual(got.NewUpstream, []string{"claude-opus-4-6"}) {
		t.Fatalf("unexpected new_upstream: %v", got.NewUpstream)
	}
	if got.CheckedAt == "" {
		t.Fatal("expected checked_at to be set")
	}
}

func TestModelPlazaAdminFallbackToPublicAndAdminCatalog(t *testing.T) {
	t.Run("falls back to unauthenticated model-plaza", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/model-plaza" {
				if r.Header.Get("Authorization") != "" {
					upstreamEnvelope(w, map[string]any{"description": "", "groups": []any{}})
					return
				}
				upstreamEnvelope(w, map[string]any{
					"description": "公开价目",
					"groups": []any{
						map[string]any{"id": 8, "name": "Public-G8", "platform": "openai", "subscription_type": "standard", "rate_multiplier": 1.0, "models": []any{}},
					},
				})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
		rec := httptest.NewRecorder()
		err := h.modelPlaza(rec, httptest.NewRequest(http.MethodGet, "/api/model-plaza", nil), core.SessionAuth{
			User:   platform.Identity{ID: 1, Role: "admin"},
			Tokens: platform.Credentials{Access: "admin-tok"},
		})
		if err != nil {
			t.Fatalf("modelPlaza error: %v", err)
		}
		var got modelPlazaResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Groups) != 1 || got.Groups[0].ID != 8 || got.Description != "公开价目" {
			t.Fatalf("unexpected model-plaza fallback: %+v", got)
		}
	})

	t.Run("falls back to admin groups and channels when public requires auth", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/model-plaza":
				if r.Header.Get("Authorization") == "" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				upstreamEnvelope(w, map[string]any{"description": "管理员视图", "groups": []any{}})
			case "/api/v1/admin/groups/all":
				upstreamEnvelope(w, []any{
					map[string]any{"id": 8, "name": "Public-Active", "platform": "openai", "status": "active", "is_exclusive": false, "rate_multiplier": 1.0, "sort_order": 1},
					map[string]any{"id": 9, "name": "Private-Skip", "platform": "openai", "status": "active", "is_exclusive": true, "rate_multiplier": 1.0, "sort_order": 2},
					map[string]any{"id": 10, "name": "Inactive-Skip", "platform": "openai", "status": "inactive", "is_exclusive": false, "rate_multiplier": 1.0, "sort_order": 3},
				})
			case "/api/v1/admin/channels":
				upstreamEnvelope(w, map[string]any{
					"items": []any{
						map[string]any{
							"id": 1, "name": "Ch1", "status": "active", "group_ids": []int64{8},
							"model_pricing": []any{
								map[string]any{"platform": "openai", "models": []string{"gpt-5.2"}, "billing_mode": "token", "input_price": 0.000002},
							},
						},
					},
					"pages": 1, "total": 1,
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
		rec := httptest.NewRecorder()
		err := h.modelPlaza(rec, httptest.NewRequest(http.MethodGet, "/api/model-plaza", nil), core.SessionAuth{
			User:   platform.Identity{ID: 1, Role: "admin"},
			Tokens: platform.Credentials{Access: "admin-tok"},
		})
		if err != nil {
			t.Fatalf("modelPlaza error: %v", err)
		}
		var got modelPlazaResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Groups) != 1 || got.Groups[0].ID != 8 || len(got.Groups[0].Models) != 1 || got.Groups[0].Models[0].Name != "gpt-5.2" {
			t.Fatalf("unexpected admin catalog fallback: %+v", got)
		}
	})
}

func TestProxyInputRejectsWhitespaceHostAndDirtyValues(t *testing.T) {
	negWarn := -1
	cases := []struct {
		name   string
		input  proxyInput
		create bool
		want   bool
	}{
		{name: "valid create", input: proxyInput{Name: "JP-01", Protocol: "socks5", Host: "127.0.0.1", Port: 1080}, create: true, want: true},
		{name: "create port zero", input: proxyInput{Name: "JP-01", Protocol: "socks5", Host: "127.0.0.1", Port: 0}, create: true, want: false},
		{name: "create whitespace name", input: proxyInput{Name: "   ", Protocol: "http", Host: "127.0.0.1", Port: 8080}, create: true, want: false},
		{name: "create whitespace host", input: proxyInput{Name: "JP-01", Protocol: "http", Host: "   ", Port: 8080}, create: true, want: false},
		{name: "update whitespace host", input: proxyInput{Host: "   "}, create: false, want: false},
		{name: "update whitespace name", input: proxyInput{Name: "   "}, create: false, want: false},
		{name: "update negative warn days", input: proxyInput{ExpiryWarnDays: &negWarn}, create: false, want: false},
		{name: "update port out of range", input: proxyInput{Port: 70000}, create: false, want: false},
		{name: "update partial valid", input: proxyInput{Status: "inactive"}, create: false, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.input.valid(tc.create); got != tc.want {
				t.Fatalf("valid(%v) = %v, want %v", tc.create, got, tc.want)
			}
		})
	}
}
