package testkit

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorrole"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type previewSiteSpec struct {
	siteKey, name, domain, region, deployMode, sub2apiVersion string
	tags                                                      []string
	healthStatus, healthError, deviceID, hostname             string
	errorRatePPM, latencyMS                                   int64
	driftCount                                                int
	online                                                    bool
}

type previewAccountSpec struct {
	siteKey, name, platform, accountType, status, upstreamHost string
	accountID, groupID, rateMicros                             int64
	upstreamRate                                               *int64
	official, schedulable, rateSync                            bool
	priority, concurrency                                      int
}

type previewKeySpec struct {
	siteKey, name, prefix, mask, purpose, downstreamName string
	keyID, userID, groupID, quotaMicros, quotaUsed       int64
}

const (
	previewSingleSiteOperatorEmail = "ops-site@example.test"
	previewSingleSiteKey           = "site-caowo"
	previewOfflineSiteKey          = "site-jp-03"
)

func previewOperatorDevAccounts() []core.DevLoginAccount {
	return []core.DevLoginAccount{
		{Label: "站长", Email: "admin@example.test", Password: fixturePassword},
		{Label: "运营", Email: "ops@example.test", Password: fixturePassword},
		{Label: "单站运营", Email: previewSingleSiteOperatorEmail, Password: fixturePassword},
		{Label: "只读", Email: "viewer@example.test", Password: fixturePassword},
	}
}

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func previewDeviceKeyPair(deviceID string) (ed25519.PublicKey, ed25519.PrivateKey) {
	seed := sha256.Sum256([]byte("preview-gate-device:" + deviceID))
	priv := ed25519.NewKeyFromSeed(seed[:])
	pub := priv.Public().(ed25519.PublicKey)
	return pub, priv
}

func previewDevicePublicKey(deviceID string) string {
	pub, _ := previewDeviceKeyPair(deviceID)
	return base64.StdEncoding.EncodeToString(pub)
}

func previewSiteSpecs() []previewSiteSpec {
	return []previewSiteSpec{
		{
			siteKey: "site-caowo", name: "caowo.fun", domain: "caowo.fun", region: "ap-east",
			tags: []string{"主力", "生产"}, deployMode: "standalone", sub2apiVersion: "0.2.23",
			healthStatus: "ok", errorRatePPM: 1800, latencyMS: 420,
			deviceID: "gate-caowo-01", hostname: "caowo-main-01", online: true,
		},
		{
			siteKey: "site-hk-01", name: "hk-01.example", domain: "hk-01.example", region: "hk",
			tags: []string{"生产", "亚太"}, deployMode: "gate", sub2apiVersion: "0.2.24",
			healthStatus: "ok", errorRatePPM: 950, latencyMS: 360,
			deviceID: "gate-hk-01", hostname: "hk-edge-01", online: true,
		},
		{
			siteKey: "site-sg-02", name: "sg-02.example", domain: "sg-02.example", region: "sg",
			tags: []string{"生产", "灰度"}, deployMode: "gate", sub2apiVersion: "0.2.22",
			healthStatus: "warn", healthError: "配置与默认模板存在 2 项偏差", errorRatePPM: 6400, latencyMS: 780, driftCount: 2,
			deviceID: "gate-sg-02", hostname: "sg-edge-02", online: true,
		},
		{
			siteKey: previewOfflineSiteKey, name: "jp-03.example", domain: "jp-03.example", region: "jp",
			tags: []string{"旧版", "待迁移"}, deployMode: "gate", sub2apiVersion: "0.2.19",
			healthStatus: "bad", healthError: "版本低于 0.2.22，不支持自动升级", errorRatePPM: 12500, latencyMS: 1120,
			deviceID: "gate-jp-03", hostname: "jp-legacy-03", online: false,
		},
	}
}

