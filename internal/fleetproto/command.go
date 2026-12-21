package fleetproto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// CommandKind identifies the operation executed by a site Gate.
// Concrete executors are registered by later tasks via gate.Agent.RegisterExecutor.
type CommandKind string

const (
	CommandSiteHealthCheck  CommandKind = "site.health_check"
	CommandSiteConfigApply  CommandKind = "site.config_apply"
	CommandSiteConfigCheck  CommandKind = "site.config_check"
	CommandSiteUpgrade      CommandKind = "site.upgrade"
	CommandSiteRollback     CommandKind = "site.rollback"
	CommandSiteQuery        CommandKind = "site.query"
	CommandSiteMutate       CommandKind = "site.mutate"
	CommandRedeemIssue      CommandKind = "redeem.issue"
	CommandUserAction       CommandKind = "user.action"
	CommandAccountAction    CommandKind = "account.action"
	CommandAccountProbeSync CommandKind = "account.probe_sync"
	CommandExitProbe        CommandKind = "exit.probe"
	CommandPatrolRun        CommandKind = "patrol.run"
	CommandSelfUpdate       CommandKind = "gate.self_update"
	CommandUninstall        CommandKind = "gate.uninstall"
)

var validCommandKinds = map[CommandKind]bool{
	CommandSiteHealthCheck:  true,
	CommandSiteConfigApply:  true,
	CommandSiteConfigCheck:  true,
	CommandSiteUpgrade:      true,
	CommandSiteRollback:     true,
	CommandSiteQuery:        true,
	CommandSiteMutate:       true,
	CommandRedeemIssue:      true,
	CommandUserAction:       true,
	CommandAccountAction:    true,
	CommandAccountProbeSync: true,
	CommandExitProbe:        true,
	CommandPatrolRun:        true,
	CommandSelfUpdate:       true,
	CommandUninstall:        true,
}

// ValidCommandKind reports whether kind is a registered protocol command kind.
func ValidCommandKind(kind CommandKind) bool {
	return validCommandKinds[kind]
}

// CommandEnvelope wraps a signed, expiring, idempotent command dispatched to Gate.
// Attempt, LeaseToken, and LeaseUntil are lease metadata updated on delivery/retry
// and are intentionally excluded from the center's immutable command signature.
type CommandEnvelope struct {
	CommandID  string          `json:"command_id"`
	OpID       string          `json:"op_id"` // idempotency operation key
	DeviceID   string          `json:"device_id"`
	SiteKey    string          `json:"site_key"`
	Kind       CommandKind     `json:"kind"`
	Version    int             `json:"version"`
	Payload    json.RawMessage `json:"payload"`
	IssuedAt   int64           `json:"issued_at"`  // unix seconds
	ExpiresAt  int64           `json:"expires_at"` // unix seconds
	KeyID      string          `json:"key_id"`
	Signature  string          `json:"signature"` // base64 Ed25519 signature
	Attempt    int             `json:"attempt"`
	LeaseToken string          `json:"lease_token"`
	LeaseUntil int64           `json:"lease_until"` // unix seconds
}

// commandCanonical is the deterministic signed representation of a command intent.
type commandCanonical struct {
	CommandID     string      `json:"command_id"`
	OpID          string      `json:"op_id"`
	DeviceID      string      `json:"device_id"`
	SiteKey       string      `json:"site_key"`
	Kind          CommandKind `json:"kind"`
	Version       int         `json:"version"`
	PayloadSHA256 string      `json:"payload_sha256"`
	IssuedAt      int64       `json:"issued_at"`
	ExpiresAt     int64       `json:"expires_at"`
	KeyID         string      `json:"key_id"`
}

// PayloadSHA256 returns the lowercase hex SHA-256 digest of the canonicalized JSON
// payload used by center command signatures and stored in gate_commands.payload_sha256.
func PayloadSHA256(payload json.RawMessage) (string, error) {
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	canonPayload, err := canonicalJSON(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonPayload)
	return hex.EncodeToString(sum[:]), nil
}

