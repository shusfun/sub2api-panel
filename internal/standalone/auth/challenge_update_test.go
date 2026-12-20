package auth

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
)

// A challenge consumed by Take must not be recreated by a concurrent Update.
func TestChallengeUpdateDoesNotResurrectConsumedChallenge(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	for _, tc := range []struct {
		name string
		kv   platform.KV
	}{{"redis", newFakeKV()}, {"memory", nil}} {
		t.Run(tc.name, func(t *testing.T) {
			store := newChallengeStore(tc.kv, platform.NewSecretBox("challenge-update-test-secret-0123456789"), func() time.Time { return now })
			payload := challengePayload{Kind: "oauth_email", Provider: "dingtalk", ExpiresNano: now.Add(4 * time.Minute).UnixNano()}
			id, err := store.Save(ctx, payload)
			if err != nil {
				t.Fatalf("save: %v", err)
			}
			if _, err := store.Take(ctx, id, "oauth_email"); err != nil {
				t.Fatalf("take: %v", err)
			}
			if err := store.Update(ctx, id, payload); err == nil {
				t.Fatalf("update of consumed challenge must fail")
			}
			if _, err := store.Peek(ctx, id, "oauth_email"); err == nil {
				t.Fatalf("consumed challenge was resurrected by update")
			}
		})
	}
}