func seedFleetPreview(ctx context.Context, db *ent.Client, _ *platform.SecretBox) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	nowUnix := now.Unix()
	if err := platform.EnsureDefaultRoles(ctx, db, now); err != nil {
		return fmt.Errorf("seed default roles: %w", err)
	}
	if err := seedPreviewOperators(ctx, db, nowUnix); err != nil {
		return err
	}
	existingSites, err := db.Site.Query().Count(ctx)
	if err != nil {
		return fmt.Errorf("count sites: %w", err)
	}
	if existingSites > 0 {
		// Converge online preview Gate device public keys and single-site operator grant
		// on already-seeded dev databases without rewriting unrelated data.
		if err := convergePreviewDeviceKeys(ctx, db, nowUnix); err != nil {
			return err
		}
		targetSite, err := db.Site.Query().Where(site.SiteKeyEQ(previewSingleSiteKey)).Only(ctx)
		if err == nil {
			if err := ensurePreviewOperatorSiteGrant(ctx, db, previewSingleSiteOperatorEmail, platform.RoleOperator, int64(targetSite.ID), nowUnix); err != nil {
				return err
			}
			return seedPreviewBalanceSources(ctx, db, map[string]int64{previewSingleSiteKey: int64(targetSite.ID)}, now)
		}
		if !ent.IsNotFound(err) {
			return fmt.Errorf("lookup site %s: %w", previewSingleSiteKey, err)
		}
		return nil
	}

	siteIDByKey, err := seedPreviewSitesAndDevices(ctx, db, nowUnix)
	if err != nil {
		return err
	}
	if targetID, ok := siteIDByKey[previewSingleSiteKey]; ok && targetID > 0 {
		if err := ensurePreviewOperatorSiteGrant(ctx, db, previewSingleSiteOperatorEmail, platform.RoleOperator, targetID, nowUnix); err != nil {
			return err
		}
	}
	store := fleetstore.NewEntStore(db)
	if err := seedPreviewSuppliers(ctx, store, nowUnix); err != nil {
		return err
	}
	if err := seedPreviewCatalog(ctx, store, siteIDByKey, nowUnix); err != nil {
		return err
	}
	if err := seedPreviewUsage(ctx, store, siteIDByKey, now); err != nil {
		return err
	}
	return seedPreviewBalanceSources(ctx, db, siteIDByKey, now)
}

func seedPreviewOperators(ctx context.Context, db *ent.Client, nowUnix int64) error {
	specs := []struct {
		email, displayName, roleCode string
		grantAll                     bool
	}{
		{"admin@example.test", "站长", platform.RoleOwner, false},
		{"ops@example.test", "运营", platform.RoleOperator, true},
		{previewSingleSiteOperatorEmail, "单站运营", platform.RoleOperator, false},
		{"viewer@example.test", "只读", platform.RoleViewer, true},
	}
	var passwordHash string
	for _, spec := range specs {
		existing, err := db.Operator.Query().Where(operator.EmailEQ(spec.email)).Only(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return fmt.Errorf("check operator %s: %w", spec.email, err)
		}
		if err == nil {
			needsUpdate := existing.TotpEnabled ||
				existing.TotpSecretEnc != "" ||
				existing.DisplayName != spec.displayName ||
				existing.Status != operator.StatusActive ||
				string(existing.RoleCode) != spec.roleCode
			if needsUpdate {
				if err := db.Operator.UpdateOneID(existing.ID).
					SetDisplayName(spec.displayName).
					SetStatus(operator.StatusActive).
					SetRoleCode(operator.RoleCode(spec.roleCode)).
					SetTotpEnabled(false).
					SetTotpSecretEnc("").
					SetUpdatedAt(nowUnix).
					Exec(ctx); err != nil {
					return fmt.Errorf("converge operator %s: %w", spec.email, err)
				}
			}
			if spec.grantAll {
				if err := ensurePreviewOperatorSiteGrant(ctx, db, spec.email, spec.roleCode, 0, nowUnix); err != nil {
					return err
				}
			}
			continue
		}
		if passwordHash == "" {
			passwordHash, err = platform.HashPassword(fixturePassword)
			if err != nil {
				return fmt.Errorf("hash preview password: %w", err)
			}
		}
		op, err := db.Operator.Create().
			SetEmail(spec.email).
			SetDisplayName(spec.displayName).
			SetPasswordHash(passwordHash).
			SetTotpSecretEnc("").
			SetTotpEnabled(false).
			SetStatus(operator.StatusActive).
			SetRoleCode(operator.RoleCode(spec.roleCode)).
			SetCreatedAt(nowUnix).
			SetUpdatedAt(nowUnix).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("create operator %s: %w", spec.email, err)
		}
		if !spec.grantAll {
			continue
		}
		if _, err := db.OperatorSiteGrant.Create().
			SetOperatorID(int64(op.ID)).
			SetRoleCode(operatorsitegrant.RoleCode(operatorrole.Code(spec.roleCode))).
			SetSiteID(0).
			SetCreatedAt(nowUnix).
			Save(ctx); err != nil {
			return fmt.Errorf("create grant for %s: %w", spec.email, err)
		}
	}
	return nil
}

