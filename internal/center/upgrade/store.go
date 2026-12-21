// Package upgrade orchestrates canary and staged Sub2API version upgrades with
// official GitHub release digest checks, compatibility gating, health gates,
// automatic rollback/pause, and lease-locked multi-instance coordination.
package upgrade

import (
	"context"
	"encoding/json"
	"errors"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/upgradeplan"
	"sub2api-panel/ent/upgradewave"
)

var (
	// ErrNotFound indicates a missing upgrade plan, wave, or site.
	ErrNotFound = errors.New("not_found")
	// ErrConflict indicates a state transition or unique constraint conflict.
	ErrConflict = errors.New("conflict")
)

// PlanRecord is the persistence view of UpgradePlan.
type PlanRecord struct {
	PlanID         string
	Repo           string
	Version        string
	AssetName      string
	AssetURL       string
	AssetSHA256    string
	MinSupported   string
	Status         string // planned, running, paused, completed, failed, rolled_back
	PauseReason    string
	CurrentWave    int
	CreatedBy      int64
	CreatedByEmail string
	StartedAt      int64
	FinishedAt     int64
	CreatedAt      int64
	UpdatedAt      int64
}

// WaveSiteState tracks one site's baseline metrics, command reference, and outcome within a wave.
type WaveSiteState struct {
	SiteID            int64  `json:"site_id"`
	SiteKey           string `json:"site_key"`
	SiteName          string `json:"site_name"`
	DeviceID          string `json:"device_id,omitempty"`
	OpID              string `json:"op_id,omitempty"`
	CommandID         string `json:"command_id,omitempty"`
	RollbackCommandID string `json:"rollback_command_id,omitempty"`
	BackupRef         string `json:"backup_ref,omitempty"`
	Status            string `json:"status"` // pending, waiting_gate, running, succeeded, failed, rolled_back
	Error             string `json:"error,omitempty"`
	BaselineErrorPPM  int64  `json:"baseline_error_ppm"`
	BaselineLatencyMS int64  `json:"baseline_latency_ms"`
}

// WaveRecord is the persistence view of UpgradeWave.
type WaveRecord struct {
	PlanID         string
	WaveIndex      int
	IsCanary       bool
	Status         string // pending, running, gate_waiting, passed, failed, paused, rolled_back
	Health         string // pending, passed, failed
	HealthDetail   string
	Sites          []WaveSiteState
	GateStartedAt  int64
	GateDeadlineAt int64
	StartedAt      int64
	FinishedAt     int64
	CreatedAt      int64
	UpdatedAt      int64
}

// SiteSnapshot is the minimal site + Gate snapshot used for planning and health gating.
type SiteSnapshot struct {
	SiteID              int64
	SiteKey             string
	SiteName            string
	Version             string
	DeviceID            string
	GateOnline          bool
	MissingCapabilities []string
	GatewayErrorRatePPM int64
	GatewayLatencyMS    int64
	HealthStatus        string
}

// Store abstracts Ent persistence for upgrade plans and waves.
type Store interface {
	CreatePlanWithWaves(ctx context.Context, plan PlanRecord, waves []WaveRecord) error
	GetPlan(ctx context.Context, planID string) (*PlanRecord, error)
	ListPlans(ctx context.Context, limit int) ([]PlanRecord, error)
	ListRunningPlans(ctx context.Context, limit int) ([]PlanRecord, error)
	UpdatePlan(ctx context.Context, plan PlanRecord) error

	ListWaves(ctx context.Context, planID string) ([]WaveRecord, error)
	GetWave(ctx context.Context, planID string, waveIndex int) (*WaveRecord, error)
	UpdateWave(ctx context.Context, wave WaveRecord) error

	ListSitesByIDs(ctx context.Context, siteIDs []int64) ([]SiteSnapshot, error)
	ListSitesByKeys(ctx context.Context, siteKeys []string) ([]SiteSnapshot, error)
	ListAllSiteVersions(ctx context.Context) ([]string, error)
}

type entStore struct {
	db *ent.Client
}

// NewEntStore backs upgrade orchestration with PostgreSQL via Ent.
func NewEntStore(db *ent.Client) Store {
	return &entStore{db: db}
}

