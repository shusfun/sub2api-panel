package exec

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sub2api-panel/internal/fleetproto"
)

// TestOfflineDevSnapshotComposeUpgrade runs a real same-version (0.2.30 -> 0.2.30)
// backup -> compose up -d -> health check cycle against deploy/dev-snapshot/.
// Disabled by default; enable explicitly with PANEL_RUN_SNAPSHOT_UPGRADE_TEST=1.
func TestOfflineDevSnapshotComposeUpgrade(t *testing.T) {
	if os.Getenv("PANEL_RUN_SNAPSHOT_UPGRADE_TEST") != "1" {
		t.Skip("set PANEL_RUN_SNAPSHOT_UPGRADE_TEST=1 to run offline dev-snapshot compose upgrade test")
	}
	snapshotDir := strings.TrimSpace(os.Getenv("PANEL_SNAPSHOT_DIR"))
	if snapshotDir == "" {
		var err error
		snapshotDir, err = filepath.Abs(filepath.Join("..", "..", "..", "deploy", "dev-snapshot"))
		if err != nil {
			t.Fatal(err)
		}
	}
	composeFile := filepath.Join(snapshotDir, "compose.yaml")
	if _, err := os.Stat(composeFile); err != nil {
		t.Fatalf("dev-snapshot compose.yaml missing: %v", err)
	}
	envFile := filepath.Join(snapshotDir, ".runtime", "snapshot.env")
	if _, err := os.Stat(envFile); err != nil {
		envFile = ""
	}

	runner := NewHostUpgradeRunner(HostUpgradeRunnerOptions{
		DataDir:                     t.TempDir(),
		OfficialURL:                 "http://127.0.0.1:28747",
		ComposeEnvFile:              envFile,
		SkipPullForLocalCompose:     true,
		SkipDownloadForLocalCompose: true,
	})
	deps := SiteExecutorDeps{
		UpgradeRunner: runner,
		DetectOptions: DetectOptions{
			ComposeDirs: []string{snapshotDir},
		},
		CurrentVersion: func() string { return "0.2.30" },
	}
	execFn := newSiteUpgradeExecutor(deps)
	payload, _ := json.Marshal(SiteUpgradePayload{
		PlanID:                  "upg_snapshot_offline",
		Version:                 "0.2.30",
		AssetSHA256:             strings.Repeat("0", 64),
		URLs:                    []string{"https://localhost.invalid/offline.tar.gz"},
		HealthTimeoutSec:        60,
		MaxDBRollbackTimeoutSec: 3600,
	})
	raw, err := execFn(context.Background(), fleetproto.CommandEnvelope{Payload: payload})
	if err != nil {
		t.Fatalf("offline snapshot upgrade failed: %v (%s)", err, string(raw))
	}
	var res SiteUpgradeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if !res.Health.Healthy || res.Health.Version != "0.2.30" || res.BackupRef == "" {
		t.Fatalf("unexpected snapshot upgrade result: %+v", res)
	}
}