// ensurePreviewOperatorSiteGrant converges an operator's site grants to exactly
// one (roleCode, siteID) grant, performing zero DB writes when already converged.
func ensurePreviewOperatorSiteGrant(ctx context.Context, db *ent.Client, email, roleCode string, siteID int64, nowUnix int64) error {
	op, err := db.Operator.Query().Where(operator.EmailEQ(email)).Only(ctx)
	if err != nil {
		return fmt.Errorf("lookup operator %s for grant: %w", email, err)
	}
	grants, err := db.OperatorSiteGrant.Query().
		Where(operatorsitegrant.OperatorIDEQ(int64(op.ID))).
		All(ctx)
	if err != nil {
		return fmt.Errorf("list grants for %s: %w", email, err)
	}
	if len(grants) == 1 && grants[0].SiteID == siteID && string(grants[0].RoleCode) == roleCode {
		return nil
	}
	if _, err := db.OperatorSiteGrant.Delete().
		Where(operatorsitegrant.OperatorIDEQ(int64(op.ID))).
		Exec(ctx); err != nil {
		return fmt.Errorf("clear stale grants for %s: %w", email, err)
	}
	if _, err := db.OperatorSiteGrant.Create().
		SetOperatorID(int64(op.ID)).
		SetRoleCode(operatorsitegrant.RoleCode(operatorrole.Code(roleCode))).
		SetSiteID(siteID).
		SetCreatedAt(nowUnix).
		Save(ctx); err != nil {
		return fmt.Errorf("create grant for %s: %w", email, err)
	}
	return nil
}

func convergePreviewDeviceKeys(ctx context.Context, db *ent.Client, nowUnix int64) error {
	for _, s := range previewSiteSpecs() {
		if !s.online {
			continue
		}
		dev, err := db.GateDevice.Query().Where(gatedevice.DeviceIDEQ(s.deviceID)).Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				continue
			}
			return fmt.Errorf("lookup gate device %s: %w", s.deviceID, err)
		}
		wantPub := previewDevicePublicKey(s.deviceID)
		if dev.PublicKey == wantPub && dev.Status == gatedevice.StatusActive {
			continue
		}
		if err := db.GateDevice.UpdateOneID(dev.ID).
			SetPublicKey(wantPub).
			SetStatus(gatedevice.StatusActive).
			SetUpdatedAt(nowUnix).
			Exec(ctx); err != nil {
			return fmt.Errorf("converge gate device %s: %w", s.deviceID, err)
		}
	}
	return nil
}

