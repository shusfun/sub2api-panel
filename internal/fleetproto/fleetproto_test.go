package fleetproto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPairRequestValidation(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	valid := PairRequest{
		Token:     strings.Repeat("a", 32),
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		SiteName:  "Alpha",
		Tags:      []string{"prod", "us"},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid pair request: %v", err)
	}
	bad := valid
	bad.Token = "short"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected short token rejected")
	}
	bad = valid
	bad.PublicKey = base64.StdEncoding.EncodeToString([]byte("bad"))
	if err := bad.Validate(); err == nil {
		t.Fatal("expected invalid pubkey rejected")
	}
}

func TestHeartbeatDigestAndValidation(t *testing.T) {
	now := time.Now().UTC()
	hb := Heartbeat{
		Protocol:       HeartbeatProtocol,
		Full:           true,
		Version:        "1.0.0",
		Arch:           "amd64",
		Hostname:       "edge-1",
		CenterURL:      "https://panel.example.com",
		DeployMode:     "docker-compose",
		Sub2APIVersion: "0.2.25",
		Health:         &HealthSnapshot{Status: "healthy", ObservedAt: now, GatewayErrorRatePPM: 100, GatewayLatencyMS: 25},
		Host:           &HostSample{ObservedAt: now, CPUPercentMilli: 12500, MemTotal: 1024, MemUsed: 512},
		Report: &Report{
			SchemaVersion: ReportSchemaVersion,
			GeneratedAt:   now,
			UsageBuckets: []UsageAccountHourBucket{
				{
					HourStart:        now.Truncate(time.Hour),
					GroupID:          1,
					AccountID:        2,
					Model:            "claude-sonnet-4",
					Requests:         3,
					InputTokens:      100,
					OutputTokens:     50,
					TotalCostMicros:  150000,
					ActualCostMicros: 150000,
				},
			},
		},
	}
	d1, err := HeartbeatDigest(hb)
	if err != nil {
		t.Fatal(err)
	}
	// Changing ephemeral timestamps, host sample, and report must NOT alter digest.
	hb2 := hb
	hb2.Health = &HealthSnapshot{Status: "healthy", ObservedAt: now.Add(time.Minute), GatewayErrorRatePPM: 100, GatewayLatencyMS: 25}
	hb2.Host = &HostSample{ObservedAt: now.Add(time.Minute), CPUPercentMilli: 90000}
	hb2.Report = &Report{SchemaVersion: ReportSchemaVersion, GeneratedAt: now.Add(time.Minute), FullSync: true}
	d2, err := HeartbeatDigest(hb2)
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 {
		t.Fatalf("digest changed for ephemeral fields: %s != %s", d1, d2)
	}
	hb.Digest = d1
	if err := ValidateHeartbeat(hb, now); err != nil {
		t.Fatalf("expected valid full heartbeat: %v", err)
	}
	// Invalid report schema version must fail validation.
	badRep := hb
	badRep.Report = &Report{SchemaVersion: 99, GeneratedAt: now}
	if err := ValidateHeartbeat(badRep, now); err == nil {
		t.Fatal("expected invalid report schema_version rejected")
	}
	hb.Version = "1.0.1"
	if err := ValidateHeartbeat(hb, now); err == nil {
		t.Fatal("expected tampered full heartbeat digest mismatch")
	}
	delta := Heartbeat{Protocol: HeartbeatProtocol, Digest: d1, Full: false}
	if err := ValidateHeartbeat(delta, now); err != nil {
		t.Fatalf("expected valid delta heartbeat: %v", err)
	}
	delta.Version = "1.0.0"
	if err := ValidateHeartbeat(delta, now); err == nil {
		t.Fatal("expected delta heartbeat carrying full fields rejected")
	}
}

func TestGzipBoundedDecode(t *testing.T) {
	payload := bytes.Repeat([]byte("sub2api-panel-"), 1000)
	zipped, err := GzipEncode(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(zipped) >= len(payload) {
		t.Fatalf("expected compression to shrink payload")
	}
	got, err := GzipDecode(zipped, int64(len(payload)))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("gzip roundtrip failed: err=%v", err)
	}
	if _, err := GzipDecode(zipped, 64); err == nil {
		t.Fatal("expected oversized gzip payload rejected")
	}
}

