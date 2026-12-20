package pool

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

type fakeStreamRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeStreamRows) Columns() ([]string, error)            { return r.cols, nil }
func (r *fakeStreamRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeStreamRows) NextResultSet() bool                     { return false }
func (r *fakeStreamRows) Close() error                            { return nil }
func (r *fakeStreamRows) Err() error                              { return nil }
func (r *fakeStreamRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeStreamRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		switch dst := dest[i].(type) {
		case *int64:
			*dst = row[i].(int64)
		case *int:
			*dst = int(row[i].(int64))
		case *string:
			*dst = row[i].(string)
		case *sql.NullInt64:
			*dst = sql.NullInt64{Int64: row[i].(int64), Valid: true}
		case *sql.NullString:
			*dst = sql.NullString{String: row[i].(string), Valid: true}
		default:
			return errors.New("unsupported scan dest")
		}
	}
	return nil
}

type fakeStandalonePoolDriver struct {
	siteID  int64
	siteKey string
}

func (d *fakeStandalonePoolDriver) Close() error                       { return nil }
func (d *fakeStandalonePoolDriver) Dialect() string                    { return dialect.Postgres }
func (d *fakeStandalonePoolDriver) Tx(context.Context) (dialect.Tx, error) { return nil, errors.New("no tx") }
func (d *fakeStandalonePoolDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeStandalonePoolDriver) Query(_ context.Context, query string, args, v any) error {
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
			*out = entsql.Rows{ColumnScanner: &fakeStreamRows{cols: []string{site.FieldID}, data: rows}}
			return nil
		}
		if strings.Contains(query, `"site_key"`) {
			*out = entsql.Rows{ColumnScanner: &fakeStreamRows{
				cols: []string{site.FieldID, site.FieldSiteKey},
				data: [][]any{{d.siteID, d.siteKey}},
			}}
			return nil
		}
		*out = entsql.Rows{ColumnScanner: &fakeStreamRows{
			cols: []string{site.FieldID},
			data: [][]any{{d.siteID}},
		}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeStreamRows{cols: []string{"id"}, data: nil}}
	return nil
}

func readPoolSSEEvent(t *testing.T, scanner *bufio.Scanner) (string, string) {
	t.Helper()
	var ev, data string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if ev != "" || data != "" {
				return ev, data
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "event: "); ok {
			ev = rest
		} else if rest, ok := strings.CutPrefix(line, "data: "); ok {
			data = rest
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read pool SSE: %v", err)
	}
	t.Fatal("pool SSE ended unexpectedly")
	return "", ""
}

func TestStandaloneAccountsStreamSnapshotAndRevocation(t *testing.T) {
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer officialSrv.Close()

	oc, err := official.NewClient(officialSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := standalone.NewSessionManager(nil, platform.NewSecretBox("pool-standalone-secret-32-bytes!"), oc)
	drv := &fakeStandalonePoolDriver{siteID: 1, siteKey: "site-local"}
	s := &core.Server{
		Role:               core.DeployRoleStandalone,
		Origin:             "https://site.example.test",
		OfficialClient:     oc,
		StandaloneSessions: mgr,
		Database:           ent.NewClient(ent.Driver(drv)),
	}
	s.SetStandaloneSiteKey("site-local")
	s.AccountHub = core.NewOpsStreamHub(BuildAccountActivitySnapshot(s))
	s.AccountHub.Interval = 25 * time.Millisecond

	cookie, sess, err := mgr.Create(context.Background(), time.Now(), standalone.Identity{
		UserID: 1,
		Role:   standalone.RoleAdmin,
		Email:  "admin@site.test",
	}, standalone.Tokens{Access: "at-admin"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Verify standalone and center share keys differ for same ID=1 and query.
	centerRef := core.CenterPrincipalRef(1)
	standaloneRef := core.StandalonePrincipalRef(sess)
	if core.PrincipalScope(centerRef, "accounts|site:site-local|page=1") == core.PrincipalScope(standaloneRef, "accounts|site:site-local|page=1") {
		t.Fatal("account stream scope must separate standalone and center principals")
	}

	// Verify missing or cross-mode PrincipalRef fails closed with 401 sign_in_required.
	build := BuildAccountActivitySnapshot(s)
	_, err = build(context.Background(), "site_key=site-local&page=1")
	assertProblemStatus(t, err, http.StatusUnauthorized, "sign_in_required")
	_, err = build(core.WithPrincipalRef(context.Background(), centerRef), "site_key=site-local&page=1")
	assertProblemStatus(t, err, http.StatusUnauthorized, "sign_in_required")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/admin/accounts/stream?site_key=site-local", nil)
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
	ev, data := readPoolSSEEvent(t, scanner)
	if ev != "snapshot" {
		t.Fatalf("expected first event=snapshot, got %q (%s)", ev, data)
	}
	var snap struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(data), &snap); err != nil || snap.Type != "snapshot" {
		t.Fatalf("unexpected snapshot payload: %s (%v)", data, err)
	}

	// Revoke session: direct builder returns 401 and open SSE emits unavailable/sign_in_required then closes.
	mgr.Revoke(context.Background(), sess)
	_, err = build(core.WithPrincipalRef(context.Background(), standaloneRef), "site_key=site-local&page=1")
	assertProblemStatus(t, err, http.StatusUnauthorized, "sign_in_required")

	ev, data = readPoolSSEEvent(t, scanner)
	if ev != "unavailable" {
		t.Fatalf("expected unavailable event after revoke, got %q (%s)", ev, data)
	}
	var errPayload struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(data), &errPayload); err != nil || errPayload.Reason != "sign_in_required" {
		t.Fatalf("expected reason=sign_in_required after revoke, got %s (%v)", data, err)
	}
	if scanner.Scan() {
		t.Fatalf("expected account stream to close after unavailable/sign_in_required, got %q", scanner.Text())
	}

	reopenReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/admin/accounts/stream?site_key=site-local", nil)
	reopenReq.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: cookie})
	reopenResp, err := ts.Client().Do(reopenReq)
	if err != nil {
		t.Fatal(err)
	}
	reopenResp.Body.Close()
	if reopenResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on revoked reopen, got %d", reopenResp.StatusCode)
	}
}