func seedPreviewSitesAndDevices(ctx context.Context, db *ent.Client, nowUnix int64) (map[string]int64, error) {
	specs := previewSiteSpecs()

	siteIDByKey := make(map[string]int64, len(specs))
	for _, s := range specs {
		row, err := db.Site.Query().Where(site.SiteKeyEQ(s.siteKey)).Only(ctx)
		if ent.IsNotFound(err) {
			row, err = db.Site.Create().
				SetSiteKey(s.siteKey).SetName(s.name).SetDomain(s.domain).SetRegion(s.region).
				SetTags(s.tags).SetDeployMode(s.deployMode).SetSub2apiVersion(s.sub2apiVersion).
				SetHealthStatus(s.healthStatus).SetHealthError(s.healthError).SetLastHealthAt(nowUnix).
				SetGatewayErrorRatePpm(s.errorRatePPM).SetGatewayLatencyMs(s.latencyMS).
				SetConfigDriftCount(s.driftCount).SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).
				Save(ctx)
		}
		if err != nil {
			return nil, fmt.Errorf("seed site %s: %w", s.siteKey, err)
		}
		siteIDByKey[s.siteKey] = int64(row.ID)

		lastSeen := nowUnix
		if !s.online {
			lastSeen = nowUnix - int64((2 * time.Hour).Seconds())
		}
		devExists, err := db.GateDevice.Query().Where(gatedevice.DeviceIDEQ(s.deviceID)).Exist(ctx)
		if err != nil {
			return nil, fmt.Errorf("check gate device %s: %w", s.deviceID, err)
		}
		if !devExists {
			if _, err := db.GateDevice.Create().
				SetDeviceID(s.deviceID).SetSiteKey(s.siteKey).SetName(s.name).
				SetPublicKey(previewDevicePublicKey(s.deviceID)).SetStatus(gatedevice.StatusActive).
				SetVersion("0.9.0").SetArch(previewGateArch).SetHostname(s.hostname).
				SetCenterURL("http://" + browserFixtureAddr).SetDeployMode(s.deployMode).
				SetSub2apiVersion(s.sub2apiVersion).SetLastSeenAt(lastSeen).
				SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).
				Save(ctx); err != nil {
				return nil, fmt.Errorf("seed gate device %s: %w", s.deviceID, err)
			}
		}
	}
	return siteIDByKey, nil
}

func seedPreviewSuppliers(ctx context.Context, store *fleetstore.EntStore, nowUnix int64) error {
	suppliers := []fleetstore.SupplierRecord{
		{Host: "relay-alpha.example", DisplayName: "Alpha 中转", Kind: fleetstore.SupplierKindRelay, Note: "主力 Claude / OpenAI 中转上游"},
		{Host: "relay-beta.example", DisplayName: "Beta 备用中转", Kind: fleetstore.SupplierKindRelay, Note: "弹性扩容与备援通道"},
		{Host: "api.anthropic.com", DisplayName: "Anthropic 官号", Kind: fleetstore.SupplierKindOfficial, MonthlyFeeMicros: int64Ptr(200 * fleetstore.MicroScale), BillingDay: intPtr(1), Note: "Claude Max 官方订阅账号"},
	}
	for _, sup := range suppliers {
		if _, err := store.UpsertSupplier(ctx, sup, nowUnix); err != nil {
			return fmt.Errorf("seed supplier %s: %w", sup.Host, err)
		}
	}
	return nil
}

