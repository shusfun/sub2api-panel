package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

// AdvanceOnce executes one lease-protected orchestration tick across running plans.
// Only one center instance acquires the Redis lease; idle ticks incur zero DB writes.
func (s *Service) AdvanceOnce(ctx context.Context) (bool, error) {
	holder := randomHex(12)
	if s.kv != nil {
		acquired, err := s.kv.SetNX(ctx, leaseKey, holder, s.leaseTTL)
		if err != nil || !acquired {
			return false, err
		}
		defer func() {
			cur, ok, rerr := s.kv.Get(context.WithoutCancel(ctx), leaseKey)
			if rerr == nil && ok && cur == holder {
				_ = s.kv.Del(context.WithoutCancel(ctx), leaseKey)
			}
		}()
	}
	running, err := s.store.ListRunningPlans(ctx, 20)
	if err != nil || len(running) == 0 {
		return true, err
	}
	for i := range running {
		if err := s.advancePlan(ctx, &running[i]); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (s *Service) advancePlan(ctx context.Context, plan *PlanRecord) error {
	waves, err := s.store.ListWaves(ctx, plan.PlanID)
	if err != nil {
		return err
	}
	if plan.CurrentWave >= len(waves) {
		plan.Status = "completed"
		plan.FinishedAt = s.nowFn().Unix()
		plan.UpdatedAt = plan.FinishedAt
		return s.store.UpdatePlan(ctx, *plan)
	}
	wave := waves[plan.CurrentWave]
	now := s.nowFn()

	switch wave.Status {
	case "pending", "paused":
		return s.dispatchWave(ctx, plan, &wave, now)
	case "running":
		return s.pollWaveCommands(ctx, plan, &wave, now)
	case "gate_waiting":
		return s.checkWaveHealthGate(ctx, plan, &wave, len(waves), now)
	case "passed":
		return s.moveToNextWave(ctx, plan, len(waves), now)
	}
	return nil
}

func (s *Service) dispatchWave(ctx context.Context, plan *PlanRecord, wave *WaveRecord, now time.Time) error {
	if s.dispatcher == nil {
		return nil
	}
	ids := make([]int64, 0, len(wave.Sites))
	for _, st := range wave.Sites {
		ids = append(ids, st.SiteID)
	}
	snaps, err := s.store.ListSitesByIDs(ctx, ids)
	if err != nil {
		return err
	}
	snaps = s.applyPresence(ctx, snaps)
	byID := make(map[int64]SiteSnapshot, len(snaps))
	for _, sn := range snaps {
		byID[sn.SiteID] = sn
	}
	urls := []string{plan.AssetURL}
	if s.releases != nil {
		if cands, uerr := s.releases.URLs(plan.AssetURL); uerr == nil && len(cands) > 0 {
			urls = cands
		}
	}
	for i := range wave.Sites {
		st := &wave.Sites[i]
		if st.Status == "succeeded" || st.Status == "running" {
			continue
		}
		sn := byID[st.SiteID]
		if sn.DeviceID == "" || !sn.GateOnline {
			st.Status = "waiting_gate"
			st.DeviceID = sn.DeviceID
			continue
		}
		if slices.Contains(sn.MissingCapabilities, string(fleetproto.CommandSiteUpgrade)) {
			reason := missingUpgradeReasonLabel(sn.MissingCapabilities)
			st.Status = "failed"
			st.Error = reason
			return s.pauseWithFailure(ctx, plan, wave, fmt.Sprintf("站点「%s」无法升级：%s", st.SiteName, reason), now)
		}
		payload := map[string]any{
			"plan_id":                     plan.PlanID,
			"wave_index":                  wave.WaveIndex,
			"version":                     plan.Version,
			"asset_sha256":                plan.AssetSHA256,
			"urls":                        urls,
			"max_db_rollback_timeout_sec": s.maxDBRollbackTimeoutSec(),
		}
		rec, _, err := s.dispatcher.EnqueueCommand(ctx, sn.DeviceID, st.OpID, fleetproto.CommandSiteUpgrade, payload, s.upgradeCommandTTL())
		if err != nil {
			st.Status = "failed"
			st.Error = err.Error()
			return s.pauseWithFailure(ctx, plan, wave, fmt.Sprintf("enqueue failed for site %s: %s", st.SiteName, err.Error()), now)
		}
		st.DeviceID = sn.DeviceID
		st.CommandID = rec.CommandID
		st.Status = "running"
		st.Error = ""
	}
	wave.Status = "running"
	if wave.StartedAt == 0 {
		wave.StartedAt = now.Unix()
	}
	wave.UpdatedAt = now.Unix()
	return s.store.UpdateWave(ctx, *wave)
}

func (s *Service) pollWaveCommands(ctx context.Context, plan *PlanRecord, wave *WaveRecord, now time.Time) error {
	changed := false
	allDone := true
	for i := range wave.Sites {
		st := &wave.Sites[i]
		if st.Status == "waiting_gate" {
			allDone = false
			continue
		}
		if st.Status == "succeeded" {
			continue
		}
		if st.CommandID == "" {
			allDone = false
			continue
		}
		cmd, err := s.dispatcher.GetCommand(ctx, st.CommandID)
		if err != nil {
			allDone = false
			continue
		}
		switch cmd.Status {
		case fleetproto.CommandStatusSucceeded:
			st.Status = "succeeded"
			if len(cmd.Result) > 0 {
				var ur struct {
					BackupRef string `json:"backup_ref"`
				}
				if json.Unmarshal(cmd.Result, &ur) == nil && ur.BackupRef != "" {
					st.BackupRef = ur.BackupRef
				}
			}
			changed = true
		case fleetproto.CommandStatusFailed, fleetproto.CommandStatusExpired, fleetproto.CommandStatusCancelled:
			st.Status = "failed"
			st.Error = cmd.ErrorMessage
			if st.Error == "" {
				st.Error = cmd.ErrorCode
			}
			s.triggerWaveRollback(ctx, plan, wave)
			return s.pauseWithFailure(ctx, plan, wave, fmt.Sprintf("upgrade command failed on site %s: %s", st.SiteName, st.Error), now)
		default:
			allDone = false
		}
	}
	if allDone {
		wave.Status = "gate_waiting"
		wave.Health = "pending"
		wave.GateStartedAt = now.Unix()
		wave.GateDeadlineAt = now.Add(s.gateWindow).Unix()
		wave.UpdatedAt = now.Unix()
		return s.store.UpdateWave(ctx, *wave)
	}
	if changed {
		wave.UpdatedAt = now.Unix()
		return s.store.UpdateWave(ctx, *wave)
	}
	return nil
}

func (s *Service) checkWaveHealthGate(ctx context.Context, plan *PlanRecord, wave *WaveRecord, totalWaves int, now time.Time) error {
	ids := make([]int64, 0, len(wave.Sites))
	for _, st := range wave.Sites {
		ids = append(ids, st.SiteID)
	}
	snaps, err := s.store.ListSitesByIDs(ctx, ids)
	if err != nil {
		return err
	}
	snaps = s.applyPresence(ctx, snaps)
	samples := make(map[int64]GateSample, len(snaps))
	for _, sn := range snaps {
		var probeOK *bool
		if s.probeFn != nil {
			p, perr := s.probeFn(ctx, sn.SiteID, wave.GateStartedAt)
			if perr == nil {
				probeOK = p
			}
		}
		samples[sn.SiteID] = GateSample{
			SiteID:      sn.SiteID,
			SiteName:    sn.SiteName,
			ErrorPPM:    sn.GatewayErrorRatePPM,
			LatencyMS:   sn.GatewayLatencyMS,
			ProbeOK:     probeOK,
			HealthState: sn.HealthStatus,
		}
	}
	deadline := time.Unix(wave.GateDeadlineAt, 0)
	res := EvaluateHealthGate(wave.Sites, samples, now, deadline)
	switch res.Status {
	case "passed":
		wave.Status = "passed"
		wave.Health = "passed"
		wave.HealthDetail = res.Detail
		wave.FinishedAt = now.Unix()
		wave.UpdatedAt = now.Unix()
		if err := s.store.UpdateWave(ctx, *wave); err != nil {
			return err
		}
		return s.moveToNextWave(ctx, plan, totalWaves, now)
	case "failed":
		wave.Health = "failed"
		wave.HealthDetail = res.Detail
		s.triggerWaveRollback(ctx, plan, wave)
		return s.pauseWithFailure(ctx, plan, wave, res.Detail, now)
	default:
		return nil
	}
}

func (s *Service) moveToNextWave(ctx context.Context, plan *PlanRecord, totalWaves int, now time.Time) error {
	next := plan.CurrentWave + 1
	if next >= totalWaves {
		plan.Status = "completed"
		plan.FinishedAt = now.Unix()
	} else {
		plan.CurrentWave = next
	}
	plan.UpdatedAt = now.Unix()
	return s.store.UpdatePlan(ctx, *plan)
}

func (s *Service) triggerWaveRollback(ctx context.Context, plan *PlanRecord, wave *WaveRecord) {
	if s.dispatcher == nil {
		return
	}
	for i := range wave.Sites {
		st := &wave.Sites[i]
		if st.BackupRef == "" || st.DeviceID == "" || st.RollbackCommandID != "" {
			continue
		}
		opID := fmt.Sprintf("%s-w%d-s%d-rb", plan.PlanID, wave.WaveIndex, st.SiteID)
		rec, _, err := s.dispatcher.EnqueueCommand(ctx, st.DeviceID, opID, fleetproto.CommandSiteRollback, map[string]any{
			"plan_id":                     plan.PlanID,
			"backup_ref":                  st.BackupRef,
			"max_db_rollback_timeout_sec": s.maxDBRollbackTimeoutSec(),
		}, s.rollbackCommandTTL())
		if err == nil && rec != nil {
			st.RollbackCommandID = rec.CommandID
		}
	}
}

func (s *Service) pauseWithFailure(ctx context.Context, plan *PlanRecord, wave *WaveRecord, reason string, now time.Time) error {
	wave.Status = "failed"
	wave.Health = "failed"
	wave.HealthDetail = reason
	wave.UpdatedAt = now.Unix()
	if err := s.store.UpdateWave(ctx, *wave); err != nil {
		return err
	}
	plan.Status = "paused"
	plan.PauseReason = reason
	plan.UpdatedAt = now.Unix()
	if err := s.store.UpdatePlan(ctx, *plan); err != nil {
		return err
	}
	s.audit(ctx, platform.OperatorPrincipal{RoleCode: "system"}, "upgrade.auto_pause", 0, "upgrade_plan", plan.PlanID, platform.AuditResultError, 200, reason)
	return nil
}
