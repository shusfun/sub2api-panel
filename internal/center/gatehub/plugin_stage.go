package gatehub

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

const (
	// MaxPluginStageFileBytes caps a single staged .s2plugin upload.
	MaxPluginStageFileBytes int64 = 64 << 20
	// MaxPluginStageTotalBytes caps total disk usage of staged uploads.
	MaxPluginStageTotalBytes int64 = 256 << 20
	// MaxPluginStageEntries caps concurrent staged uploads in memory.
	MaxPluginStageEntries = 32
	// PluginStageTTL matches D-2: staged packages expire after 30 minutes.
	PluginStageTTL = 30 * time.Minute
)

var (
	ErrPluginStageLimit     = errors.New("plugin stage quota exceeded")
	ErrPluginStageInvalid   = errors.New("invalid plugin package")
	ErrPluginStageNotFound  = errors.New("plugin stage not found")
	ErrPluginStageConsumed  = errors.New("plugin stage already consumed")
	ErrPluginStageForbidden = errors.New("plugin stage device or op mismatch")
)

// PluginStageRecord holds bounded metadata for one staged .s2plugin archive.
type PluginStageRecord struct {
	StageID   string
	DeviceID  string
	OpID      string
	Filename  string
	SHA256    string
	Size      int64
	Path      string
	ExpiresAt time.Time
	Consumed  bool
}

// PluginStageStore maintains a bounded, TTL-expiring, one-time local staging
// directory under <DataDir>/plugin-stages for center -> Gate .s2plugin delivery.
// It never writes to PostgreSQL and performs zero disk I/O when empty.
type PluginStageStore struct {
	dir        string
	maxFile    int64
	maxTotal   int64
	maxEntries int
	ttl        time.Duration
	nowFn      func() time.Time

	mu         sync.Mutex
	entries    map[string]*PluginStageRecord
	totalBytes int64
}

func newPluginStageStore(dataDir string, nowFn func() time.Time) *PluginStageStore {
	if nowFn == nil {
		nowFn = time.Now
	}
	dir := ""
	if trimmed := strings.TrimSpace(dataDir); trimmed != "" {
		dir = filepath.Join(trimmed, "plugin-stages")
	}
	return &PluginStageStore{
		dir:        dir,
		maxFile:    MaxPluginStageFileBytes,
		maxTotal:   MaxPluginStageTotalBytes,
		maxEntries: MaxPluginStageEntries,
		ttl:        PluginStageTTL,
		nowFn:      nowFn,
		entries:    make(map[string]*PluginStageRecord),
	}
}