func seedPreviewCatalog(ctx context.Context, store *fleetstore.EntStore, siteIDs map[string]int64, nowUnix int64) error {
	groups := map[string][]fleetstore.SiteGroupRecord{
		"site-caowo": {
			{GroupID: 1, Name: "Claude 旗舰池", Platform: "anthropic", RateMicros: 1_000_000, Status: "active"},
			{GroupID: 2, Name: "OpenAI 编码池", Platform: "openai", RateMicros: 850_000, Status: "active"},
		},
		"site-hk-01": {
			{GroupID: 1, Name: "Claude 高速直连", Platform: "anthropic", RateMicros: 1_050_000, Status: "active"},
			{GroupID: 2, Name: "Gemini 弹性组", Platform: "gemini", RateMicros: 500_000, Status: "active"},
		},
		"site-sg-02": {{GroupID: 1, Name: "OpenAI 均衡组", Platform: "openai", RateMicros: 900_000, Status: "active"}},
		"site-jp-03": {{GroupID: 1, Name: "旧版通用池", Platform: "openai", RateMicros: 1_000_000, Status: "active"}},
	}
	for siteKey, items := range groups {
		if _, err := store.UpsertSiteGroups(ctx, siteIDs[siteKey], items, nowUnix); err != nil {
			return fmt.Errorf("seed groups %s: %w", siteKey, err)
		}
	}

	accounts := previewFleetAccounts()
	accBySite := make(map[int64][]fleetstore.SiteAccountRecord)
	agBySite := make(map[int64][]fleetstore.SiteAccountGroupRecord)
	for _, a := range accounts {
		sid := siteIDs[a.siteKey]
		accBySite[sid] = append(accBySite[sid], fleetstore.SiteAccountRecord{
			SiteID: sid, AccountID: a.accountID, Name: a.name, Platform: a.platform,
			AccountType: a.accountType, Official: a.official, Status: a.status,
			Schedulable: a.schedulable, Priority: a.priority, Concurrency: a.concurrency,
			RateMicros: a.rateMicros, UpstreamRateMicros: a.upstreamRate,
			RateSyncEnabled: a.rateSync, UpstreamHost: strPtr(a.upstreamHost), SiteUpdatedAt: nowUnix,
		})
		agBySite[sid] = append(agBySite[sid], fleetstore.SiteAccountGroupRecord{
			SiteID: sid, AccountID: a.accountID, GroupID: a.groupID, Priority: a.priority,
		})
	}
	for sid, items := range accBySite {
		if _, err := store.UpsertSiteAccounts(ctx, sid, items, nowUnix); err != nil {
			return fmt.Errorf("seed accounts site %d: %w", sid, err)
		}
		if _, err := store.UpsertSiteAccountGroups(ctx, sid, agBySite[sid], nowUnix); err != nil {
			return fmt.Errorf("seed account groups site %d: %w", sid, err)
		}
	}

	users := previewFleetUsers()
	userBySite := make(map[int64][]fleetstore.SiteUserRecord)
	for _, u := range users {
		sid := siteIDs[u.siteKey]
		userBySite[sid] = append(userBySite[sid], fleetstore.SiteUserRecord{
			SiteID: sid, UserID: u.userID, Email: u.email, Username: u.username,
			Role: "user", BalanceMicros: u.balanceMicros, Status: "active",
			Concurrency: u.concurrency, SiteUpdatedAt: nowUnix,
		})
	}
	for sid, items := range userBySite {
		if _, err := store.UpsertSiteUsers(ctx, sid, items, nowUnix); err != nil {
			return fmt.Errorf("seed users site %d: %w", sid, err)
		}
	}

	keys := []previewKeySpec{
		{siteKey: "site-caowo", keyID: 11, userID: 1, groupID: 1, name: "Alice-主用", prefix: "sk-ca", mask: "sk-ca••••a1b2", quotaMicros: 200_000_000, quotaUsed: 68_400_000, purpose: fleetstore.PurposeUser},
		{siteKey: "site-caowo", keyID: 12, userID: 2, groupID: 2, name: "华北渠道-对接", prefix: "sk-ca", mask: "sk-ca••••d3e4", quotaMicros: 800_000_000, quotaUsed: 245_000_000, purpose: fleetstore.PurposeDownstream, downstreamName: "华北渠道"},
		{siteKey: "site-caowo", keyID: 13, userID: 3, groupID: 1, name: "巡检与内测", prefix: "sk-ca", mask: "sk-ca••••f5g6", quotaMicros: 100_000_000, quotaUsed: 18_200_000, purpose: fleetstore.PurposeSelf},
		{siteKey: "site-hk-01", keyID: 21, userID: 1, groupID: 1, name: "Alice-HK", prefix: "sk-hk", mask: "sk-hk••••11aa", quotaMicros: 150_000_000, quotaUsed: 41_500_000, purpose: fleetstore.PurposeUser},
		{siteKey: "site-hk-01", keyID: 22, userID: 2, groupID: 2, name: "星河-下游", prefix: "sk-hk", mask: "sk-hk••••22bb", quotaMicros: 500_000_000, quotaUsed: 132_000_000, purpose: fleetstore.PurposeDownstream, downstreamName: "星河工作室"},
		{siteKey: "site-sg-02", keyID: 31, userID: 1, groupID: 1, name: "Carol-SG", prefix: "sk-sg", mask: "sk-sg••••33cc", quotaMicros: 120_000_000, quotaUsed: 29_100_000, purpose: fleetstore.PurposeUser},
		{siteKey: "site-sg-02", keyID: 32, userID: 2, groupID: 1, name: "SG-自用压测", prefix: "sk-sg", mask: "sk-sg••••44dd", quotaMicros: 60_000_000, quotaUsed: 9_600_000, purpose: fleetstore.PurposeSelf},
		{siteKey: "site-jp-03", keyID: 41, userID: 1, groupID: 1, name: "JP-旧业务", prefix: "sk-jp", mask: "sk-jp••••55ee", quotaMicros: 80_000_000, quotaUsed: 14_300_000, purpose: fleetstore.PurposeUser},
	}
	keyBySite := make(map[int64][]fleetstore.SiteAPIKeyRecord)
	for _, k := range keys {
		sid := siteIDs[k.siteKey]
		keyBySite[sid] = append(keyBySite[sid], fleetstore.SiteAPIKeyRecord{
			SiteID: sid, KeyID: k.keyID, UserID: k.userID, Name: k.name,
			Prefix: k.prefix, Mask: k.mask, GroupID: int64Ptr(k.groupID),
			Status: "active", QuotaMicros: k.quotaMicros, QuotaUsedMicros: k.quotaUsed,
		})
		if _, err := store.UpsertKeyPurpose(ctx, fleetstore.KeyPurposeRecord{
			SiteID: sid, KeyID: k.keyID, Purpose: k.purpose, DownstreamName: k.downstreamName,
		}, nowUnix); err != nil {
			return fmt.Errorf("seed key purpose %s/%d: %w", k.siteKey, k.keyID, err)
		}
	}
	for sid, items := range keyBySite {
		if _, err := store.UpsertSiteAPIKeys(ctx, sid, items, nowUnix); err != nil {
			return fmt.Errorf("seed api keys site %d: %w", sid, err)
		}
	}
	return nil
}

