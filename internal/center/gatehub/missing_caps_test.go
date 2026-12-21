package gatehub

import (
	"context"
	"reflect"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
)

type countingDeviceStore struct {
	*memStore
	devWrites int
}

func (c *countingDeviceStore) UpdateDeviceSnapshot(ctx context.Context, d DeviceRecord) error {
	c.devWrites++
	return c.memStore.UpdateDeviceSnapshot(ctx, d)
}

func TestHeartbeatPersistsMissingCapabilitiesOnlyOnChange(t *testing.T) {
	base := newMemStore()
	store := &countingDeviceStore{memStore: base}
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	base.sites["site-caps"] = SiteRecord{ID: 1, SiteKey: "site-caps", Name: "Caps", HealthStatus: "healthy", CreatedAt: now.Unix(), UpdatedAt: now.Unix()}
	base.devices["dev-caps"] = DeviceRecord{
		DeviceID:   "dev-caps",
		SiteKey:    "site-caps",
		Name:       "gate-1",
		Status:     "active",
		Version:    "1.0.0",
		LastSeenAt: now.Unix(),
		CreatedAt:  now.Unix(),
		UpdatedAt:  now.Unix(),
	}

	hub, err := NewHub(Options{
		Store:   store,
		DataDir: t.TempDir(),
		Version: "1.0.0",
		NowFn:   func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	makeHB := func(caps []string) fleetproto.Heartbeat {
		hb := fleetproto.Heartbeat{
			Protocol:            fleetproto.HeartbeatProtocol,
			Full:                true,
			Version:             "1.0.0",
			MissingCapabilities: caps,
		}
		d, derr := fleetproto.HeartbeatDigest(hb)
		if derr != nil {
			t.Fatal(derr)
		}
		hb.Digest = d
		return hb
	}

	// First full heartbeat persists canonical sorted missing capabilities.
	dev := base.devices["dev-caps"]
	hb1 := makeHB([]string{"site.upgrade", "upgrade_reason:deploy_unknown"})
	if err := hub.applyFullSnapshot(context.Background(), &dev, hb1, now.Unix()); err != nil {
		t.Fatal(err)
	}
	if store.devWrites != 1 {
		t.Fatalf("expected 1 device write on initial caps, got %d", store.devWrites)
	}
	got := base.devices["dev-caps"].MissingCapabilities
	want := []string{"site.upgrade", "upgrade_reason:deploy_unknown"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted caps mismatch: got %v want %v", got, want)
	}

	// Identical caps (different order) must perform zero DB writes.
	dev = base.devices["dev-caps"]
	hbSame := makeHB([]string{"upgrade_reason:deploy_unknown", "site.upgrade"})
	if err := hub.applyFullSnapshot(context.Background(), &dev, hbSame, now.Unix()+30); err != nil {
		t.Fatal(err)
	}
	if store.devWrites != 1 {
		t.Fatalf("expected zero additional writes for unchanged caps, got %d", store.devWrites)
	}

	// Clearing caps triggers exactly 1 DB write.
	dev = base.devices["dev-caps"]
	hbCleared := makeHB(nil)
	if err := hub.applyFullSnapshot(context.Background(), &dev, hbCleared, now.Unix()+60); err != nil {
		t.Fatal(err)
	}
	if store.devWrites != 2 {
		t.Fatalf("expected 2 total writes after caps cleared, got %d", store.devWrites)
	}
	if len(base.devices["dev-caps"].MissingCapabilities) != 0 {
		t.Fatalf("expected empty caps after clear, got %v", base.devices["dev-caps"].MissingCapabilities)
	}
}