func TestValidateCenterURL(t *testing.T) {
	for _, ok := range []string{"https://panel.example.com", "https://panel.example.com:8443", "http://127.0.0.1:28741", "http://localhost:8080", "http://[::1]:8080"} {
		if err := ValidateCenterURL(ok); err != nil {
			t.Errorf("expected %q valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://panel.example.com", "https://user:pass@panel.example.com", "https://panel.example.com/sub", "ftp://panel.example.com"} {
		if err := ValidateCenterURL(bad); err == nil {
			t.Errorf("expected %q rejected", bad)
		}
	}
}

func TestCommandSigningAndValidation(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	env := CommandEnvelope{
		CommandID:  "cmd_0123456789abcdef",
		OpID:       "op-0123456789abcdef",
		DeviceID:   "gate_0123456789ab",
		SiteKey:    "site_0123456789ab",
		Kind:       CommandSiteHealthCheck,
		Version:    1,
		Payload:    json.RawMessage(`{"deep":true}`),
		IssuedAt:   now.Unix(),
		ExpiresAt:  now.Add(5 * time.Minute).Unix(),
		Attempt:    1,
		LeaseToken: strings.Repeat("l", 32),
		LeaseUntil: now.Add(time.Minute).Unix(),
	}
	if err := SignCommand(&env, priv, "cmd-key1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCommandEnvelope(env, now); err != nil {
		t.Fatalf("expected valid command envelope: %v", err)
	}
	if err := VerifyCommandSignature(env, pub); err != nil {
		t.Fatalf("expected valid signature: %v", err)
	}
	// Mutating lease metadata must NOT invalidate center signature.
	env.Attempt = 2
	env.LeaseToken = strings.Repeat("m", 32)
	if err := VerifyCommandSignature(env, pub); err != nil {
		t.Fatalf("lease metadata should not affect command signature: %v", err)
	}
	// Mutating payload MUST fail signature check.
	tampered := env
	tampered.Payload = json.RawMessage(`{"deep":false}`)
	if err := VerifyCommandSignature(tampered, pub); err == nil {
		t.Fatal("expected tampered payload rejected")
	}
	// PostgreSQL jsonb key reordering, whitespace, and unescaped HTML characters
	// must verify cleanly against the center signature.
	pgEnv := CommandEnvelope{
		CommandID:  "cmd_jsonb_roundtrip_1",
		OpID:       "op-jsonb-roundtrip-1",
		DeviceID:   "gate_0123456789ab",
		SiteKey:    "site_0123456789ab",
		Kind:       CommandSiteMutate,
		Version:    1,
		Payload:    json.RawMessage(`{"endpoint_id":"system.settings.update","body":{"site_name":"A & B <test>","id":9007199254740993}}`),
		IssuedAt:   now.Unix(),
		ExpiresAt:  now.Add(5 * time.Minute).Unix(),
		Attempt:    1,
		LeaseToken: strings.Repeat("l", 32),
		LeaseUntil: now.Add(time.Minute).Unix(),
	}
	if err := SignCommand(&pgEnv, priv, "cmd-key1"); err != nil {
		t.Fatal(err)
	}
	reordered := pgEnv
	reordered.Payload = json.RawMessage(`{"body": {"id": 9007199254740993, "site_name": "A & B <test>"}, "endpoint_id": "system.settings.update"}`)
	if err := VerifyCommandSignature(reordered, pub); err != nil {
		t.Fatalf("expected signature valid after jsonb canonicalization: %v", err)
	}
	tamperedNum := reordered
	tamperedNum.Payload = json.RawMessage(`{"body": {"id": 9007199254740992, "site_name": "A & B <test>"}, "endpoint_id": "system.settings.update"}`)
	if err := VerifyCommandSignature(tamperedNum, pub); err == nil {
		t.Fatal("expected large integer mutation rejected")
	}
	// Expired command MUST fail validation.
	if err := ValidateCommandEnvelope(env, now.Add(10*time.Minute)); err == nil || !strings.Contains(err.Error(), ErrCodeCommandExpired) {
		t.Fatalf("expected command_expired, got %v", err)
	}
}