func (s *PluginStageStore) ensureDir() (string, error) {
	if s.dir == "" {
		dir, err := os.MkdirTemp("", "sub2api-plugin-stages-*")
		if err != nil {
			return "", err
		}
		s.dir = dir
		return dir, nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	return s.dir, nil
}

// Put streams a .s2plugin archive into the bounded staging directory, validates
// ZIP magic bytes, size limits, and SHA-256, and binds it to (deviceID, opID).
func (s *PluginStageStore) Put(deviceID, opID, filename string, r io.Reader) (PluginStageRecord, error) {
	deviceID = strings.TrimSpace(deviceID)
	opID = strings.TrimSpace(opID)
	if deviceID == "" || len(opID) < 8 || len(opID) > 128 {
		return PluginStageRecord{}, ErrPluginStageInvalid
	}
	cleanName := sanitizeStageFilename(filename)
	if cleanName == "" {
		return PluginStageRecord{}, ErrPluginStageInvalid
	}

	now := s.nowFn().UTC()
	s.SweepExpired(now)

	s.mu.Lock()
	if len(s.entries) >= s.maxEntries || s.totalBytes >= s.maxTotal {
		s.mu.Unlock()
		return PluginStageRecord{}, ErrPluginStageLimit
	}
	dir, err := s.ensureDir()
	s.mu.Unlock()
	if err != nil {
		return PluginStageRecord{}, err
	}

	stageID := "stg_" + randomHexToken(12)
	tmpFile, err := os.CreateTemp(dir, stageID+"-*.tmp")
	if err != nil {
		return PluginStageRecord{}, err
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		_ = tmpFile.Close()
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return PluginStageRecord{}, err
	}

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(r, s.maxFile+1))
	if err != nil {
		return PluginStageRecord{}, err
	}
	if written <= 4 || written > s.maxFile {
		return PluginStageRecord{}, ErrPluginStageInvalid
	}
	if err := tmpFile.Close(); err != nil {
		return PluginStageRecord{}, err
	}
	// Verify ZIP local file header magic bytes (PK\x03\x04).
	fCheck, err := os.Open(tmpPath)
	if err != nil {
		return PluginStageRecord{}, err
	}
	var magic [4]byte
	_, mErr := io.ReadFull(fCheck, magic[:])
	_ = fCheck.Close()
	if mErr != nil || magic[0] != 'P' || magic[1] != 'K' || magic[2] != 0x03 || magic[3] != 0x04 {
		return PluginStageRecord{}, ErrPluginStageInvalid
	}

	finalPath := filepath.Join(dir, stageID+".s2plugin")
	s.mu.Lock()
	if len(s.entries) >= s.maxEntries || s.totalBytes+written > s.maxTotal {
		s.mu.Unlock()
		return PluginStageRecord{}, ErrPluginStageLimit
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		s.mu.Unlock()
		return PluginStageRecord{}, err
	}
	rec := &PluginStageRecord{
		StageID:   stageID,
		DeviceID:  deviceID,
		OpID:      opID,
		Filename:  cleanName,
		SHA256:    hex.EncodeToString(hasher.Sum(nil)),
		Size:      written,
		Path:      finalPath,
		ExpiresAt: now.Add(s.ttl),
	}
	s.entries[stageID] = rec
	s.totalBytes += written
	committed = true
	cp := *rec
	s.mu.Unlock()
	return cp, nil
}

// Delete removes a staged package immediately from memory and disk.
func (s *PluginStageStore) Delete(stageID string) {
	s.mu.Lock()
	rec, ok := s.entries[stageID]
	if ok {
		delete(s.entries, stageID)
		s.totalBytes -= rec.Size
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
	}
	s.mu.Unlock()
	if ok && rec.Path != "" {
		_ = os.Remove(rec.Path)
	}
}

// SweepExpired removes expired entries; performs zero disk I/O when nothing is expired.
func (s *PluginStageStore) SweepExpired(now time.Time) int {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return 0
	}
	var paths []string
	for id, rec := range s.entries {
		if !now.Before(rec.ExpiresAt) {
			delete(s.entries, id)
			s.totalBytes -= rec.Size
			if s.totalBytes < 0 {
				s.totalBytes = 0
			}
			paths = append(paths, rec.Path)
		}
	}
	s.mu.Unlock()
	for _, p := range paths {
		if p != "" {
			_ = os.Remove(p)
		}
	}
	return len(paths)
}

// Consume atomically validates device/op binding and marks the stage consumed.
// The caller MUST invoke cleanup() once streaming finishes to delete the file.
func (s *PluginStageStore) Consume(stageID, deviceID, opID string) (PluginStageRecord, *os.File, func(), error) {
	now := s.nowFn().UTC()
	s.mu.Lock()
	rec, ok := s.entries[stageID]
	if !ok {
		s.mu.Unlock()
		return PluginStageRecord{}, nil, nil, ErrPluginStageNotFound
	}
	if !now.Before(rec.ExpiresAt) {
		delete(s.entries, stageID)
		s.totalBytes -= rec.Size
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
		path := rec.Path
		s.mu.Unlock()
		_ = os.Remove(path)
		return PluginStageRecord{}, nil, nil, ErrPluginStageNotFound
	}
	if subtle.ConstantTimeCompare([]byte(rec.DeviceID), []byte(deviceID)) != 1 ||
		subtle.ConstantTimeCompare([]byte(rec.OpID), []byte(opID)) != 1 {
		s.mu.Unlock()
		return PluginStageRecord{}, nil, nil, ErrPluginStageForbidden
	}
	if rec.Consumed {
		s.mu.Unlock()
		return PluginStageRecord{}, nil, nil, ErrPluginStageConsumed
	}
	rec.Consumed = true
	cp := *rec
	s.mu.Unlock()

	f, err := os.Open(cp.Path)
	if err != nil {
		s.Delete(stageID)
		return PluginStageRecord{}, nil, nil, ErrPluginStageNotFound
	}
	cleanup := func() {
		_ = f.Close()
		s.Delete(stageID)
	}
	return cp, f, cleanup, nil
}

