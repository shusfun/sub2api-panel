// Package gatehub implements the center-side Gate transport control plane:
// one-time 30m pairing tokens, Ed25519 challenge-response auth, delta heartbeats
// with zero idle DB writes, long-poll signed command dispatch, revocation, and
// release binary serving.
package gatehub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

const (
	// DefaultPollWait bounds each HTTP long-poll hold on center.
	DefaultPollWait = 25 * time.Second
	// DefaultCheckpointInterval is how often offline Gates have last_seen_at persisted.
	DefaultCheckpointInterval = 60 * time.Second
	// ObservationTTL keeps transient heartbeat observation metadata in Redis.
	ObservationTTL = 24 * time.Hour
)

// Options configures a center gatehub.Hub.
type Options struct {
	Store            Store
	KV               platform.KV
	ReportSink       ReportSink
	CommandKey       ed25519.PrivateKey
	SecretBox        *platform.SecretBox
	DataDir          string
	Version          string
	LocalPairFile    string
	PublicOrigin     func() string
	PollWait         time.Duration
	CallPollInterval time.Duration
	ResultNotifier   ResultNotifier
	NowFn            func() time.Time
}

// Hub coordinates Gate pairing, authentication, heartbeats, and command dispatch.
type Hub struct {
	store            Store
	kv               platform.KV
	reportSink       ReportSink
	reportMetrics    reportCounters
	cmdPriv          ed25519.PrivateKey
	cmdPub           ed25519.PublicKey
	cmdPubB64        string
	cmdKeyID         string
	secretBox        *platform.SecretBox
	dataDir          string
	version          string
	localPairFile    string
	publicOrigin     func() string
	pollWait         time.Duration
	callPollInterval time.Duration
	resultNotifier   ResultNotifier
	nowFn            func() time.Time

	waiters       *waitSet
	resultWaiters *resultWaitSet
	pluginStages  *PluginStageStore
	opsCache      *opsRealtimeCache
}

// NewHub initializes a Hub. If KV is nil, a bounded in-memory TTL store is used
// (intended for standalone local mode and unit tests). If CommandKey is nil, a
// persistent Ed25519 signing key is loaded from DataDir/gate-command.key (0600)
// or generated ephemerally if DataDir is empty.
func NewHub(opts Options) (*Hub, error) {
	if opts.Store == nil {
		return nil, errors.New("gatehub store required")
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	kv := opts.KV
	if kv == nil {
		slog.Warn("gatehub running without Redis KV; using bounded in-memory TTL store")
		kv = newMemKV(nowFn)
	}
	priv := opts.CommandKey
	if len(priv) == 0 {
		var err error
		if strings.TrimSpace(opts.DataDir) != "" {
			priv, err = LoadOrCreateCommandKey(filepath.Join(opts.DataDir, "gate-command.key"))
		} else {
			_, priv, err = ed25519.GenerateKey(rand.Reader)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid command signing private key")
	}
	pub := priv.Public().(ed25519.PublicKey)
	keySum := sha256.Sum256(pub)
	keyID := "cmd-" + hex.EncodeToString(keySum[:6])

	pollWait := opts.PollWait
	if pollWait <= 0 {
		pollWait = DefaultPollWait
	}
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	originFn := opts.PublicOrigin
	if originFn == nil {
		originFn = func() string { return "" }
	}
	secretBox := opts.SecretBox
	if secretBox == nil {
		if strings.TrimSpace(opts.DataDir) != "" {
			slog.Warn("gatehub running with ephemeral SecretBox; pass Options.SecretBox for restart-safe command payloads")
		}
		secretBox = platform.NewSecretBox("")
	}
	hub := &Hub{
		store:            opts.Store,
		kv:               kv,
		reportSink:       opts.ReportSink,
		cmdPriv:          priv,
		cmdPub:           pub,
		cmdPubB64:        base64.StdEncoding.EncodeToString(pub),
		cmdKeyID:         keyID,
		secretBox:        secretBox,
		dataDir:          opts.DataDir,
		version:          version,
		localPairFile:    opts.LocalPairFile,
		publicOrigin:     originFn,
		pollWait:         pollWait,
		callPollInterval: opts.CallPollInterval,
		resultNotifier:   opts.ResultNotifier,
		nowFn:            nowFn,
		waiters:          newWaitSet(),
		resultWaiters:    newResultWaitSet(maxResultWaiters),
		pluginStages:     newPluginStageStore(opts.DataDir, nowFn),
		opsCache:         newOpsRealtimeCache(),
	}
	if hub.reportSink == nil {
		hub.reportSink = noopReportSink{counters: &hub.reportMetrics}
	}
	return hub, nil
}

// ReportMetrics returns current atomic counters for validated Gate reports.
func (h *Hub) ReportMetrics() ReportSinkMetrics {
	return h.reportMetrics.snapshot()
}

// CommandPublicKey returns the base64-encoded Ed25519 command signing key and ID.
func (h *Hub) CommandPublicKey() (string, string) {
	return h.cmdPubB64, h.cmdKeyID
}

// StartCheckpoint runs the periodic offline-device checkpoint and expired
// command cleanup loop until ctx ends. It also runs a one-time bounded sweep
// to clear any legacy plaintext/ciphertext payloads left on terminal commands.
func (h *Hub) StartCheckpoint(ctx context.Context) {
	go func() {
		if _, err := h.PurgeTerminalPayloads(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("gatehub legacy terminal payload purge failed", "error", err)
		}
		ticker := time.NewTicker(DefaultCheckpointInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				now := h.nowFn().UTC()
				if err := h.CheckpointOfflineGates(ctx, now); err != nil && ctx.Err() == nil {
					slog.Warn("gate checkpoint failed", "error", err)
				}
				if _, err := h.ExpireCommands(ctx, now); err != nil && ctx.Err() == nil {
					slog.Warn("gatehub command expiry sweep failed", "error", err)
				}
				if h.pluginStages != nil {
					h.pluginStages.SweepExpired(now)
				}
			}
		}
	}()
}

// LoadOrCreateCommandKey loads a base64 Ed25519 private key from path (0600),
// creating a new one atomically if it does not yet exist.
func LoadOrCreateCommandKey(path string) (ed25519.PrivateKey, error) {
	if raw, err := os.ReadFile(path); err == nil {
		decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if decErr != nil || len(decoded) != ed25519.PrivateKeySize {
			return nil, errors.New("corrupt gate command signing key")
		}
		return ed25519.PrivateKey(decoded), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp := path + ".new"
	encoded := []byte(base64.StdEncoding.EncodeToString(priv) + "\n")
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	return priv, nil
}

type waitSet struct {
	mu       sync.Mutex
	channels map[string]chan struct{}
}

func newWaitSet() *waitSet {
	return &waitSet{channels: map[string]chan struct{}{}}
}

func (w *waitSet) wait(deviceID string) <-chan struct{} {
	w.mu.Lock()
	ch, ok := w.channels[deviceID]
	if !ok {
		ch = make(chan struct{})
		w.channels[deviceID] = ch
	}
	w.mu.Unlock()
	return ch
}

func (w *waitSet) notify(deviceID string) {
	w.mu.Lock()
	if ch, ok := w.channels[deviceID]; ok {
		close(ch)
		delete(w.channels, deviceID)
	}
	w.mu.Unlock()
}

func randomHexToken(byteLen int) string {
	b := make([]byte, byteLen)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func isValidPublicOrigin(raw string) bool {
	return fleetproto.ValidateCenterURL(raw) == nil
}