// SigningBytes produces the exact canonical bytes signed by center and verified by Gate.
// JSON payloads are canonicalized (sorted object keys, compact whitespace, exact numbers,
// unescaped HTML characters) so persistence round-trips through PostgreSQL jsonb do not
// invalidate center signatures.
func (e CommandEnvelope) SigningBytes() ([]byte, error) {
	payloadHash, err := PayloadSHA256(e.Payload)
	if err != nil {
		return nil, err
	}
	canon := commandCanonical{
		CommandID:     e.CommandID,
		OpID:          e.OpID,
		DeviceID:      e.DeviceID,
		SiteKey:       e.SiteKey,
		Kind:          e.Kind,
		Version:       e.Version,
		PayloadSHA256: payloadHash,
		IssuedAt:      e.IssuedAt,
		ExpiresAt:     e.ExpiresAt,
		KeyID:         e.KeyID,
	}
	return json.Marshal(canon)
}

func canonicalJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing json data")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(val); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// SignCommand sets KeyID and computes Signature over env's canonical bytes.
func SignCommand(env *CommandEnvelope, priv ed25519.PrivateKey, keyID string) error {
	if env == nil {
		return errors.New("command envelope is nil")
	}
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("invalid ed25519 signing key")
	}
	if strings.TrimSpace(keyID) == "" {
		return errors.New("command signing key_id required")
	}
	if len(env.Payload) == 0 {
		env.Payload = json.RawMessage(`{}`)
	}
	env.KeyID = keyID
	msg, err := env.SigningBytes()
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, msg)
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	return nil
}

// VerifyCommandSignature verifies env.Signature against pub over env's canonical bytes.
func VerifyCommandSignature(env CommandEnvelope, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid ed25519 public key")
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid command signature encoding")
	}
	msg, err := env.SigningBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return errors.New("command signature verification failed")
	}
	return nil
}

// ValidateCommandEnvelope validates structural invariants and expiry against now.
func ValidateCommandEnvelope(env CommandEnvelope, now time.Time) error {
	if !validTokenID(env.CommandID) {
		return errors.New("invalid command_id")
	}
	if len(env.OpID) < 8 || len(env.OpID) > 128 || strings.ContainsAny(env.OpID, " \t\r\n/\\") {
		return errors.New("invalid op_id")
	}
	if len(env.DeviceID) == 0 || len(env.DeviceID) > 80 {
		return errors.New("invalid device_id")
	}
	if len(env.SiteKey) == 0 || len(env.SiteKey) > 80 {
		return errors.New("invalid site_key")
	}
	if !ValidCommandKind(env.Kind) {
		return errors.New("unknown command kind")
	}
	if env.Version < 1 {
		return errors.New("invalid command version")
	}
	if len(env.Payload) > MaxPayloadBytes {
		return errors.New("command payload exceeds size limit")
	}
	if len(env.Payload) > 0 && !json.Valid(env.Payload) {
		return errors.New("command payload is not valid json")
	}
	if env.IssuedAt <= 0 || env.ExpiresAt <= 0 || env.ExpiresAt < env.IssuedAt {
		return errors.New("invalid command timestamps")
	}
	if now.Unix() >= env.ExpiresAt {
		return errors.New(ErrCodeCommandExpired)
	}
	if env.Attempt < 1 {
		return errors.New("invalid command attempt")
	}
	if len(env.LeaseToken) < 16 || len(env.LeaseToken) > 128 {
		return errors.New("invalid lease token")
	}
	if env.LeaseUntil <= now.Unix() {
		return errors.New("command lease expired")
	}
	if env.KeyID == "" || env.Signature == "" {
		return errors.New("missing command signature")
	}
	return nil
}

