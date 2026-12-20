package exec

import (
	"encoding/json"
	"sort"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	// MaxIdempotencyEntries bounds memory consumed by completed op_id records.
	MaxIdempotencyEntries = 4096
	// IdempotencyRetention bounds how long completed op_ids suppress replays.
	IdempotencyRetention = 48 * time.Hour
)

// IdempotencyRecord captures the outcome of a previously seen op_id.
// ReplayResult MUST already have one-time secrets (API keys, redeem codes) stripped.
type IdempotencyRecord struct {
	InFlight     bool
	ReplayResult json.RawMessage
	Err          *fleetproto.CommandError
	At           time.Time
}

// IdempotencyStore guards executor side effects against duplicate op_id execution.
type IdempotencyStore interface {
	TryAcquire(opID string) (existing IdempotencyRecord, acquired bool)
	Complete(opID string, replayResult json.RawMessage, err *fleetproto.CommandError)
}

// MemoryIdempotencyStore is a bounded, thread-safe in-memory IdempotencyStore.
type MemoryIdempotencyStore struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]IdempotencyRecord
}

// NewMemoryIdempotencyStore returns a bounded in-memory IdempotencyStore.
func NewMemoryIdempotencyStore(now func() time.Time) *MemoryIdempotencyStore {
	if now == nil {
		now = time.Now
	}
	return &MemoryIdempotencyStore{
		now:     now,
		entries: make(map[string]IdempotencyRecord),
	}
}

// TryAcquire reserves opID for execution, or returns the prior/in-flight record.
func (s *MemoryIdempotencyStore) TryAcquire(opID string) (IdempotencyRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.pruneLocked(now)

	if existing, ok := s.entries[opID]; ok {
		return existing, false
	}
	s.entries[opID] = IdempotencyRecord{
		InFlight: true,
		At:       now,
	}
	return IdempotencyRecord{}, true
}

// Complete finalizes opID with a secret-free replay payload or controlled error.
func (s *MemoryIdempotencyStore) Complete(opID string, replayResult json.RawMessage, err *fleetproto.CommandError) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	var cp json.RawMessage
	if len(replayResult) > 0 {
		cp = append(json.RawMessage(nil), replayResult...)
	}
	var errCopy *fleetproto.CommandError
	if err != nil {
		e := *err
		errCopy = &e
	}
	s.entries[opID] = IdempotencyRecord{
		InFlight:     false,
		ReplayResult: cp,
		Err:          errCopy,
		At:           now,
	}
	s.pruneLocked(now)
}

func (s *MemoryIdempotencyStore) pruneLocked(now time.Time) {
	if len(s.entries) == 0 {
		return
	}
	cutoff := now.Add(-IdempotencyRetention)
	for opID, rec := range s.entries {
		if !rec.InFlight && rec.At.Before(cutoff) {
			delete(s.entries, opID)
		}
	}
	if len(s.entries) <= MaxIdempotencyEntries {
		return
	}
	type item struct {
		opID string
		at   time.Time
	}
	completed := make([]item, 0, len(s.entries))
	for opID, rec := range s.entries {
		if !rec.InFlight {
			completed = append(completed, item{opID: opID, at: rec.At})
		}
	}
	sort.Slice(completed, func(i, j int) bool { return completed[i].at.Before(completed[j].at) })
	excess := len(s.entries) - MaxIdempotencyEntries
	for i := 0; i < excess && i < len(completed); i++ {
		delete(s.entries, completed[i].opID)
	}
}
