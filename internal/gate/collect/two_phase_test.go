package collect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	officialent "sub2api-panel/official"
)

func TestTwoPhasePrepareCommitNoLossNoDuplicate(t *testing.T) {
	dir := t.TempDir()
	h10 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	h11 := h10.Add(time.Hour)
	now := h10.Add(15 * time.Minute)

	db := &fakeDB{
		usage: []usageFixture{
			{
				id: 1, userID: 7, apiKeyID: 11, groupID: 3, accountID: 100, model: "claude-sonnet-4",
				inputTokens: 100, outputTokens: 50, totalCost: 1.0, actualCost: 1.5,
				createdAt: h10.Add(5 * time.Minute),
			},
		},
	}

	svc, err := New(Config{
		OfficialDB:      officialent.NewClient(officialent.Driver(db)),
		DataDir:         dir,
		DeployMode:      "docker",
		VersionProvider: func(context.Context) (string, error) { return "0.2.25", nil },
		Now:             func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	stateFile := filepath.Join(dir, stateFileName)

	// 1. Prepare produces report without writing cursor file or mutating committed cursor.
	rep1, tok1, err := svc.Prepare(context.Background())
	if err != nil || tok1 == 0 || !rep1.HasChanges() {
		t.Fatalf("expected pending report, got tok=%d err=%v rep=%+v", tok1, err, rep1)
	}
	if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cursor state must NOT be persisted before Commit, got err=%v", err)
	}
	if svc.cursor.UsageLogID != 0 {
		t.Fatalf("committed cursor must stay 0 before Commit, got %d", svc.cursor.UsageLogID)
	}
	queriesBeforeRetry := len(db.queries)

	// 2. Repeating Prepare before Commit returns the exact same report & token with zero DB re-reads.
	repRetry, tokRetry, err := svc.Prepare(context.Background())
	if err != nil || tokRetry != tok1 || repRetry.Cursor == nil || repRetry.Cursor.UsageLogID != 1 {
		t.Fatalf("expected identical pending retry, got tok=%d err=%v cursor=%+v", tokRetry, err, repRetry.Cursor)
	}
	if len(db.queries) != queriesBeforeRetry {
		t.Fatalf("retry Prepare should reuse pending batch without re-querying DB")
	}

	// 3. Stale/invalid commit token fails closed.
	if err := svc.Commit(tok1 + 99); !errors.Is(err, ErrInvalidCommitToken) {
		t.Fatalf("expected ErrInvalidCommitToken, got %v", err)
	}

	// 4. Abort discards pending without advancing cursor.
	svc.Abort(tok1)
	if svc.cursor.UsageLogID != 0 {
		t.Fatalf("Abort must not advance cursor, got %d", svc.cursor.UsageLogID)
	}
	if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Abort must not persist cursor")
	}

	// 5. Re-prepare fetches same row again (no loss), Commit advances cursor atomically.
	rep2, tok2, err := svc.Prepare(context.Background())
	if err != nil || tok2 == 0 || len(rep2.UsageBuckets) != 1 || rep2.UsageBuckets[0].TotalCostMicros != 1_000_000 {
		t.Fatalf("expected row re-collected after Abort, got tok=%d err=%v buckets=%+v", tok2, err, rep2.UsageBuckets)
	}
	if err := svc.Commit(tok2); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if svc.cursor.UsageLogID != 1 {
		t.Fatalf("expected committed cursor=1, got %d", svc.cursor.UsageLogID)
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Fatalf("expected persisted cursor state after Commit: %v", err)
	}

	// 6. Idle Prepare returns empty report with token=0 and zero writes.
	statBefore, _ := os.Stat(stateFile)
	repIdle, tokIdle, err := svc.Prepare(context.Background())
	if err != nil || tokIdle != 0 || repIdle.HasChanges() {
		t.Fatalf("expected idle empty report, got tok=%d err=%v rep=%+v", tokIdle, err, repIdle)
	}
	statAfter, _ := os.Stat(stateFile)
	if !statBefore.ModTime().Equal(statAfter.ModTime()) {
		t.Fatalf("idle Prepare must not rewrite cursor file")
	}

	// 7. Hour sealing is deferred until Commit so a failed heartbeat never drops a sealed bucket.
	now = h11.Add(2 * time.Minute)
	repSeal, tokSeal, err := svc.Prepare(context.Background())
	if err != nil || tokSeal == 0 || len(repSeal.UsageBuckets) != 1 || !repSeal.UsageBuckets[0].Sealed {
		t.Fatalf("expected sealed bucket for h10, got tok=%d err=%v buckets=%+v", tokSeal, err, repSeal.UsageBuckets)
	}
	// Abort simulates heartbeat failure; bucket must remain open in svc.agg.
	svc.Abort(tokSeal)
	repSeal2, tokSeal2, err := svc.Prepare(context.Background())
	if err != nil || tokSeal2 == 0 || len(repSeal2.UsageBuckets) != 1 || !repSeal2.UsageBuckets[0].Sealed {
		t.Fatalf("sealed bucket was lost after Abort: tok=%d err=%v buckets=%+v", tokSeal2, err, repSeal2.UsageBuckets)
	}
	if err := svc.Commit(tokSeal2); err != nil {
		t.Fatalf("Commit sealed bucket failed: %v", err)
	}

	// After committing the sealed bucket, subsequent Prepare is empty (no duplicate seal).
	repEmpty, tokEmpty, err := svc.Prepare(context.Background())
	if err != nil || tokEmpty != 0 || repEmpty.HasChanges() {
		t.Fatalf("expected no duplicate sealed bucket after Commit, got tok=%d err=%v rep=%+v", tokEmpty, err, repEmpty)
	}
}
