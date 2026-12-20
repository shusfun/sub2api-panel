package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

func (s *Service) dispatchBatch(ctx context.Context, job JobRecord, items []JobItemRecord, targets map[int64]SiteTarget) {
	conc := job.Concurrency
	if conc <= 0 {
		conc = defaultConcurrency
	}
	if conc > maxConcurrency {
		conc = maxConcurrency
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for _, item := range items {
		if item.Status != "planned" {
			continue
		}
		target := targets[item.SiteID]
		wg.Add(1)
		go func(it JobItemRecord, tgt SiteTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			s.dispatchOne(ctx, job, it, tgt)
		}(item, target)
	}
	wg.Wait()
}

func (s *Service) dispatchOne(ctx context.Context, job JobRecord, item JobItemRecord, target SiteTarget) {
	now := s.nowFn().Unix()
	if target.DeviceID == "" || !target.GateOnline {
		item.Status = "waiting_gate"
		item.DeviceID = target.DeviceID
		item.Error = "gate_offline"
		item.UpdatedAt = now
		_ = s.store.UpdateJobItem(ctx, item)
		return
	}
	kind, payload, err := s.buildCommand(ctx, job, item)
	if err != nil {
		item.Status = "failed"
		item.Error = err.Error()
		item.FinishedAt = now
		item.UpdatedAt = now
		_ = s.store.UpdateJobItem(ctx, item)
		return
	}
	rec, _, err := s.dispatcher.EnqueueCommand(ctx, target.DeviceID, item.OpID, kind, payload, s.commandTTL)
	if err != nil {
		item.Status = "failed"
		item.Error = err.Error()
		item.FinishedAt = now
		item.UpdatedAt = now
		_ = s.store.UpdateJobItem(ctx, item)
		return
	}
	item.DeviceID = target.DeviceID
	item.CommandID = rec.CommandID
	item.Status = "queued"
	item.Error = ""
	item.Attempts++
	item.StartedAt = now
	item.FinishedAt = 0
	item.UpdatedAt = now
	_ = s.store.UpdateJobItem(ctx, item)
}

// FlushWaitingGate replays waiting_gate items for siteKey as soon as its Gate comes online.
// Idle sites with no waiting items incur zero writes.
func (s *Service) FlushWaitingGate(ctx context.Context, siteKey, deviceID string) (int, error) {
	if s.dispatcher == nil || strings.TrimSpace(siteKey) == "" || strings.TrimSpace(deviceID) == "" {
		return 0, nil
	}
	waiting, err := s.store.ListWaitingGateItemsBySite(ctx, siteKey, 50)
	if err != nil || len(waiting) == 0 {
		return 0, err
	}
	dispatched := 0
	touchedJobs := map[string]struct{}{}
	for _, it := range waiting {
		job, err := s.store.GetJob(ctx, it.JobID)
		if err != nil {
			continue
		}
		target := SiteTarget{
			SiteID:     it.SiteID,
			SiteKey:    siteKey,
			SiteName:   it.SiteName,
			DeviceID:   deviceID,
			GateOnline: true,
		}
		s.dispatchOne(ctx, *job, it, target)
		dispatched++
		touchedJobs[it.JobID] = struct{}{}
	}
	for jobID := range touchedJobs {
		_ = s.recomputeJobStatus(ctx, jobID)
	}
	return dispatched, nil
}

// RetryItem retries a failed or waiting_gate batch item using a fresh idempotency op_id.
func (s *Service) RetryItem(ctx context.Context, op platform.OperatorPrincipal, jobID, rawSiteKey string) error {
	siteKey, err := platform.ParseFleetID(rawSiteKey)
	if err != nil {
		return err
	}
	now := s.nowFn()
	targets, err := s.store.GetSitesByKeys(ctx, []string{siteKey}, now.Add(-s.onlineAfter).Unix())
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return platform.Fail(404, "not_found")
	}
	siteID := targets[0].SiteID
	if err := platform.CheckAccess(op, platform.ActionBatchExecute, siteID); err != nil {
		s.audit(ctx, op, "job.retry", siteID, "batch_job", jobID, platform.AuditResultDenied, 403, "not_allowed")
		return err
	}
	job, err := s.store.GetJob(ctx, strings.TrimSpace(jobID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return platform.Fail(404, "not_found")
		}
		return err
	}
	item, err := s.store.GetJobItem(ctx, job.JobID, siteID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return platform.Fail(404, "not_found")
		}
		return err
	}
	if item.Status != "failed" && item.Status != "waiting_gate" {
		return platform.Fail(409, "conflict")
	}
	if s.dispatcher == nil {
		return platform.Fail(503, "service_unavailable")
	}
	item.OpID = fmt.Sprintf("%s-s%d-a%d", job.JobID, siteID, item.Attempts+1)
	item.CommandID = ""
	item.Error = ""
	item.DurationMS = nil
	item.FinishedAt = 0
	s.dispatchOne(ctx, *job, *item, targets[0])
	_ = s.recomputeJobStatus(ctx, job.JobID)
	s.audit(ctx, op, "job.retry", siteID, "batch_job_item", item.OpID, platform.AuditResultSuccess, 200, "")
	return nil
}

