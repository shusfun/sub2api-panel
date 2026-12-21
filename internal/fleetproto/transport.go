// Package fleetproto defines the strongly-typed wire protocol shared between
// the sub2api-panel control plane (center) and site Gate agents.
//
// NOTE: Report payload types are defined in report.go (Task 2). This file covers
// pairing, challenge-response authentication, tokens, and heartbeat envelopes.
package fleetproto

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	// ProtocolVersion is the overall Gate <-> Center transport protocol version.
	ProtocolVersion = 1
	// HeartbeatProtocol is the heartbeat envelope protocol version.
	HeartbeatProtocol = 1

	// PairTokenTTL is the lifetime of a one-time Gate pairing token.
	PairTokenTTL = 30 * time.Minute
	// ChallengeTTL is the lifetime of a single-use authentication challenge.
	ChallengeTTL = time.Minute
	// AccessTokenTTL is the lifetime of a Gate bearer access token.
	AccessTokenTTL = 15 * time.Minute
	// AccessTokenRefreshBefore refreshes tokens proactively before expiry.
	AccessTokenRefreshBefore = time.Minute

	// HeartbeatInterval is the default interval between heartbeats.
	HeartbeatInterval = 30 * time.Second
	// HeartbeatFullEvery forces periodic full-state calibration even when unchanged.
	HeartbeatFullEvery = 5 * time.Minute
	// HostSampleEvery bounds host telemetry sampling frequency.
	HostSampleEvery = time.Minute
	// OfflineAfter marks a Gate offline after this duration without heartbeats.
	OfflineAfter = 90 * time.Second

	// MaxHeartbeatBytes caps decompressed heartbeat payloads.
	MaxHeartbeatBytes = 4 << 20
	// MaxPayloadBytes caps command payloads and command results.
	MaxPayloadBytes = 2 << 20
	// MaxAuthBodyBytes caps pairing, challenge, and auth JSON bodies.
	MaxAuthBodyBytes = 16 << 10
	// GzipThresholdBytes enables gzip compression for JSON payloads above this size.
	GzipThresholdBytes = 16 << 10
)

// Fixed wire error codes returned by center to Gate.
const (
	ErrCodeGateRevoked        = "gate_revoked"
	ErrCodePairTokenInvalid   = "pair_token_invalid"
	ErrCodeChallengeInvalid   = "challenge_invalid"
	ErrCodeSignatureInvalid   = "signature_invalid"
	ErrCodeUnauthorized       = "unauthorized"
	ErrCodeDeviceNotActive    = "device_not_active"
	ErrCodeInvalidHeartbeat   = "invalid_heartbeat"
	ErrCodeInvalidCommand     = "invalid_command"
	ErrCodeCommandExpired     = "command_expired"
	ErrCodeDuplicateOperation = "duplicate_operation"
	ErrCodeLeaseInvalid       = "lease_invalid"
)

