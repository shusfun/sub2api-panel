package testkit

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

func standaloneSubscriptionsPayload(userID int64) []map[string]any {
	now := time.Now().UTC()
	return []map[string]any{
		{
			"id":                11,
			"user_id":           userID,
			"group_id":          9,
			"starts_at":         now.AddDate(0, 0, -10).Format(time.RFC3339),
			"expires_at":        now.AddDate(0, 0, 20).Format(time.RFC3339),
			"status":            "active",
			"daily_usage_usd":   1.85,
			"weekly_usage_usd":  8.40,
			"monthly_usage_usd": 14.20,
			"created_at":        now.AddDate(0, 0, -10).Format(time.RFC3339),
			"updated_at":        now.Format(time.RFC3339),
			"group":             standaloneGroupSummary(9),
		},
	}
}

func standaloneSubscriptionProgressPayload(userID int64) []map[string]any {
	subs := standaloneSubscriptionsPayload(userID)
	now := time.Now().UTC()
	return []map[string]any{
		{
			"subscription": subs[0],
			"progress": map[string]any{
				"id":              11,
				"group_name":      "Anthropic 编码直连池",
				"expires_at":      now.AddDate(0, 0, 20).Format(time.RFC3339),
				"expires_in_days": 20,
				"daily":           map[string]any{"limit_usd": 10.0, "used_usd": 1.85, "remaining_usd": 8.15, "percentage": 18.5},
				"weekly":          map[string]any{"limit_usd": 50.0, "used_usd": 8.40, "remaining_usd": 41.60, "percentage": 16.8},
				"monthly":         map[string]any{"limit_usd": 150.0, "used_usd": 14.20, "remaining_usd": 135.80, "percentage": 9.5},
			},
		},
	}
}

func standaloneGroupsPayload() []map[string]any {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	dailyLim := 10.0
	return []map[string]any{
		{
			"id":                8,
			"name":              "OpenAI 主力池",
			"description":       "按量计费标准分组",
			"platform":          "openai",
			"rate_multiplier":   1.0,
			"is_exclusive":      false,
			"status":            "active",
			"subscription_type": "standard",
			"rpm_limit":         60,
			"created_at":        nowStr,
			"updated_at":        nowStr,
		},
		{
			"id":                9,
			"name":              "Anthropic 编码直连池",
			"description":       "订阅制高稳定编码通道",
			"platform":          "anthropic",
			"rate_multiplier":   0.25,
			"is_exclusive":      false,
			"status":            "active",
			"subscription_type": "subscription",
			"daily_limit_usd":   &dailyLim,
			"rpm_limit":         40,
			"created_at":        nowStr,
			"updated_at":        nowStr,
		},
	}
}

func standaloneChannelsPayload() []map[string]any {
	return []map[string]any{
		{
			"name":        "预览直连通道",
			"description": "单站预览环境内置渠道",
			"platforms": []map[string]any{
				{
					"platform": "openai",
					"groups": []map[string]any{
						{"id": 8, "name": "OpenAI 主力池", "platform": "openai", "subscription_type": "standard", "rate_multiplier": 1.0},
					},
					"supported_models": []map[string]any{
						{"name": "gpt-5.4", "platform": "openai", "pricing": map[string]any{"input_price": 0.000005, "output_price": 0.000015, "intervals": []any{}}},
					},
				},
				{
					"platform": "anthropic",
					"groups": []map[string]any{
						{"id": 9, "name": "Anthropic 编码直连池", "platform": "anthropic", "subscription_type": "subscription", "rate_multiplier": 0.25},
					},
					"supported_models": []map[string]any{
						{"name": "claude-sonnet-4-6", "platform": "anthropic", "pricing": map[string]any{"input_price": 0.000003, "output_price": 0.000015, "intervals": []any{}}},
					},
				},
			},
		},
	}
}

func standaloneModelPlazaPayload() map[string]any {
	return map[string]any{
		"description": "单站预览模型价目表",
		"groups": []map[string]any{
			{
				"id":                8,
				"name":              "OpenAI 主力池",
				"description":       "按量计费标准分组",
				"platform":          "openai",
				"subscription_type": "standard",
				"rate_multiplier":   1.0,
				"models": []map[string]any{
					{
						"name":     "gpt-5.4",
						"platform": "openai",
						"pricing":  map[string]any{"input_price": 0.000005, "output_price": 0.000015, "intervals": []any{}},
						"official_pricing": map[string]any{
							"input_price":  0.000005,
							"output_price": 0.000015,
						},
					},
				},
			},
			{
				"id":                9,
				"name":              "Anthropic 编码直连池",
				"description":       "订阅制高稳定编码通道",
				"platform":          "anthropic",
				"subscription_type": "subscription",
				"rate_multiplier":   0.25,
				"models": []map[string]any{
					{
						"name":     "claude-sonnet-4-6",
						"platform": "anthropic",
						"pricing":  map[string]any{"input_price": 0.000003, "output_price": 0.000015, "intervals": []any{}},
						"official_pricing": map[string]any{
							"input_price":  0.000003,
							"output_price": 0.000015,
						},
					},
				},
			},
		},
	}
}