// SyncJobResults polls command statuses from gatehub and writes terminal results back to items.
// Idle scans perform zero writes when statuses have not changed.
func (s *Service) SyncJobResults(ctx context.Context) (int, error) {
	if s.dispatcher == nil {
		return 0, nil
	}
	active, err := s.store.ListItemsByStatus(ctx, []string{"queued", "running"}, 100)
	if err != nil || len(active) == 0 {
		return 0, err
	}
	updated := 0
	touchedJobs := map[string]struct{}{}
	now := s.nowFn().Unix()
	for _, it := range active {
		if it.CommandID == "" {
			continue
		}
		cmd, err := s.dispatcher.GetCommand(ctx, it.CommandID)
		if err != nil {
			continue
		}
		nextStatus := it.Status
		nextErr := it.Error
		switch cmd.Status {
		case fleetproto.CommandStatusRunning:
			nextStatus = "running"
		case fleetproto.CommandStatusSucceeded:
			nextStatus = "succeeded"
			nextErr = ""
		case fleetproto.CommandStatusFailed, fleetproto.CommandStatusExpired, fleetproto.CommandStatusCancelled:
			nextStatus = "failed"
			nextErr = cmd.ErrorMessage
			if nextErr == "" {
				nextErr = cmd.ErrorCode
			}
			if nextErr == "" {
				nextErr = cmd.Status
			}
		}
		if nextStatus == it.Status && nextErr == it.Error {
			continue
		}
		it.Status = nextStatus
		it.Error = nextErr
		it.UpdatedAt = now
		if nextStatus == "succeeded" || nextStatus == "failed" {
			finished := cmd.CompletedAt
			if finished <= 0 {
				finished = now
			}
			it.FinishedAt = finished
			if it.StartedAt > 0 && finished >= it.StartedAt {
				dur := (finished - it.StartedAt) * 1000
				it.DurationMS = &dur
			}
		}
		if err := s.store.UpdateJobItem(ctx, it); err != nil {
			continue
		}
		updated++
		touchedJobs[it.JobID] = struct{}{}
	}
	for jobID := range touchedJobs {
		_ = s.recomputeJobStatus(ctx, jobID)
	}
	return updated, nil
}

func (s *Service) recomputeJobStatus(ctx context.Context, jobID string) error {
	job, err := s.store.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	items, err := s.store.ListJobItems(ctx, jobID)
	if err != nil {
		return err
	}
	var pending, succeeded, failed, skipped int
	for _, it := range items {
		switch it.Status {
		case "succeeded":
			succeeded++
		case "failed":
			failed++
		case "skipped":
			skipped++
		default:
			pending++
		}
	}
	next := job.Status
	finished := job.FinishedAt
	now := s.nowFn().Unix()
	switch {
	case pending > 0:
		next = "running"
		finished = 0
	case failed == 0:
		next = "completed"
		finished = now
	case succeeded == 0 && skipped == 0:
		next = "failed"
		finished = now
	default:
		next = "partial_failed"
		finished = now
	}
	if next == job.Status && finished == job.FinishedAt {
		return nil
	}
	job.Status = next
	job.FinishedAt = finished
	job.UpdatedAt = now
	return s.store.UpdateJob(ctx, *job)
}
