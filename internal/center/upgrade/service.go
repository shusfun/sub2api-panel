package upgrade

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate/collect/compat"
	"sub2api-panel/internal/platform"
)

const (
	leaseKey        = "upgrade:orchestrator:lease"
	defaultLeaseTTL = 30 * time.Second
)

// PresenceReader batch-reads real-time Gate presence from gatehub KV.
type PresenceReader interface {
	Presence(ctx context.Context, deviceIDs []string) map[string]gatehub.DevicePresence
}

// CommandDispatcher enqueues and inspects signed Gate commands.
type CommandDispatcher interface {
	EnqueueCommand(ctx context.Context, deviceID, opID string, kind fleetproto.CommandKind, payload any, ttl time.Duration) (*gatehub.CommandRecord, bool, error)
	GetCommand(ctx context.Context, commandID string) (*gatehub.CommandRecord, error)
}

// TOTPVerifier verifies a sensitive-action TOTP code (must fail closed).
type TOTPVerifier func(ctx context.Context, operatorID int64, code string, now time.Time) error

// AuditFunc records an append-only console audit event.
type AuditFunc func(ctx context.Context, entry platform.AuditEntry) error

// ProbeProvider supplies post-upgrade real synthetic probe outcomes for a site.
type ProbeProvider func(ctx context.Context, siteID int64, sinceUnix int64) (*bool, error)

// Options configures an upgrade.Service.
type Options struct {
	Store                Store
	Releases             ReleaseSource
	Dispatcher           CommandDispatcher
	Presence             PresenceReader
	KV                   platform.KV
	DB                   *ent.Client
	Repo                 string
	AssetName            string
	VerifyTOTP           TOTPVerifier
	AuditFn              AuditFunc
	ProbeFn              ProbeProvider
	GateWindow           time.Duration
	MaxDBRollbackTimeout time.Duration
	LeaseTTL             time.Duration
	ReleasePositiveTTL   time.Duration
	ReleaseNegativeTTL   time.Duration
	ReleaseMaxBackoff    time.Duration
	NowFn                func() time.Time
}

// Service orchestrates staged Sub2API upgrades across managed sites.
type Service struct {
	store                Store
	releases             ReleaseSource
	releaseCache         *releaseCache
	dispatcher           CommandDispatcher
	presence             PresenceReader
	kv                   platform.KV
	repo                 string
	assetName            string
	verifyTOTP           TOTPVerifier
	auditFn              AuditFunc
	probeFn              ProbeProvider
	gateWindow           time.Duration
	maxDBRollbackTimeout time.Duration
	leaseTTL             time.Duration
	nowFn                func() time.Time
}

// NewService constructs an upgrade.Service.
func NewService(opts Options) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("upgrade store required")
	}
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = DefaultRepo
	}
	gateWin := opts.GateWindow
	if gateWin <= 0 {
		gateWin = DefaultHealthGateWindow
	}
	maxDBRollback := opts.MaxDBRollbackTimeout
	if maxDBRollback <= 0 {
		maxDBRollback = fleetproto.DefaultMaxDBRollbackTimeout
	}
	leaseTTL := opts.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = defaultLeaseTTL
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	auditFn := opts.AuditFn
	if auditFn == nil && opts.DB != nil {
		db := opts.DB
		auditFn = func(ctx context.Context, entry platform.AuditEntry) error {
			return platform.RecordAuditEvent(ctx, db, entry)
		}
	}
	return &Service{
		store:                opts.Store,
		releases:             opts.Releases,
		releaseCache:         newReleaseCache(opts.ReleasePositiveTTL, opts.ReleaseNegativeTTL, opts.ReleaseMaxBackoff, nowFn),
		dispatcher:           opts.Dispatcher,
		presence:             opts.Presence,
		kv:                   opts.KV,
		repo:                 repo,
		assetName:            strings.TrimSpace(opts.AssetName),
		verifyTOTP:           opts.VerifyTOTP,
		auditFn:              auditFn,
		probeFn:              opts.ProbeFn,
		gateWindow:           gateWin,
		maxDBRollbackTimeout: maxDBRollback,
		leaseTTL:             leaseTTL,
		nowFn:                nowFn,
	}, nil
}

// PlanRequest defines POST /api/fleet/upgrades/plan.
type PlanRequest struct {
	Version string     `json:"version"`
	Waves   [][]string `json:"waves"`
}

// WaveSiteView is returned in GET /api/fleet/upgrades/{id}.
type WaveSiteView struct {
	SiteKey string `json:"site_key"`
	Name    string `json:"name"`
	Status  string `json:"status"`
}