func (s *entStore) CreatePlanWithWaves(ctx context.Context, plan PlanRecord, waves []WaveRecord) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.UpgradePlan.Create().
		SetPlanID(plan.PlanID).
		SetRepo(plan.Repo).
		SetVersion(plan.Version).
		SetAssetName(plan.AssetName).
		SetAssetURL(plan.AssetURL).
		SetAssetSha256(plan.AssetSHA256).
		SetMinSupported(plan.MinSupported).
		SetStatus(upgradeplan.Status(plan.Status)).
		SetPauseReason(plan.PauseReason).
		SetCurrentWave(plan.CurrentWave).
		SetCreatedBy(plan.CreatedBy).
		SetCreatedByEmail(plan.CreatedByEmail).
		SetStartedAt(plan.StartedAt).
		SetFinishedAt(plan.FinishedAt).
		SetCreatedAt(plan.CreatedAt).
		SetUpdatedAt(plan.UpdatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return ErrConflict
		}
		return err
	}
	for _, w := range waves {
		rawSites, _ := json.Marshal(w.Sites)
		_, err = tx.UpgradeWave.Create().
			SetPlanID(w.PlanID).
			SetWaveIndex(w.WaveIndex).
			SetIsCanary(w.IsCanary).
			SetStatus(upgradewave.Status(w.Status)).
			SetHealth(upgradewave.Health(w.Health)).
			SetHealthDetail(w.HealthDetail).
			SetSites(rawSites).
			SetGateStartedAt(w.GateStartedAt).
			SetGateDeadlineAt(w.GateDeadlineAt).
			SetStartedAt(w.StartedAt).
			SetFinishedAt(w.FinishedAt).
			SetCreatedAt(w.CreatedAt).
			SetUpdatedAt(w.UpdatedAt).
			Save(ctx)
		if err != nil {
			if ent.IsConstraintError(err) {
				return ErrConflict
			}
			return err
		}
	}
	return tx.Commit()
}

func (s *entStore) GetPlan(ctx context.Context, planID string) (*PlanRecord, error) {
	r, err := s.db.UpgradePlan.Query().Where(upgradeplan.PlanIDEQ(planID)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec := toPlanRecord(r)
	return &rec, nil
}

func (s *entStore) ListPlans(ctx context.Context, limit int) ([]PlanRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.UpgradePlan.Query().Order(ent.Desc(upgradeplan.FieldCreatedAt)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlanRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPlanRecord(r))
	}
	return out, nil
}

func (s *entStore) ListRunningPlans(ctx context.Context, limit int) ([]PlanRecord, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.db.UpgradePlan.Query().
		Where(upgradeplan.StatusEQ(upgradeplan.StatusRunning)).
		Order(ent.Asc(upgradeplan.FieldUpdatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlanRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPlanRecord(r))
	}
	return out, nil
}

func (s *entStore) UpdatePlan(ctx context.Context, plan PlanRecord) error {
	n, err := s.db.UpgradePlan.Update().
		Where(upgradeplan.PlanIDEQ(plan.PlanID)).
		SetStatus(upgradeplan.Status(plan.Status)).
		SetPauseReason(plan.PauseReason).
		SetCurrentWave(plan.CurrentWave).
		SetStartedAt(plan.StartedAt).
		SetFinishedAt(plan.FinishedAt).
		SetUpdatedAt(plan.UpdatedAt).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) ListWaves(ctx context.Context, planID string) ([]WaveRecord, error) {
	rows, err := s.db.UpgradeWave.Query().
		Where(upgradewave.PlanIDEQ(planID)).
		Order(ent.Asc(upgradewave.FieldWaveIndex)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WaveRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toWaveRecord(r))
	}
	return out, nil
}

