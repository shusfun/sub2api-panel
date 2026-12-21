package upgrade

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
)

func TestCreatePlanRejectsSiteMissingUpgradeCapability(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{
		SiteID:              1,
		SiteKey:             "site_alpha",
		SiteName:            "Alpha",
		Version:             "0.2.29",
		DeviceID:            "dev_1",
		GateOnline:          true,
		MissingCapabilities: []string{"site.upgrade", "upgrade_reason:deploy_unknown"},
	}
	relSrc := fakeReleases{
		releases: []ghrelease.Release{
			{
				Tag: "v0.2.30",
				Assets: []ghrelease.Asset{
					{Name: "sub2api_0.2.30_linux_amd64.tar.gz", Digest: "sha256:" + strings.Repeat("a", 64), URL: "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.30/sub2api_0.2.30_linux_amd64.tar.gz"},
				},
			},
		},
	}
	svc, err := NewService(Options{
		Store:    store,
		Releases: relSrc,
		NowFn:    func() time.Time { return time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	op := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
	_, err = svc.CreatePlan(context.Background(), op, PlanRequest{
		Version: "0.2.30",
		Waves:   [][]string{{"site_alpha"}},
	})
	if err == nil {
		t.Fatal("expected CreatePlan to reject site lacking site.upgrade")
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T: %v", err, err)
	}
	if prob.Status != 400 || !strings.Contains(prob.Fields["waves"], "Alpha") || !strings.Contains(prob.Fields["waves"], "未检测到受支持的部署方式") {
		t.Fatalf("expected clear waves field error, got status=%d fields=%+v", prob.Status, prob.Fields)
	}
}

func TestMissingUpgradeReasonLabelACLRestoreFailed(t *testing.T) {
	got := missingUpgradeReasonLabel([]string{"upgrade_reason:acl_restore_failed"})
	want := "回滚后只读授权未恢复，需重跑 deploy/official-grants-ro.sql"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