// WaveView is returned in GET /api/fleet/upgrades/{id}.
type WaveView struct {
	Index  int            `json:"index"`
	Sites  []WaveSiteView `json:"sites"`
	Health string         `json:"health"`
}

// PlanView is returned by GET /api/fleet/upgrades/{id}.
type PlanView struct {
	ID          string     `json:"id"`
	Version     string     `json:"version"`
	Status      string     `json:"status"`
	PauseReason string     `json:"pause_reason,omitempty"`
	Waves       []WaveView `json:"waves"`
}

// PlanSummaryView is returned by GET /api/fleet/upgrades.
type PlanSummaryView struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Status      string `json:"status"`
	CurrentWave int    `json:"current_wave"`
	CreatedAt   int64  `json:"created_at"`
}

func (s *Service) maxDBRollbackTimeoutSec() int {
	sec := int(s.maxDBRollbackTimeout / time.Second)
	if sec <= 0 {
		sec = int(fleetproto.DefaultMaxDBRollbackTimeout / time.Second)
	}
	return sec
}

func (s *Service) upgradeCommandTTL() time.Duration {
	return fleetproto.UpgradeCommandTTL(s.maxDBRollbackTimeout)
}

func (s *Service) rollbackCommandTTL() time.Duration {
	return fleetproto.RollbackCommandTTL(s.maxDBRollbackTimeout)
}

func (s *Service) applyPresence(ctx context.Context, snaps []SiteSnapshot) []SiteSnapshot {
	if s.presence == nil || len(snaps) == 0 {
		return snaps
	}
	ids := make([]string, 0, len(snaps))
	for _, sn := range snaps {
		if sn.DeviceID != "" {
			ids = append(ids, sn.DeviceID)
		}
	}
	if len(ids) == 0 {
		return snaps
	}
	pres := s.presence.Presence(ctx, ids)
	for i := range snaps {
		if snaps[i].DeviceID == "" {
			snaps[i].GateOnline = false
			continue
		}
		snaps[i].GateOnline = pres[snaps[i].DeviceID].Online
	}
	return snaps
}

