package collect

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	stateFileName      = "collect-state.json"
	stateSchemaVersion = 1
)

var (
	// ErrCorruptState indicates the persisted cursor file exists but cannot be
	// decoded safely; the collector refuses to reset cursors silently.
	ErrCorruptState = errors.New("collect: corrupt cursor state file")
)

type stateFile struct {
	SchemaVersion int                     `json:"schema_version"`
	Cursor        fleetproto.ReportCursor `json:"cursor"`
	UpdatedAt     time.Time               `json:"updated_at"`
}

func loadCursor(path string) (fleetproto.ReportCursor, error) {
	if path == "" {
		return fleetproto.ReportCursor{}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fleetproto.ReportCursor{}, nil
		}
		return fleetproto.ReportCursor{}, fmt.Errorf("collect: read state %s: %w", path, err)
	}
	if len(raw) == 0 {
		return fleetproto.ReportCursor{}, fmt.Errorf("%w: empty file %s", ErrCorruptState, path)
	}
	var sf stateFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return fleetproto.ReportCursor{}, fmt.Errorf("%w: %v", ErrCorruptState, err)
	}
	if sf.SchemaVersion != stateSchemaVersion {
		return fleetproto.ReportCursor{}, fmt.Errorf("%w: unexpected schema_version %d", ErrCorruptState, sf.SchemaVersion)
	}
	return sf.Cursor, nil
}

func saveCursorAtomic(path string, cursor fleetproto.ReportCursor, now time.Time) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("collect: mkdir %s: %w", dir, err)
	}
	payload, err := json.Marshal(stateFile{
		SchemaVersion: stateSchemaVersion,
		Cursor:        cursor,
		UpdatedAt:     now.UTC(),
	})
	if err != nil {
		return fmt.Errorf("collect: marshal state: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".collect-state-*.tmp")
	if err != nil {
		return fmt.Errorf("collect: create temp state: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("collect: write temp state: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("collect: chmod temp state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("collect: sync temp state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("collect: close temp state: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("collect: rename state into place: %w", err)
	}
	cleanup = false
	return nil
}
