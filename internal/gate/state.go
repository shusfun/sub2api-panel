package gate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	// MaxSeenOpIDs bounds in-memory and on-disk idempotency history.
	MaxSeenOpIDs = 4096
	// SeenOpRetention keeps completed/started op_ids long enough to reject replays.
	SeenOpRetention = 48 * time.Hour
)

// SeenOp records an already accepted/executed command operation ID.
type SeenOp struct {
	CommandID string `json:"command_id"`
	Status    string `json:"status"` // running, succeeded, failed
	At        int64  `json:"at"`     // unix seconds
}

// State persists Gate revocation state and bounded idempotency history with mode 0600.
// Save is only invoked on meaningful state transitions (idle zero-write).
type State struct {
	Revoked bool              `json:"revoked,omitempty"`
	SeenOps map[string]SeenOp `json:"seen_ops,omitempty"`
}

func loadState(path string) State {
	var st State
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	if st.SeenOps == nil {
		st.SeenOps = map[string]SeenOp{}
	}
	return st
}

func (st *State) save(path string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func (st *State) prune(now time.Time) bool {
	if len(st.SeenOps) == 0 {
		return false
	}
	cutoff := now.Add(-SeenOpRetention).Unix()
	changed := false
	for opID, entry := range st.SeenOps {
		if entry.At < cutoff && entry.Status != "running" {
			delete(st.SeenOps, opID)
			changed = true
		}
	}
	if len(st.SeenOps) <= MaxSeenOpIDs {
		return changed
	}
	type pair struct {
		opID string
		at   int64
	}
	entries := make([]pair, 0, len(st.SeenOps))
	for opID, entry := range st.SeenOps {
		if entry.Status == "running" {
			continue
		}
		entries = append(entries, pair{opID: opID, at: entry.At})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].at < entries[j].at })
	excess := len(st.SeenOps) - MaxSeenOpIDs
	for i := 0; i < excess && i < len(entries); i++ {
		delete(st.SeenOps, entries[i].opID)
		changed = true
	}
	return changed
}