func previewFleetAccounts() []previewAccountSpec {
	return []previewAccountSpec{
		{siteKey: "site-caowo", accountID: 101, name: "Alpha-Claude-主号", platform: "anthropic", accountType: "apikey", status: "active", schedulable: true, priority: 10, concurrency: 20, rateMicros: 420_000, upstreamRate: int64Ptr(420_000), rateSync: true, upstreamHost: "relay-alpha.example", groupID: 1},
		{siteKey: "site-caowo", accountID: 102, name: "Anthropic-Max-官号", platform: "anthropic", accountType: "oauth", official: true, status: "active", schedulable: true, priority: 5, concurrency: 8, rateMicros: 1_000_000, upstreamHost: "api.anthropic.com", groupID: 1},
		{siteKey: "site-caowo", accountID: 103, name: "Beta-GPT-偏差号", platform: "openai", accountType: "apikey", status: "active", schedulable: true, priority: 20, concurrency: 15, rateMicros: 650_000, upstreamRate: int64Ptr(500_000), upstreamHost: "relay-beta.example", groupID: 2},
		{siteKey: "site-hk-01", accountID: 201, name: "Alpha-HK-Claude", platform: "anthropic", accountType: "apikey", status: "active", schedulable: true, priority: 10, concurrency: 25, rateMicros: 400_000, upstreamRate: int64Ptr(400_000), rateSync: true, upstreamHost: "relay-alpha.example", groupID: 1},
		{siteKey: "site-hk-01", accountID: 202, name: "Beta-HK-Gemini", platform: "gemini", accountType: "apikey", status: "active", schedulable: true, priority: 15, concurrency: 12, rateMicros: 250_000, upstreamRate: int64Ptr(250_000), rateSync: true, upstreamHost: "relay-beta.example", groupID: 2},
		{siteKey: "site-sg-02", accountID: 301, name: "Alpha-SG-OpenAI", platform: "openai", accountType: "apikey", status: "active", schedulable: true, priority: 10, concurrency: 16, rateMicros: 550_000, upstreamRate: int64Ptr(550_000), rateSync: true, upstreamHost: "relay-alpha.example", groupID: 1},
		{siteKey: "site-jp-03", accountID: 401, name: "Beta-JP-停用", platform: "openai", accountType: "apikey", status: "disabled", priority: 30, concurrency: 4, rateMicros: 700_000, upstreamHost: "relay-beta.example", groupID: 1},
	}
}