// CreatePlan validates compatibility range, official release digest, canary wave size,
// and site permissions, then persists the upgrade plan without dispatching commands.
func (s *Service) CreatePlan(ctx context.Context, op platform.OperatorPrincipal, req PlanRequest) (string, error) {
	if err := platform.CheckAccess(op, platform.ActionUpgradeExecute, 0); err != nil {
		s.audit(ctx, op, "upgrade.plan", 0, "upgrade_plan", req.Version, platform.AuditResultDenied, 403, "not_allowed")
		return "", err
	}
	ver := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(req.Version), "v"), "V")
	if _, err := compat.Check(ver); err != nil {
		return "", platform.FailField("version", fmt.Sprintf("目标版本不在 Gate 读库适配层支持范围内（%s–%s）", compat.MinSupportedVersion, compat.MaxSupportedVersion))
	}
	if len(req.Waves) == 0 {
		return "", platform.FailField("waves", "至少指定一个升级批次")
	}
	if len(req.Waves[0]) != 1 {
		return "", platform.FailField("waves", "首批灰度必须且只能包含 1 个站点")
	}
	seen := map[string]struct{}{}
	allKeys := make([]string, 0)
	for i, w := range req.Waves {
		if len(w) == 0 {
			return "", platform.FailField("waves", fmt.Sprintf("第 %d 批不能为空", i+1))
		}
		for _, rawKey := range w {
			sk, err := platform.ParseFleetID(rawKey)
			if err != nil {
				return "", platform.FailField("waves", "存在无效站点 site_key")
			}
			if _, dup := seen[sk]; dup {
				return "", platform.FailField("waves", "同一站点不能出现在多个批次中")
			}
			seen[sk] = struct{}{}
			allKeys = append(allKeys, sk)
		}
	}
	if s.releases == nil {
		return "", platform.Fail(503, "service_unavailable")
	}
	rel, err := s.releases.Tag(ctx, s.repo, "v"+ver)
	if err != nil {
		return "", platform.Fail(400, "invalid_input")
	}
	asset, sha, ok := selectVerifiedAsset(rel, s.assetName)
	if !ok {
		return "", platform.FailField("version", "该版本缺少可用的 SHA-256 摘要资产")
	}

	now := s.nowFn()
	snaps, err := s.store.ListSitesByKeys(ctx, allKeys)
	if err != nil {
		return "", err
	}
	snaps = s.applyPresence(ctx, snaps)
	byKey := make(map[string]SiteSnapshot, len(snaps))
	for _, sn := range snaps {
		byKey[sn.SiteKey] = sn
	}
	planID := "upg_" + randomHex(8)
	waves := make([]WaveRecord, 0, len(req.Waves))
	for i, w := range req.Waves {
		sites := make([]WaveSiteState, 0, len(w))
		for _, sk := range w {
			sn, exists := byKey[sk]
			if !exists {
				return "", platform.Fail(404, "not_found")
			}
			if slices.Contains(sn.MissingCapabilities, string(fleetproto.CommandSiteUpgrade)) {
				return "", platform.FailField("waves", fmt.Sprintf("站点「%s」无法升级：%s", sn.SiteName, missingUpgradeReasonLabel(sn.MissingCapabilities)))
			}
			sites = append(sites, WaveSiteState{
				SiteID:            sn.SiteID,
				SiteKey:           sn.SiteKey,
				SiteName:          sn.SiteName,
				DeviceID:          sn.DeviceID,
				OpID:              fmt.Sprintf("%s-w%d-s%d", planID, i, sn.SiteID),
				Status:            "pending",
				BaselineErrorPPM:  sn.GatewayErrorRatePPM,
				BaselineLatencyMS: sn.GatewayLatencyMS,
			})
		}
		waves = append(waves, WaveRecord{
			PlanID:    planID,
			WaveIndex: i,
			IsCanary:  i == 0,
			Status:    "pending",
			Health:    "pending",
			Sites:     sites,
			CreatedAt: now.Unix(),
			UpdatedAt: now.Unix(),
		})
	}
	plan := PlanRecord{
		PlanID:         planID,
		Repo:           s.repo,
		Version:        ver,
		AssetName:      asset.Name,
		AssetURL:       asset.URL,
		AssetSHA256:    sha,
		MinSupported:   compat.MinSupportedVersion,
		Status:         "planned",
		CurrentWave:    0,
		CreatedBy:      op.ID,
		CreatedByEmail: op.Email,
		CreatedAt:      now.Unix(),
		UpdatedAt:      now.Unix(),
	}
	if err := s.store.CreatePlanWithWaves(ctx, plan, waves); err != nil {
		return "", err
	}
	s.audit(ctx, op, "upgrade.plan", 0, "upgrade_plan", planID, platform.AuditResultSuccess, 200, "")
	return planID, nil
}

// Start transitions a planned upgrade into running after TOTP fail-closed verification.
func (s *Service) Start(ctx context.Context, op platform.OperatorPrincipal, planID, totpCode string) error {
	return s.transition(ctx, op, planID, totpCode, "upgrade.start", "planned", "running")
}

// Pause pauses a running upgrade plan after TOTP fail-closed verification.
func (s *Service) Pause(ctx context.Context, op platform.OperatorPrincipal, planID, totpCode string) error {
	return s.transition(ctx, op, planID, totpCode, "upgrade.pause", "running", "paused")
}

// Resume resumes a paused upgrade plan after TOTP fail-closed verification.
func (s *Service) Resume(ctx context.Context, op platform.OperatorPrincipal, planID, totpCode string) error {
	return s.transition(ctx, op, planID, totpCode, "upgrade.resume", "paused", "running")
}

func (s *Service) transition(ctx context.Context, op platform.OperatorPrincipal, planID, totpCode, action, from, to string) error {
	if err := platform.CheckAccess(op, platform.ActionUpgradeExecute, 0); err != nil {
		s.audit(ctx, op, action, 0, "upgrade_plan", planID, platform.AuditResultDenied, 403, "not_allowed")
		return err
	}
	if err := s.checkTOTP(ctx, op.ID, totpCode); err != nil {
		s.audit(ctx, op, action, 0, "upgrade_plan", planID, platform.AuditResultDenied, 403, "totp_required")
		return err
	}
	plan, err := s.store.GetPlan(ctx, strings.TrimSpace(planID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return platform.Fail(404, "not_found")
		}
		return err
	}
	if plan.Status != from {
		return platform.Fail(409, "conflict")
	}
	now := s.nowFn().Unix()
	plan.Status = to
	if to == "running" && plan.StartedAt == 0 {
		plan.StartedAt = now
	}
	if to == "running" {
		plan.PauseReason = ""
	}
	if to == "paused" {
		plan.PauseReason = "paused_by_operator"
	}
	plan.UpdatedAt = now
	if err := s.store.UpdatePlan(ctx, *plan); err != nil {
		return err
	}
	s.audit(ctx, op, action, 0, "upgrade_plan", plan.PlanID, platform.AuditResultSuccess, 200, "")
	return nil
}

