package observe

import (
	"testing"
	"time"
)

func TestOrphanProbeExpiryHelpers(t *testing.T) {
	now := time.Date(2026, 11, 29, 2, 30, 0, 0, time.UTC)

	if !isExpiredOrphanProbeKey("panel-ephemeral-probe-abcd", now.Add(-time.Minute).Format(time.RFC3339), "", now) {
		t.Fatal("expected expired probe key to be cleaned")
	}
	if isExpiredOrphanProbeKey("panel-ephemeral-probe-abcd", now.Add(5*time.Minute).Format(time.RFC3339), "", now) {
		t.Fatal("expected unexpired probe key to be kept")
	}
	if isExpiredOrphanProbeKey("user-key-1", now.Add(-time.Hour).Format(time.RFC3339), "", now) {
		t.Fatal("expected non-probe key to be untouched")
	}

	if !isExpiredOrphanProbeGroup("panel-probe-acc-12-abc", now.Add(-25*time.Minute).Format(time.RFC3339), now) {
		t.Fatal("expected stale probe group to be cleaned")
	}
	if isExpiredOrphanProbeGroup("panel-probe-acc-12-abc", now.Add(-5*time.Minute).Format(time.RFC3339), now) {
		t.Fatal("expected fresh probe group to be kept")
	}
	if isExpiredOrphanProbeGroup("production-group", now.Add(-time.Hour).Format(time.RFC3339), now) {
		t.Fatal("expected normal group to be untouched")
	}
}