func previewFleetAccountsForSite(siteKey string) []previewAccountSpec {
	if siteKey == "" {
		return nil
	}
	var out []previewAccountSpec
	for _, a := range previewFleetAccounts() {
		if a.siteKey == siteKey {
			out = append(out, a)
		}
	}
	return out
}

func lookupPreviewFleetAccount(siteKey string, accountID int64) (previewAccountSpec, bool) {
	if siteKey == "" || accountID < 1 {
		return previewAccountSpec{}, false
	}
	for _, a := range previewFleetAccounts() {
		if a.siteKey == siteKey && a.accountID == accountID {
			return a, true
		}
	}
	return previewAccountSpec{}, false
}

type previewFleetUserSpec struct {
	siteKey, email, username string
	userID, balanceMicros    int64
	concurrency              int
}

func previewFleetUsers() []previewFleetUserSpec {
	return []previewFleetUserSpec{
		{"site-caowo", "alice@acme.test", "Alice", 1, 185_500_000, 10},
		{"site-caowo", "reseller-north@partner.test", "华北渠道", 2, 640_000_000, 30},
		{"site-caowo", "ops-internal@caowo.fun", "内部自用", 3, 42_000_000, 5},
		{"site-hk-01", "alice@acme.test", "Alice", 1, 92_000_000, 10},
		{"site-hk-01", "bob@studio.test", "星河工作室", 2, 310_250_000, 20},
		{"site-sg-02", "carol@dev.test", "Carol", 1, 58_800_000, 8},
		{"site-sg-02", "ops-internal@caowo.fun", "内部自用", 2, 15_000_000, 4},
		{"site-jp-03", "legacy@old.test", "Legacy", 1, 12_400_000, 3},
	}
}

func lookupPreviewFleetUser(siteKey string, userID int64) (previewFleetUserSpec, bool) {
	if siteKey == "" || userID < 1 {
		return previewFleetUserSpec{}, false
	}
	for _, u := range previewFleetUsers() {
		if u.siteKey == siteKey && u.userID == userID {
			return u, true
		}
	}
	return previewFleetUserSpec{}, false
}