// Len returns current active staged entry count (useful for tests/diagnostics).
func (s *PluginStageStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func sanitizeStageFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" || len(base) > 128 {
		return ""
	}
	if strings.ContainsAny(base, "\\\r\n\t\"'") {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(base), ".s2plugin") {
		return ""
	}
	return base
}

// HandlePluginStageDownload serves a one-time staged .s2plugin package strictly
// to the Gate device and op_id bound when the upload command was issued.
func (h *Hub) HandlePluginStageDownload(w http.ResponseWriter, r *http.Request) {
	dev, ok := DeviceFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, fleetproto.ErrCodeUnauthorized))
		return
	}
	stageID := strings.TrimSpace(r.PathValue("id"))
	opID := strings.TrimSpace(r.Header.Get("X-Op-ID"))
	if opID == "" {
		opID = strings.TrimSpace(r.URL.Query().Get("op_id"))
	}
	if stageID == "" || opID == "" || h.pluginStages == nil {
		platform.WriteError(w, r, platform.Fail(http.StatusBadRequest, "invalid_input"))
		return
	}
	rec, f, cleanup, err := h.pluginStages.Consume(stageID, dev.DeviceID, opID)
	if err != nil {
		switch {
		case errors.Is(err, ErrPluginStageForbidden):
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "not_allowed"))
		case errors.Is(err, ErrPluginStageConsumed):
			platform.WriteError(w, r, platform.Fail(http.StatusGone, "stage_consumed"))
		default:
			platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "not_found"))
		}
		return
	}
	defer cleanup()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(rec.Size, 10))
	w.Header().Set("X-Plugin-SHA256", rec.SHA256)
	w.Header().Set("X-Plugin-Size", strconv.FormatInt(rec.Size, 10))
	w.Header().Set("X-Plugin-Filename", url.QueryEscape(rec.Filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, io.LimitReader(f, rec.Size))
}

// SelectOnlineSiteDeviceID resolves the active online Gate device_id for siteID.
func (h *Hub) SelectOnlineSiteDeviceID(ctx context.Context, siteID int64) (string, error) {
	dev, err := h.selectOnlineSiteDevice(ctx, siteID)
	if err != nil {
		return "", err
	}
	if dev == nil {
		return "", ErrGateOffline
	}
	return dev.DeviceID, nil
}

// StagePlugin stores a .s2plugin upload bound to (deviceID, opID).
func (h *Hub) StagePlugin(deviceID, opID, filename string, r io.Reader) (PluginStageRecord, error) {
	if h.pluginStages == nil {
		return PluginStageRecord{}, ErrPluginStageNotFound
	}
	return h.pluginStages.Put(deviceID, opID, filename, r)
}

// DeleteStagedPlugin immediately deletes a staged .s2plugin package.
func (h *Hub) DeleteStagedPlugin(stageID string) {
	if h.pluginStages != nil {
		h.pluginStages.Delete(stageID)
	}
}

// PluginStageStore returns the Hub's bounded staging store (for tests).
func (h *Hub) PluginStageStore() *PluginStageStore {
	return h.pluginStages
}