// PairRequest registers a newly generated Gate Ed25519 device key using a
// one-time pre-approved pairing token issued by the center.
type PairRequest struct {
	Token          string   `json:"token"`
	PublicKey      string   `json:"public_key"` // base64-encoded Ed25519 public key
	Name           string   `json:"name,omitempty"`
	SiteName       string   `json:"site_name,omitempty"`
	Domain         string   `json:"domain,omitempty"`
	Region         string   `json:"region,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	DeployMode     string   `json:"deploy_mode,omitempty"`
	Sub2APIVersion string   `json:"sub2api_version,omitempty"`
	Version        string   `json:"version,omitempty"`
	Arch           string   `json:"arch,omitempty"`
	Hostname       string   `json:"hostname,omitempty"`
}

// Validate checks pairing request bounds and key format.
func (r PairRequest) Validate() error {
	if len(r.Token) < 32 || len(r.Token) > 256 || strings.ContainsAny(r.Token, " \t\r\n") {
		return errors.New("invalid pairing token")
	}
	pub, err := base64.StdEncoding.DecodeString(r.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid ed25519 public key")
	}
	if len(r.Name) > 100 || len(r.SiteName) > 120 || len(r.Domain) > 255 || len(r.Region) > 64 {
		return errors.New("pairing metadata exceeds length limit")
	}
	if len(r.DeployMode) > 40 || len(r.Sub2APIVersion) > 64 || len(r.Version) > 64 || len(r.Hostname) > 255 {
		return errors.New("pairing version metadata exceeds length limit")
	}
	if len(r.Tags) > 32 {
		return errors.New("too many tags")
	}
	for _, tag := range r.Tags {
		if len(tag) == 0 || len(tag) > 48 {
			return errors.New("invalid tag")
		}
	}
	return nil
}

// PairResult returns the assigned opaque device/site identifiers and the
// center's command-signing public key so Gate can verify every command envelope.
type PairResult struct {
	DeviceID         string `json:"device_id"`
	SiteKey          string `json:"site_key"`
	CommandPublicKey string `json:"command_public_key"` // base64 Ed25519 public key
	CommandKeyID     string `json:"command_key_id"`
	CenterURL        string `json:"center_url,omitempty"`
}

// ChallengeRequest asks the center for a single-use authentication nonce.
type ChallengeRequest struct {
	DeviceID string `json:"device_id"`
}

// ChallengeResponse carries the nonce to be signed by the Gate device private key.
type ChallengeResponse struct {
	Challenge string `json:"challenge"`
	ExpiresIn int    `json:"expires_in"`
}

// AuthRequest submits the Ed25519 signature over the issued challenge.
type AuthRequest struct {
	DeviceID  string `json:"device_id"`
	Challenge string `json:"challenge"`
	Signature string `json:"signature"` // base64 Ed25519 signature over UTF-8 challenge bytes
}

// AuthResponse returns a short-lived bearer token (15m) plus current command key metadata.
type AuthResponse struct {
	Token            string `json:"token"`
	ExpiresIn        int    `json:"expires_in"`
	CommandPublicKey string `json:"command_public_key,omitempty"`
	CommandKeyID     string `json:"command_key_id,omitempty"`
}

// HealthSnapshot reports coarse site health without raw upstream errors or credentials.
type HealthSnapshot struct {
	Status              string    `json:"status"` // healthy, degraded, unhealthy, unknown
	Error               string    `json:"error,omitempty"`
	ObservedAt          time.Time `json:"observed_at,omitempty"`
	GatewayErrorRatePPM int64     `json:"gateway_error_rate_ppm,omitempty"`
	GatewayLatencyMS    int64     `json:"gateway_latency_ms,omitempty"`
	ConfigDriftCount    int       `json:"config_drift_count,omitempty"`
}

// HostSample reports bounded host telemetry using integer units (no floats).
type HostSample struct {
	ObservedAt      time.Time `json:"observed_at"`
	ObservationID   string    `json:"observation_id,omitempty"`
	CPUPercentMilli int64     `json:"cpu_percent_milli,omitempty"` // 0..100000
	Load1Milli      int64     `json:"load1_milli,omitempty"`
	MemTotal        uint64    `json:"mem_total,omitempty"`
	MemUsed         uint64    `json:"mem_used,omitempty"`
	DiskTotal       uint64    `json:"disk_total,omitempty"`
	DiskUsed        uint64    `json:"disk_used,omitempty"`
	UptimeSec       uint64    `json:"uptime_sec,omitempty"`
}

// SelfUpdateStatus describes Gate binary self-update progress.
type SelfUpdateStatus struct {
	Version string    `json:"version"`
	State   string    `json:"state,omitempty"` // "", downloading, replacing, failed
	Done    int64     `json:"done,omitempty"`
	Total   int64     `json:"total,omitempty"`
	Speed   int64     `json:"speed,omitempty"`
	Source  string    `json:"source,omitempty"`
	Error   string    `json:"error,omitempty"`
	At      time.Time `json:"at"`
}

// ReleaseTarget instructs Gate to self-update to Version.
type ReleaseTarget struct {
	Version      string   `json:"version"`
	SHA256       string   `json:"sha256,omitempty"`
	URLs         []string `json:"urls,omitempty"`
	CenterSHA256 string   `json:"center_sha256,omitempty"`
	CenterSize   int64    `json:"center_size,omitempty"`
}

// Heartbeat is sent periodically by Gate. When Full is false, only Digest
// (plus optional ephemeral Host and Report) is transmitted; if the center lacks
// that digest it responds with NeedFull=true so the next heartbeat sends full state.
type Heartbeat struct {
	Protocol            int                `json:"protocol"`
	Digest              string             `json:"digest"`
	Full                bool               `json:"full"`
	Version             string             `json:"version,omitempty"`
	Arch                string             `json:"arch,omitempty"`
	Hostname            string             `json:"hostname,omitempty"`
	CenterURL           string             `json:"center_url,omitempty"`
	DeployMode          string             `json:"deploy_mode,omitempty"`
	Sub2APIVersion      string             `json:"sub2api_version,omitempty"`
	Health              *HealthSnapshot    `json:"health,omitempty"`
	Host                *HostSample        `json:"host,omitempty"`
	Ops                 *OpsRealtimeSample `json:"ops,omitempty"`
	SelfUpdate          *SelfUpdateStatus  `json:"self_update,omitempty"`
	MissingCapabilities []string           `json:"missing_capabilities,omitempty"`
	Report              *Report            `json:"report,omitempty"`
}

// HeartbeatReply acknowledges a heartbeat and optionally carries center updates.
type HeartbeatReply struct {
	Protocol         int            `json:"protocol"`
	Digest           string         `json:"digest"`
	NeedFull         bool           `json:"need_full,omitempty"`
	CenterURL        string         `json:"center_url,omitempty"`
	Release          *ReleaseTarget `json:"release,omitempty"`
	CommandPublicKey string         `json:"command_public_key,omitempty"`
	CommandKeyID     string         `json:"command_key_id,omitempty"`
}

// HeartbeatDigest computes the deterministic SHA-256 hex digest covering stable
// device/site state. Ephemeral timestamps, Host samples, and incremental Report
// payloads are excluded so unchanged state produces identical digests (zero DB writes).
func HeartbeatDigest(h Heartbeat) (string, error) {
	stable := Heartbeat{
		Version:        h.Version,
		Arch:           h.Arch,
		Hostname:       h.Hostname,
		CenterURL:      h.CenterURL,
		DeployMode:     h.DeployMode,
		Sub2APIVersion: h.Sub2APIVersion,
	}
	if h.Health != nil {
		hc := *h.Health
		hc.ObservedAt = time.Time{}
		stable.Health = &hc
	}
	if h.SelfUpdate != nil {
		su := *h.SelfUpdate
		su.At = time.Time{}
		stable.SelfUpdate = &su
	}
	if len(h.MissingCapabilities) > 0 {
		stable.MissingCapabilities = canonicalCapabilities(h.MissingCapabilities)
	}
	raw, err := json.Marshal(stable)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func canonicalCapabilities(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}

// ValidateHeartbeat checks bounds and digest consistency for both delta and full heartbeats.
func ValidateHeartbeat(h Heartbeat, now time.Time) error {
	if h.Protocol != HeartbeatProtocol {
		return errors.New("unsupported heartbeat protocol")
	}
	if !isLowerHex64(h.Digest) {
		return errors.New("invalid heartbeat digest")
	}
	if err := ValidateReport(h.Report); err != nil {
		return err
	}
	if err := ValidateOpsRealtimeSample(h.Ops, now); err != nil {
		return err
	}
	if h.Host != nil {
		if h.Host.ObservedAt.IsZero() || now.Sub(h.Host.ObservedAt) > 2*time.Minute || h.Host.ObservedAt.After(now.Add(time.Minute)) {
			return errors.New("invalid host sample timestamp")
		}
		if h.Host.CPUPercentMilli < 0 || h.Host.CPUPercentMilli > 100_000 || h.Host.Load1Milli < 0 {
			return errors.New("invalid host cpu/load sample")
		}
		if h.Host.MemTotal > 0 && h.Host.MemUsed > h.Host.MemTotal {
			return errors.New("invalid host memory sample")
		}
		if h.Host.DiskTotal > 0 && h.Host.DiskUsed > h.Host.DiskTotal {
			return errors.New("invalid host disk sample")
		}
	}
	if !h.Full {
		if h.Version != "" || h.Arch != "" || h.Hostname != "" || h.CenterURL != "" || h.DeployMode != "" || h.Sub2APIVersion != "" || h.Health != nil || h.SelfUpdate != nil || len(h.MissingCapabilities) > 0 {
			return errors.New("delta heartbeat must not include full-snapshot fields")
		}
		return nil
	}
	if len(h.Version) == 0 || len(h.Version) > 64 {
		return errors.New("invalid gate version")
	}
	if h.Arch != "" && h.Arch != "amd64" && h.Arch != "arm64" {
		return errors.New("invalid gate arch")
	}
	if len(h.Hostname) > 255 || len(h.CenterURL) > 255 || len(h.DeployMode) > 40 || len(h.Sub2APIVersion) > 64 {
		return errors.New("heartbeat metadata exceeds length limit")
	}
	if h.Health != nil {
		if !validHealthStatus(h.Health.Status) || len(h.Health.Error) > 1000 || h.Health.GatewayErrorRatePPM < 0 || h.Health.GatewayErrorRatePPM > 1_000_000 || h.Health.GatewayLatencyMS < 0 || h.Health.ConfigDriftCount < 0 {
			return errors.New("invalid health snapshot")
		}
	}
	if h.SelfUpdate != nil {
		if !validSelfUpdateState(h.SelfUpdate.State) || len(h.SelfUpdate.Version) > 64 || len(h.SelfUpdate.Source) > 200 || len(h.SelfUpdate.Error) > 2000 {
			return errors.New("invalid self update status")
		}
	}
	if len(h.MissingCapabilities) > 64 {
		return errors.New("missing capabilities exceed limit")
	}
	for _, capName := range h.MissingCapabilities {
		if len(capName) == 0 || len(capName) > 64 || strings.ContainsAny(capName, " \t\r\n") {
			return errors.New("invalid missing capability name")
		}
	}
	want, err := HeartbeatDigest(h)
	if err != nil {
		return err
	}
	if want != h.Digest {
		return fmt.Errorf("heartbeat digest mismatch")
	}
	return nil
}

func validHealthStatus(s string) bool {
	switch s {
	case "healthy", "degraded", "unhealthy", "unknown":
		return true
	default:
		return false
	}
}

func validSelfUpdateState(s string) bool {
	switch s {
	case "", "downloading", "replacing", "failed":
		return true
	default:
		return false
	}
}

// ValidateCenterURL requires HTTPS for remote centers and permits HTTP only for loopback.
func ValidateCenterURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("center url must be an origin like https://panel.example.com")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && IsLoopbackURL(trimmed) {
		return nil
	}
	return errors.New("remote center url requires https")
}

// IsLoopbackURL reports whether raw points to localhost or a loopback IP.
func IsLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// GzipEncode compresses raw bytes with gzip.
func GzipEncode(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GzipDecode decompresses raw gzip bytes enforcing a hard maxBytes limit to prevent zip bombs.
func GzipDecode(raw []byte, maxBytes int64) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	data, err := io.ReadAll(io.LimitReader(zr, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("compressed payload exceeds size limit")
	}
	return data, nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