func seedPreviewUsage(ctx context.Context, store *fleetstore.EntStore, siteIDs map[string]int64, nowUTC time.Time) error {
	loc, err := time.LoadLocation(fleetstore.DefaultTimezone)
	if err != nil || loc == nil {
		loc = time.UTC
	}
	profiles := []struct {
		siteKey, model                             string
		groupID, accountID, keyID                  int64
		baseReqs, stdPerReq, actPerReq, costPerReq int64
	}{
		{"site-caowo", "claude-sonnet-4-6", 1, 101, 11, 42, 48_000, 42_000, 20_000},
		{"site-caowo", "claude-sonnet-4-6", 1, 102, 13, 12, 36_000, 30_000, 14_000},
		{"site-caowo", "gpt-5.4", 2, 103, 12, 65, 52_000, 46_000, 28_000},
		{"site-hk-01", "claude-sonnet-4-6", 1, 201, 21, 34, 44_000, 40_000, 19_000},
		{"site-hk-01", "gemini-2.5-flash", 2, 202, 22, 58, 24_000, 22_000, 9_000},
		{"site-sg-02", "gpt-5.4", 1, 301, 31, 26, 46_000, 41_000, 22_000},
		{"site-sg-02", "gpt-5.4-mini", 1, 301, 32, 10, 18_000, 15_000, 7_000},
		{"site-jp-03", "gpt-4.1", 1, 401, 41, 8, 30_000, 26_000, 16_000},
	}
	nowLocal := nowUTC.In(loc)
	nowUnix := nowUTC.Unix()
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	curHourUTC := nowUTC.Truncate(time.Hour)
	cutoff24h := curHourUTC.Add(-23 * time.Hour)
	accHours := make(map[int64][]fleetstore.UsageHourRecord)
	keyHours := make(map[int64][]fleetstore.UsageKeyHourRecord)
	days := make([]string, 0, 7)

	for dayOff := -6; dayOff <= 0; dayOff++ {
		dayDate := todayStart.AddDate(0, 0, dayOff)
		days = append(days, dayDate.Format("2006-01-02"))
		var hours []int
		if dayOff < -1 {
			hours = []int{2, 8, 14, 20}
		} else {
			for h := 0; h < 24; h++ {
				slotUTC := dayDate.Add(time.Duration(h) * time.Hour).UTC()
				if !slotUTC.After(curHourUTC) && (dayOff == 0 || !slotUTC.Before(cutoff24h) || h == 2 || h == 8 || h == 14 || h == 20) {
					hours = append(hours, h)
				}
			}
		}
		for _, hr := range hours {
			slotUTC := dayDate.Add(time.Duration(hr) * time.Hour).UTC()
			if slotUTC.After(curHourUTC) {
				continue
			}
			slotUnix, sealed := slotUTC.Unix(), slotUTC.Before(curHourUTC)
			for idx, p := range profiles {
				sid := siteIDs[p.siteKey]
				reqs := max(int64(1), (p.baseReqs*int64(3+((dayOff+7+hr+idx)%5)))/4)
				if dayOff < 0 {
					reqs *= 3
				}
				accHours[sid] = append(accHours[sid], fleetstore.UsageHourRecord{
					SiteID: sid, Hour: slotUnix, GroupID: p.groupID, AccountID: p.accountID, Model: p.model,
					Requests: reqs, InputTokens: reqs * 1200, OutputTokens: reqs * 420,
					CacheReadTokens: reqs * 600, CacheWriteTokens: reqs * 80,
					StdMicros: reqs * p.stdPerReq, ActualMicros: reqs * p.actPerReq,
					AccountCostMicros: reqs * p.costPerReq, Sealed: sealed,
				})
				keyHours[sid] = append(keyHours[sid], fleetstore.UsageKeyHourRecord{
					SiteID: sid, Hour: slotUnix, KeyID: p.keyID, Model: p.model,
					Requests: reqs, InputTokens: reqs * 1200, OutputTokens: reqs * 420,
					CacheReadTokens: reqs * 600, CacheWriteTokens: reqs * 80,
					StdMicros: reqs * p.stdPerReq, ActualMicros: reqs * p.actPerReq,
					AccountCostMicros: reqs * p.costPerReq, Sealed: sealed,
				})
			}
		}
	}

	for sid, items := range accHours {
		if _, err := store.UpsertUsageHours(ctx, sid, items, nowUnix); err != nil {
			return fmt.Errorf("seed usage hours site %d: %w", sid, err)
		}
		if _, err := store.UpsertUsageKeyHours(ctx, sid, keyHours[sid], nowUnix); err != nil {
			return fmt.Errorf("seed usage key hours site %d: %w", sid, err)
		}
		for _, day := range days {
			if _, err := store.RollupDayFromHours(ctx, sid, day, loc, nowUnix); err != nil {
				return fmt.Errorf("rollup day %s site %d: %w", day, sid, err)
			}
		}
	}
	return nil
}
