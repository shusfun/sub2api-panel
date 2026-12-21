package fleetproto

import (
	"math"
	"testing"
	"time"
)

func TestValidateOpsRealtimeSampleAndDigest(t *testing.T) {
	now := time.Now().UTC()
	s1 := &OpsRealtimeSample{
		ObservedAt: now,
		Enabled:    true,
		QPS:        OpsRateSample{Current: 2.5, Peak: 8.0, Avg: 2.0},
		TPS:        OpsRateSample{Current: 500, Peak: 1200, Avg: 400},
		Platforms:  []OpsPlatformSample{{Platform: "openai", CurrentInUse: 3, MaxCapacity: 10, LoadPercentage: 30}},
	}
	if err := ValidateOpsRealtimeSample(s1, now); err != nil {
		t.Fatalf("expected valid sample, got %v", err)
	}
	s2 := *s1
	s2.ObservedAt = now.Add(10 * time.Second)
	if OpsSampleDigest(s1) != OpsSampleDigest(&s2) {
		t.Fatal("expected OpsSampleDigest to ignore ObservedAt")
	}

	t.Run("rejects stale timestamp", func(t *testing.T) {
		bad := *s1
		bad.ObservedAt = now.Add(-3 * time.Minute)
		if ValidateOpsRealtimeSample(&bad, now) == nil {
			t.Fatal("expected stale timestamp rejection")
		}
	})
	t.Run("rejects non-finite rate", func(t *testing.T) {
		bad := *s1
		bad.QPS.Current = math.NaN()
		if ValidateOpsRealtimeSample(&bad, now) == nil {
			t.Fatal("expected NaN rejection")
		}
	})
	t.Run("rejects negative counter", func(t *testing.T) {
		bad := *s1
		bad.ErrorCountTotal = -1
		if ValidateOpsRealtimeSample(&bad, now) == nil {
			t.Fatal("expected negative counter rejection")
		}
	})
	t.Run("rejects oversized platform slice", func(t *testing.T) {
		bad := *s1
		bad.Platforms = make([]OpsPlatformSample, MaxOpsPlatforms+1)
		if ValidateOpsRealtimeSample(&bad, now) == nil {
			t.Fatal("expected slice overflow rejection")
		}
	})
}