func (s *entStore) GetWave(ctx context.Context, planID string, waveIndex int) (*WaveRecord, error) {
	r, err := s.db.UpgradeWave.Query().
		Where(upgradewave.PlanIDEQ(planID), upgradewave.WaveIndexEQ(waveIndex)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec := toWaveRecord(r)
	return &rec, nil
}

func (s *entStore) UpdateWave(ctx context.Context, wave WaveRecord) error {
	rawSites, _ := json.Marshal(wave.Sites)
	n, err := s.db.UpgradeWave.Update().
		Where(upgradewave.PlanIDEQ(wave.PlanID), upgradewave.WaveIndexEQ(wave.WaveIndex)).
		SetStatus(upgradewave.Status(wave.Status)).
		SetHealth(upgradewave.Health(wave.Health)).
		SetHealthDetail(wave.HealthDetail).
		SetSites(rawSites).
		SetGateStartedAt(wave.GateStartedAt).
		SetGateDeadlineAt(wave.GateDeadlineAt).
		SetStartedAt(wave.StartedAt).
		SetFinishedAt(wave.FinishedAt).
		SetUpdatedAt(wave.UpdatedAt).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) ListSitesByKeys(ctx context.Context, siteKeys []string) ([]SiteSnapshot, error) {
	if len(siteKeys) == 0 {
		return nil, nil
	}
	rows, err := s.db.Site.Query().Where(site.SiteKeyIn(siteKeys...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return s.hydrateSiteSnapshots(ctx, rows)
}

func (s *entStore) hydrateSiteSnapshots(ctx context.Context, rows []*ent.Site) ([]SiteSnapshot, error) {
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		keys = append(keys, r.SiteKey)
	}
	devBySite := map[string]*ent.GateDevice{}
	if len(keys) > 0 {
		devs, err := s.db.GateDevice.Query().
			Where(gatedevice.SiteKeyIn(keys...), gatedevice.StatusEQ(gatedevice.StatusActive)).
			All(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range devs {
			if cur, ok := devBySite[d.SiteKey]; !ok || d.LastSeenAt > cur.LastSeenAt {
				devBySite[d.SiteKey] = d
			}
		}
	}
	out := make([]SiteSnapshot, 0, len(rows))
	for _, r := range rows {
		sn := SiteSnapshot{
			SiteID:              int64(r.ID),
			SiteKey:             r.SiteKey,
			SiteName:            r.Name,
			Version:             r.Sub2apiVersion,
			GatewayErrorRatePPM: r.GatewayErrorRatePpm,
			GatewayLatencyMS:    r.GatewayLatencyMs,
			HealthStatus:        r.HealthStatus,
		}
		// Online status is populated strictly from gatehub real-time Presence in Service,
		// never inferred from DB last_seen_at.
		if dev, ok := devBySite[r.SiteKey]; ok {
			sn.DeviceID = dev.DeviceID
			sn.MissingCapabilities = append([]string(nil), dev.MissingCapabilities...)
		}
		out = append(out, sn)
	}
	return out, nil
}

func (s *entStore) ListSitesByIDs(ctx context.Context, siteIDs []int64) ([]SiteSnapshot, error) {
	if len(siteIDs) == 0 {
		return nil, nil
	}
	ids := make([]int, 0, len(siteIDs))
	for _, id := range siteIDs {
		ids = append(ids, int(id))
	}
	rows, err := s.db.Site.Query().Where(site.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return s.hydrateSiteSnapshots(ctx, rows)
}

func (s *entStore) ListAllSiteVersions(ctx context.Context) ([]string, error) {
	rows, err := s.db.Site.Query().Select(site.FieldSub2apiVersion).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Sub2apiVersion)
	}
	return out, nil
}

func toPlanRecord(r *ent.UpgradePlan) PlanRecord {
	return PlanRecord{
		PlanID:         r.PlanID,
		Repo:           r.Repo,
		Version:        r.Version,
		AssetName:      r.AssetName,
		AssetURL:       r.AssetURL,
		AssetSHA256:    r.AssetSha256,
		MinSupported:   r.MinSupported,
		Status:         string(r.Status),
		PauseReason:    r.PauseReason,
		CurrentWave:    r.CurrentWave,
		CreatedBy:      r.CreatedBy,
		CreatedByEmail: r.CreatedByEmail,
		StartedAt:      r.StartedAt,
		FinishedAt:     r.FinishedAt,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}

func toWaveRecord(r *ent.UpgradeWave) WaveRecord {
	var sites []WaveSiteState
	if len(r.Sites) > 0 {
		_ = json.Unmarshal(r.Sites, &sites)
	}
	return WaveRecord{
		PlanID:         r.PlanID,
		WaveIndex:      r.WaveIndex,
		IsCanary:       r.IsCanary,
		Status:         string(r.Status),
		Health:         string(r.Health),
		HealthDetail:   r.HealthDetail,
		Sites:          sites,
		GateStartedAt:  r.GateStartedAt,
		GateDeadlineAt: r.GateDeadlineAt,
		StartedAt:      r.StartedAt,
		FinishedAt:     r.FinishedAt,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}