// seedStandalonePreviewSite ensures the single local site (site-caowo) and its
// Gate device exist in the database without adding extra fleet sites.
func seedStandalonePreviewSite(ctx context.Context, db *ent.Client) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	nowUnix := now.Unix()
	spec := previewSiteSpecs()[0]
	row, err := db.Site.Query().Where(site.SiteKeyEQ(spec.siteKey)).Only(ctx)
	if ent.IsNotFound(err) {
		row, err = db.Site.Create().
			SetSiteKey(spec.siteKey).SetName(spec.name).SetDomain(spec.domain).SetRegion(spec.region).
			SetTags(spec.tags).SetDeployMode("standalone").SetSub2apiVersion(spec.sub2apiVersion).
			SetHealthStatus(spec.healthStatus).SetHealthError(spec.healthError).SetLastHealthAt(nowUnix).
			SetGatewayErrorRatePpm(spec.errorRatePPM).SetGatewayLatencyMs(spec.latencyMS).
			SetConfigDriftCount(0).SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("seed standalone site %s: %w", spec.siteKey, err)
		}
		store := fleetstore.NewEntStore(db)
		_, _ = store.UpsertSiteGroups(ctx, int64(row.ID), []fleetstore.SiteGroupRecord{
			{GroupID: 8, Name: "OpenAI 主力池", Platform: "openai", RateMicros: 1_000_000, Status: "active"},
			{GroupID: 9, Name: "Anthropic 编码直连池", Platform: "anthropic", RateMicros: 250_000, Status: "active"},
		}, nowUnix)
	} else if err != nil {
		return fmt.Errorf("query standalone site %s: %w", spec.siteKey, err)
	}

	dev, err := db.GateDevice.Query().Where(gatedevice.DeviceIDEQ(spec.deviceID)).Only(ctx)
	wantPub := previewDevicePublicKey(spec.deviceID)
	if ent.IsNotFound(err) {
		_, err = db.GateDevice.Create().
			SetDeviceID(spec.deviceID).SetSiteKey(spec.siteKey).SetName(spec.name).
			SetPublicKey(wantPub).SetStatus(gatedevice.StatusActive).
			SetVersion(previewGateVersion).SetArch(previewGateArch).SetHostname(spec.hostname).
			SetCenterURL("http://" + browserFixtureAddr).SetDeployMode("standalone").
			SetSub2apiVersion(spec.sub2apiVersion).SetLastSeenAt(nowUnix).
			SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("seed standalone gate device %s: %w", spec.deviceID, err)
		}
		return seedPreviewBalanceSources(ctx, db, map[string]int64{spec.siteKey: int64(row.ID)}, now)
	}
	if err != nil {
		return fmt.Errorf("query standalone gate device %s: %w", spec.deviceID, err)
	}
	if dev.PublicKey == wantPub && dev.Status == gatedevice.StatusActive {
		return seedPreviewBalanceSources(ctx, db, map[string]int64{spec.siteKey: int64(row.ID)}, now)
	}
	if err := db.GateDevice.UpdateOneID(dev.ID).
		SetPublicKey(wantPub).
		SetStatus(gatedevice.StatusActive).
		SetUpdatedAt(nowUnix).
		Exec(ctx); err != nil {
		return err
	}
	return seedPreviewBalanceSources(ctx, db, map[string]int64{spec.siteKey: int64(row.ID)}, now)
}

func configureStandalonePreview(t testing.TB, f *fixture, frontend http.Handler, previewKV platform.KV, origin, secret string) (*standaloneOfficialMock, error) {
	t.Helper()
	mock := newStandaloneOfficialMock(func(w http.ResponseWriter, r *http.Request) {
		f.serveUpstream(t, w, r)
	})
	officialSrv := httptest.NewServer(mock)
	t.Cleanup(officialSrv.Close)

	officialClient, err := official.NewClient(officialSrv.URL)
	if err != nil {
		return nil, fmt.Errorf("init standalone official client: %w", err)
	}
	f.upstreamURL = officialSrv.URL
	f.panel.Role = core.DeployRoleStandalone
	f.panel.Origin = origin
	f.panel.Official = officialSrv.URL
	f.panel.OfficialClient = officialClient
	f.panel.KV = previewKV
	f.panel.DevAccounts = nil
	f.panel.Setup = false
	f.panel.StandaloneSessions = standalone.NewSessionManager(f.panel.Database, platform.NewSecretBox(secret), officialClient)
	f.panel.SetStandaloneSiteKey(previewSingleSiteKey)
	if f.panel.Database != nil {
		if err := seedStandalonePreviewSite(context.Background(), f.panel.Database); err != nil {
			return nil, err
		}
	}
	f.app = router.NewHandlerWithGateHub(f.panel, frontend, f.panel.GateHub)
	return mock, nil
}
