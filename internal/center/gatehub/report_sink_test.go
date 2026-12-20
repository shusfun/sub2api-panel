package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

type spyReportSink struct {
	mu      sync.Mutex
	reports []fleetproto.Report
	siteKey string
	devID   string
	err     error
}

func (s *spyReportSink) HandleReport(_ context.Context, siteKey, deviceID string, report fleetproto.Report) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.siteKey = siteKey
	s.devID = deviceID
	s.reports = append(s.reports, report)
	return nil
}

func pairAndAuth(t *testing.T, hub *Hub, srv *httptest.Server) (fleetproto.PairResult, string) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	token, err := hub.CreatePairToken(context.Background(), "SiteReport", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     token,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()

	resp = postJSON(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	resp = postJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	var authRes fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()
	return pr, authRes.Token
}

func TestHeartbeatReportSinkValidationAndMetrics(t *testing.T) {
	// 1. Default noopReportSink counts received & dropped.
	hubNoop, _, clock, srvNoop := newTestHub(t)
	_, tokNoop := pairAndAuth(t, hubNoop, srvNoop)
	rep := &fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   clock.Now(),
		UsageBuckets: []fleetproto.UsageAccountHourBucket{
			{HourStart: clock.Now().Truncate(time.Hour), GroupID: 1, AccountID: 2, Model: "gpt-5", Requests: 2},
		},
	}
	full := fleetproto.Heartbeat{
		Protocol: fleetproto.HeartbeatProtocol,
		Full:     true,
		Version:  "1.0.0",
		Arch:     "amd64",
		Report:   rep,
	}
	d, _ := fleetproto.HeartbeatDigest(full)
	full.Digest = d

	resp := postJSON(t, srvNoop.URL+"/api/v1/gate/heartbeat", tokNoop, full)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with default sink, got %d", resp.StatusCode)
	}
	m := hubNoop.ReportMetrics()
	if m.Received != 1 || m.Dropped != 1 || m.Errors != 0 {
		t.Fatalf("unexpected default sink metrics: %+v", m)
	}

	// 2. Custom ReportSink receives valid reports, rejects bad reports, skips NeedFull, propagates errors.
	sink := &spyReportSink{}
	clock2 := &testClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	hub, err := NewHub(Options{
		Store:         newMemStore(),
		KV:            newMemKV(clock2.Now),
		ReportSink:    sink,
		LocalPairFile: filepath.Join(t.TempDir(), "local-pair.sha256"),
		Version:       "1.0.0",
		NowFn:         clock2.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	pr, tok := pairAndAuth(t, hub, srv)

	// Delta before full snapshot triggers NeedFull=true and MUST NOT invoke sink.
	delta := fleetproto.Heartbeat{Protocol: fleetproto.HeartbeatProtocol, Digest: d, Full: false, Report: rep}
	resp = postJSON(t, srv.URL+"/api/v1/gate/heartbeat", tok, delta)
	var reply fleetproto.HeartbeatReply
	_ = json.NewDecoder(resp.Body).Decode(&reply)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !reply.NeedFull || len(sink.reports) != 0 {
		t.Fatalf("NeedFull must not deliver report prematurely: status=%d reply=%+v reports=%d", resp.StatusCode, reply, len(sink.reports))
	}

	// Invalid report schema_version rejected with 400.
	bad := full
	bad.Report = &fleetproto.Report{SchemaVersion: 999, GeneratedAt: clock2.Now()}
	resp = postJSON(t, srv.URL+"/api/v1/gate/heartbeat", tok, bad)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid report schema_version, got %d", resp.StatusCode)
	}

	// Valid full heartbeat delivers typed Report.
	resp = postJSON(t, srv.URL+"/api/v1/gate/heartbeat", tok, full)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(sink.reports) != 1 || sink.siteKey != pr.SiteKey || sink.devID != pr.DeviceID {
		t.Fatalf("expected 1 delivered report for site=%s dev=%s, got status=%d count=%d", pr.SiteKey, pr.DeviceID, resp.StatusCode, len(sink.reports))
	}

	// Sink error returns 500 and increments error metric.
	sink.err = errors.New("db down")
	resp = postJSON(t, srv.URL+"/api/v1/gate/heartbeat", tok, delta)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 when ReportSink fails, got %d", resp.StatusCode)
	}
	if m2 := hub.ReportMetrics(); m2.Received != 2 || m2.Errors != 1 {
		t.Fatalf("unexpected custom sink metrics: %+v", m2)
	}
}
