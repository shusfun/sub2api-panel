package gate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

type stubTwoPhaseCollector struct {
	mu          sync.Mutex
	report      fleetproto.Report
	token       uint64
	hasPending  bool
	committed   int
	aborted     int
	prepareCall int
}

func (s *stubTwoPhaseCollector) Prepare(_ context.Context) (fleetproto.Report, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prepareCall++
	if !s.hasPending {
		return fleetproto.Report{}, 0, nil
	}
	return s.report, s.token, nil
}

func (s *stubTwoPhaseCollector) Commit(tok uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok != s.token || !s.hasPending {
		return errors.New("bad token")
	}
	s.committed++
	s.hasPending = false
	return nil
}

func (s *stubTwoPhaseCollector) Abort(tok uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok == s.token {
		s.aborted++
	}
}

func TestHeartbeatTwoPhaseReportCommitAndRetry(t *testing.T) {
	cmdPub, _, _ := ed25519.GenerateKey(rand.Reader)
	var step atomic.Int32
	var receivedReports atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/gate/challenge":
			_ = json.NewEncoder(w).Encode(fleetproto.ChallengeResponse{Challenge: "chal-rep", ExpiresIn: 60})
		case "/api/v1/gate/auth":
			_ = json.NewEncoder(w).Encode(fleetproto.AuthResponse{Token: "tok-rep", ExpiresIn: 900})
		case "/api/v1/gate/heartbeat":
			var hb fleetproto.Heartbeat
			if err := json.NewDecoder(r.Body).Decode(&hb); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if hb.Report != nil {
				receivedReports.Add(1)
			}
			cur := step.Add(1)
			switch cur {
			case 1:
				// First attempt: center fails 500 -> Gate must NOT commit.
				w.WriteHeader(http.StatusInternalServerError)
				return
			case 2:
				// Second attempt: center demands full -> Gate must NOT commit.
				_ = json.NewEncoder(w).Encode(fleetproto.HeartbeatReply{
					Protocol: fleetproto.HeartbeatProtocol,
					NeedFull: true,
				})
				return
			default:
				// Third attempt: center confirms digest -> Gate commits once.
				_ = json.NewEncoder(w).Encode(fleetproto.HeartbeatReply{
					Protocol: fleetproto.HeartbeatProtocol,
					Digest:   hb.Digest,
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	agent := testPairAndAgent(t, srv, cmdPub, "cmd-test")
	now := time.Now().UTC()
	col := &stubTwoPhaseCollector{
		hasPending: true,
		token:      42,
		report: fleetproto.Report{
			SchemaVersion: fleetproto.ReportSchemaVersion,
			GeneratedAt:   now,
			UsageBuckets: []fleetproto.UsageAccountHourBucket{
				{HourStart: now.Truncate(time.Hour), GroupID: 1, AccountID: 2, Model: "m", Requests: 1},
			},
		},
	}
	agent.Collector = col

	// Attempt 1: 500 error -> not committed.
	if err := agent.HeartbeatOnce(context.Background()); err == nil {
		t.Fatal("expected error on 500 heartbeat")
	}
	if col.committed != 0 {
		t.Fatalf("must not commit on 500, got committed=%d", col.committed)
	}

	// Attempt 2: NeedFull=true -> not committed.
	if err := agent.HeartbeatOnce(context.Background()); err != nil {
		t.Fatalf("unexpected error on NeedFull reply: %v", err)
	}
	if col.committed != 0 {
		t.Fatalf("must not commit on NeedFull reply, got committed=%d", col.committed)
	}

	// Attempt 3: ACKed -> committed once.
	if err := agent.HeartbeatOnce(context.Background()); err != nil {
		t.Fatalf("unexpected error on ACKed heartbeat: %v", err)
	}
	if col.committed != 1 {
		t.Fatalf("expected committed=1, got %d", col.committed)
	}
	if receivedReports.Load() != 3 {
		t.Fatalf("expected report retried on all 3 heartbeats, got %d", receivedReports.Load())
	}

	// Attempt 4: no pending changes -> no report sent.
	if err := agent.HeartbeatOnce(context.Background()); err != nil {
		t.Fatalf("unexpected error on idle heartbeat: %v", err)
	}
	if receivedReports.Load() != 3 {
		t.Fatalf("idle heartbeat must not resend committed report, got %d", receivedReports.Load())
	}
}

func TestLocalConfigSecretRedactionAndPermissions(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "admin.key")
	secretVal := "adm_super_secret_value_123456"
	if err := os.WriteFile(keyPath, []byte(secretVal+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	env := map[string]string{
		envSiteAdminKeyFile:    keyPath,
		envSiteOfficialPort:    "9090",
		envOfficialDatabaseURL: "postgres://ro:pw@127.0.0.1:5432/sub2api?sslmode=disable",
	}
	lc, err := loadLocalConfig(Config{}, func(k string) string { return env[k] }, false)
	if err != nil {
		t.Fatalf("loadLocalConfig failed: %v", err)
	}
	if lc.SiteOfficialURL != "http://127.0.0.1:9090" {
		t.Fatalf("unexpected official URL: %s", lc.SiteOfficialURL)
	}
	if lc.AdminKey.Reveal() != secretVal {
		t.Fatal("expected revealed admin key to match file")
	}
	if strings.Contains(lc.AdminKey.String(), secretVal) ||
		strings.Contains(fmt.Sprintf("%#v", lc.AdminKey), secretVal) {
		t.Fatal("SecretString leaked value in String/GoString")
	}
	rawJSON, _ := json.Marshal(lc.AdminKey)
	if strings.Contains(string(rawJSON), secretVal) {
		t.Fatal("SecretString leaked value in JSON")
	}
	if got := RedactSecret("upstream failed key="+secretVal, secretVal); strings.Contains(got, secretVal) {
		t.Fatalf("RedactSecret failed: %s", got)
	}

	// Permission guard accepts 0600/0400 and rejects 0644/0666 when enforced.
	if err := checkSecretFileMode(0o600, true); err != nil {
		t.Fatalf("expected 0600 accepted: %v", err)
	}
	if err := checkSecretFileMode(0o400, true); err != nil {
		t.Fatalf("expected 0400 accepted: %v", err)
	}
	if err := checkSecretFileMode(0o644, true); !errors.Is(err, ErrInsecureKeyFileMode) {
		t.Fatalf("expected 0644 rejected with ErrInsecureKeyFileMode, got %v", err)
	}

	// Non-loopback official URL rejected.
	if _, err := ValidateLocalOfficialURL("https://remote.example.com"); !errors.Is(err, ErrInvalidOfficialURL) {
		t.Fatalf("expected non-loopback rejected, got %v", err)
	}
}

func TestWorkerPropagatesStructuredCommandError(t *testing.T) {
	cmdPub, cmdPriv, _ := ed25519.GenerateKey(rand.Reader)
	var got fleetproto.CommandResultRequest
	done := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/gate/challenge":
			_ = json.NewEncoder(w).Encode(fleetproto.ChallengeResponse{Challenge: "chal-err", ExpiresIn: 60})
		case "/api/v1/gate/auth":
			_ = json.NewEncoder(w).Encode(fleetproto.AuthResponse{Token: "tok-err", ExpiresIn: 900})
		case "/api/v1/gate/commands/cmd_struct_err_01/renew",
			"/api/v1/gate/commands/cmd_struct_err_01/progress":
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		case "/api/v1/gate/commands/cmd_struct_err_01/result":
			_ = json.NewDecoder(r.Body).Decode(&got)
			close(done)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	agent := testPairAndAgent(t, srv, cmdPub, "cmd-test")
	agent.RegisterExecutor(fleetproto.CommandExitProbe, func(context.Context, fleetproto.CommandEnvelope) (json.RawMessage, error) {
		return nil, &fleetproto.CommandError{Code: "rate_limited", Message: "retry later", Retryable: true}
	})
	now := time.Now().UTC()
	env := fleetproto.CommandEnvelope{
		CommandID:  "cmd_struct_err_01",
		OpID:       "op-struct-err-001",
		DeviceID:   agent.DeviceID(),
		SiteKey:    agent.SiteKey(),
		Kind:       fleetproto.CommandExitProbe,
		Version:    1,
		Payload:    json.RawMessage(`{}`),
		IssuedAt:   now.Add(-time.Minute).Unix(),
		ExpiresAt:  now.Add(5 * time.Minute).Unix(),
		Attempt:    1,
		LeaseToken: "lease-token-0123456789abcdef",
		LeaseUntil: now.Add(time.Minute).Unix(),
	}
	_ = fleetproto.SignCommand(&env, cmdPriv, "cmd-test")

	agent.executeCommand(context.Background(), env)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for result")
	}
	if got.OK || got.Error == nil || got.Error.Code != "rate_limited" || !got.Error.Retryable {
		t.Fatalf("structured CommandError not preserved: %+v", got.Error)
	}
}