// GetPlan returns the whitelisted upgrade plan status and wave progress.
func (s *Service) GetPlan(ctx context.Context, op platform.OperatorPrincipal, planID string) (*PlanView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) && !platform.CanAny(op, platform.ActionUpgradeExecute) {
		return nil, platform.Fail(403, "not_allowed")
	}
	plan, err := s.store.GetPlan(ctx, strings.TrimSpace(planID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, platform.Fail(404, "not_found")
		}
		return nil, err
	}
	waves, err := s.store.ListWaves(ctx, plan.PlanID)
	if err != nil {
		return nil, err
	}
	waveViews := make([]WaveView, 0, len(waves))
	for _, w := range waves {
		sv := make([]WaveSiteView, 0, len(w.Sites))
		for _, st := range w.Sites {
			sv = append(sv, WaveSiteView{SiteKey: st.SiteKey, Name: st.SiteName, Status: st.Status})
		}
		waveViews = append(waveViews, WaveView{Index: w.WaveIndex, Sites: sv, Health: w.Health})
	}
	return &PlanView{
		ID:          plan.PlanID,
		Version:     plan.Version,
		Status:      plan.Status,
		PauseReason: plan.PauseReason,
		Waves:       waveViews,
	}, nil
}

// ListPlans returns recent upgrade plans.
func (s *Service) ListPlans(ctx context.Context, op platform.OperatorPrincipal, limit int) ([]PlanSummaryView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) && !platform.CanAny(op, platform.ActionUpgradeExecute) {
		return nil, platform.Fail(403, "not_allowed")
	}
	rows, err := s.store.ListPlans(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]PlanSummaryView, 0, len(rows))
	for _, p := range rows {
		out = append(out, PlanSummaryView{
			ID:          p.PlanID,
			Version:     p.Version,
			Status:      p.Status,
			CurrentWave: p.CurrentWave,
			CreatedAt:   p.CreatedAt,
		})
	}
	return out, nil
}

func (s *Service) checkTOTP(ctx context.Context, operatorID int64, code string) error {
	if s.verifyTOTP == nil {
		return platform.Fail(403, "totp_required")
	}
	if err := s.verifyTOTP(ctx, operatorID, code, s.nowFn()); err != nil {
		return platform.Fail(403, "totp_required")
	}
	return nil
}

func (s *Service) audit(ctx context.Context, op platform.OperatorPrincipal, action string, siteID int64, targetType, targetKey, result string, status int, reason string) {
	if s.auditFn == nil {
		return
	}
	_ = s.auditFn(ctx, platform.AuditEntry{
		OperatorID:    op.ID,
		OperatorEmail: op.Email,
		RoleCode:      op.RoleCode,
		Action:        action,
		SiteID:        siteID,
		TargetType:    targetType,
		TargetKey:     targetKey,
		Result:        result,
		StatusCode:    status,
		Reason:        reason,
		CreatedAt:     s.nowFn(),
	})
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func missingUpgradeReasonLabel(caps []string) string {
	var parts []string
	for _, c := range caps {
		switch c {
		case "upgrade_reason:deploy_unknown":
			parts = append(parts, "未检测到受支持的部署方式")
		case "upgrade_reason:backup_dir_unwritable":
			parts = append(parts, "备份目录不可写")
		case "upgrade_reason:docker_unavailable":
			parts = append(parts, "缺少 Docker 或 Docker Compose 权限")
		case "upgrade_reason:systemctl_unavailable":
			parts = append(parts, "缺少 systemctl 或无权限")
		case "upgrade_reason:binary_unwritable":
			parts = append(parts, "官方程序目录不可写")
		case "upgrade_reason:compose_unwritable":
			parts = append(parts, "compose 配置目录不可写")
		case "upgrade_reason:pg_dump_unavailable":
			parts = append(parts, "缺少 pg_dump 备份工具")
		case "upgrade_reason:official_url_missing":
			parts = append(parts, "未配置官方站点地址")
		case "upgrade_reason:acl_restore_failed":
			parts = append(parts, "回滚后只读授权未恢复，需重跑 deploy/official-grants-ro.sql")
		}
	}
	if len(parts) == 0 {
		return "Gate 未启用升级能力"
	}
	return strings.Join(parts, "、")
}