func validTokenID(s string) bool {
	if len(s) < 8 || len(s) > 80 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// PollRequest is sent by Gate on the long-poll endpoint.
type PollRequest struct {
	Protocol       int           `json:"protocol"`
	Version        string        `json:"version,omitempty"`
	Arch           string        `json:"arch,omitempty"`
	SupportedKinds []CommandKind `json:"supported_kinds,omitempty"`
	InFlight       []string      `json:"in_flight,omitempty"`
	Concurrency    int           `json:"concurrency,omitempty"`
}

// PollResponse returns leased commands and optional cancellations.
type PollResponse struct {
	Protocol          int               `json:"protocol"`
	HeartbeatProtocol int               `json:"heartbeat_protocol"`
	Commands          []CommandEnvelope `json:"commands,omitempty"`
	Cancel            []string          `json:"cancel,omitempty"`
	PayloadEncodings  []string          `json:"payload_encodings,omitempty"`
}

// CommandLeaseRequest renews a command lease or acknowledges cancellation.
type CommandLeaseRequest struct {
	Attempt    int    `json:"attempt"`
	LeaseToken string `json:"lease_token"`
}

// CommandProgressRequest reports intermediate execution progress.
type CommandProgressRequest struct {
	Attempt    int    `json:"attempt"`
	LeaseToken string `json:"lease_token"`
	Stage      string `json:"stage"`
	Message    string `json:"message,omitempty"`
}

// CommandError carries a structured failure code and optional sanitized message.
type CommandError struct {
	Code      string `json:"code"`
	Message   string `json:"message,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// Error implements the error interface using the sanitized code and message.
func (e *CommandError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Code + ": " + e.Message
	}
	return e.Code
}

// CommandResultRequest reports the terminal execution result for a leased command.
type CommandResultRequest struct {
	Attempt    int             `json:"attempt"`
	LeaseToken string          `json:"lease_token"`
	OK         bool            `json:"ok"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      *CommandError   `json:"error,omitempty"`
	FinishedAt int64           `json:"finished_at"`
}

// CommandStatus constants align with the GateCommand persistence schema.
const (
	CommandStatusPending   = "pending"
	CommandStatusLeased    = "leased"
	CommandStatusRunning   = "running"
	CommandStatusSucceeded = "succeeded"
	CommandStatusFailed    = "failed"
	CommandStatusExpired   = "expired"
	CommandStatusCancelled = "cancelled"
)

// DefaultCommandLeaseTTL is the initial lease granted when dispatching a command.
const DefaultCommandLeaseTTL = 2 * time.Minute

// DefaultCommandRenewEvery is the interval at which Gate renews an active lease.
const DefaultCommandRenewEvery = 40 * time.Second

// Shared site upgrade / rollback timing bounds used to keep Gate rollback budgets
// and center command TTLs derived from a single source of truth.
const (
	DefaultAppRollbackTimeout   = 60 * time.Second
	DefaultMinDBRollbackTimeout = 5 * time.Minute
	DefaultMaxDBRollbackTimeout = 60 * time.Minute
	DefaultHealthWaitTimeout    = 90 * time.Second
	MaxHealthWaitTimeout        = 10 * time.Minute
	UpgradePrepBudget           = 20 * time.Minute
	UpgradeDispatchMargin       = 5 * time.Minute
)

// UpgradeCommandTTL returns the signed command TTL for site.upgrade so center
// expiry and Gate's job deadline cover backup/download/apply, health wait,
// worst-case DB rollback, and post-rollback health verification.
func UpgradeCommandTTL(maxDBRollback time.Duration) time.Duration {
	if maxDBRollback <= 0 {
		maxDBRollback = DefaultMaxDBRollbackTimeout
	}
	return UpgradePrepBudget + MaxHealthWaitTimeout + maxDBRollback + MaxHealthWaitTimeout + UpgradeDispatchMargin
}

// RollbackCommandTTL returns the signed command TTL for site.rollback so it
// covers stop, connection termination, worst-case DB restore, app/config restore,
// and post-rollback health verification.
func RollbackCommandTTL(maxDBRollback time.Duration) time.Duration {
	if maxDBRollback <= 0 {
		maxDBRollback = DefaultMaxDBRollbackTimeout
	}
	return DefaultAppRollbackTimeout + maxDBRollback + MaxHealthWaitTimeout + UpgradeDispatchMargin
}
