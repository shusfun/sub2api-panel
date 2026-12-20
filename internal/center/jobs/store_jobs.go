package jobs

import (
	"context"

	"sub2api-panel/ent"
	"sub2api-panel/ent/batchjob"
	"sub2api-panel/ent/batchjobitem"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
)

func (s *entStore) CreateJobWithItems(ctx context.Context, job JobRecord, items []JobItemRecord) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.BatchJob.Create().
		SetJobID(job.JobID).
		SetOperation(job.Operation).
		SetParams(job.Params).
		SetConcurrency(job.Concurrency).
		SetStatus(batchjob.Status(job.Status)).
		SetCreatedBy(job.CreatedBy).
		SetCreatedByEmail(job.CreatedByEmail).
		SetExecutedAt(job.ExecutedAt).
		SetFinishedAt(job.FinishedAt).
		SetCreatedAt(job.CreatedAt).
		SetUpdatedAt(job.UpdatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return ErrConflict
		}
		return err
	}
	for _, it := range items {
		b := tx.BatchJobItem.Create().
			SetJobID(it.JobID).
			SetOpID(it.OpID).
			SetSiteID(it.SiteID).
			SetSiteKey(it.SiteKey).
			SetSiteName(it.SiteName).
			SetDeviceID(it.DeviceID).
			SetCommandID(it.CommandID).
			SetChanges(it.Changes).
			SetSkipReason(it.SkipReason).
			SetStatus(batchjobitem.Status(it.Status)).
			SetError(it.Error).
			SetAttempts(it.Attempts).
			SetStartedAt(it.StartedAt).
			SetFinishedAt(it.FinishedAt).
			SetCreatedAt(it.CreatedAt).
			SetUpdatedAt(it.UpdatedAt)
		if it.DurationMS != nil {
			b.SetDurationMs(*it.DurationMS)
		}
		if _, err := b.Save(ctx); err != nil {
			if ent.IsConstraintError(err) {
				return ErrConflict
			}
			return err
		}
	}
	return tx.Commit()
}

func (s *entStore) GetJob(ctx context.Context, jobID string) (*JobRecord, error) {
	r, err := s.db.BatchJob.Query().Where(batchjob.JobIDEQ(jobID)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec := toJobRecord(r)
	return &rec, nil
}

func (s *entStore) ListJobs(ctx context.Context, limit int) ([]JobRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.BatchJob.Query().Order(ent.Desc(batchjob.FieldCreatedAt)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JobRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobRecord(r))
	}
	return out, nil
}

func (s *entStore) UpdateJob(ctx context.Context, job JobRecord) error {
	n, err := s.db.BatchJob.Update().
		Where(batchjob.JobIDEQ(job.JobID)).
		SetStatus(batchjob.Status(job.Status)).
		SetExecutedAt(job.ExecutedAt).
		SetFinishedAt(job.FinishedAt).
		SetUpdatedAt(job.UpdatedAt).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) ListJobItems(ctx context.Context, jobID string) ([]JobItemRecord, error) {
	rows, err := s.db.BatchJobItem.Query().
		Where(batchjobitem.JobIDEQ(jobID)).
		Order(ent.Asc(batchjobitem.FieldSiteID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JobItemRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobItemRecord(r))
	}
	return out, nil
}

func (s *entStore) GetJobItem(ctx context.Context, jobID string, siteID int64) (*JobItemRecord, error) {
	r, err := s.db.BatchJobItem.Query().
		Where(batchjobitem.JobIDEQ(jobID), batchjobitem.SiteIDEQ(siteID)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec := toJobItemRecord(r)
	return &rec, nil
}

func (s *entStore) ListItemsByStatus(ctx context.Context, statuses []string, limit int) ([]JobItemRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	enums := make([]batchjobitem.Status, 0, len(statuses))
	for _, st := range statuses {
		enums = append(enums, batchjobitem.Status(st))
	}
	rows, err := s.db.BatchJobItem.Query().
		Where(batchjobitem.StatusIn(enums...)).
		Order(ent.Asc(batchjobitem.FieldUpdatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JobItemRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobItemRecord(r))
	}
	return out, nil
}

func (s *entStore) ListWaitingGateItemsBySite(ctx context.Context, siteKey string, limit int) ([]JobItemRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.BatchJobItem.Query().
		Where(batchjobitem.SiteKeyEQ(siteKey), batchjobitem.StatusEQ(batchjobitem.StatusWaitingGate)).
		Order(ent.Asc(batchjobitem.FieldCreatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JobItemRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobItemRecord(r))
	}
	return out, nil
}

func (s *entStore) UpdateJobItem(ctx context.Context, item JobItemRecord) error {
	upd := s.db.BatchJobItem.Update().
		Where(batchjobitem.JobIDEQ(item.JobID), batchjobitem.SiteIDEQ(item.SiteID)).
		SetOpID(item.OpID).
		SetDeviceID(item.DeviceID).
		SetCommandID(item.CommandID).
		SetStatus(batchjobitem.Status(item.Status)).
		SetError(item.Error).
		SetAttempts(item.Attempts).
		SetStartedAt(item.StartedAt).
		SetFinishedAt(item.FinishedAt).
		SetUpdatedAt(item.UpdatedAt)
	if item.DurationMS != nil {
		upd.SetDurationMs(*item.DurationMS)
	} else {
		upd.ClearDurationMs()
	}
	n, err := upd.Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) GetSitesByKeys(ctx context.Context, siteKeys []string, onlineCutoffUnix int64) ([]SiteTarget, error) {
	if len(siteKeys) == 0 {
		return nil, nil
	}
	rows, err := s.db.Site.Query().Where(site.SiteKeyIn(siteKeys...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return s.hydrateSiteTargets(ctx, rows, onlineCutoffUnix)
}

func (s *entStore) hydrateSiteTargets(ctx context.Context, rows []*ent.Site, onlineCutoffUnix int64) ([]SiteTarget, error) {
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
	out := make([]SiteTarget, 0, len(rows))
	for _, r := range rows {
		st := SiteTarget{
			SiteID:   int64(r.ID),
			SiteKey:  r.SiteKey,
			SiteName: r.Name,
		}
		if dev, ok := devBySite[r.SiteKey]; ok {
			st.DeviceID = dev.DeviceID
			st.LastSeenAt = dev.LastSeenAt
			st.GateOnline = dev.LastSeenAt >= onlineCutoffUnix
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *entStore) GetSitesByIDs(ctx context.Context, siteIDs []int64, onlineCutoffUnix int64) ([]SiteTarget, error) {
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
	return s.hydrateSiteTargets(ctx, rows, onlineCutoffUnix)
}

func (s *entStore) UpdateSiteDriftCount(ctx context.Context, siteKey string, count int, updatedAt int64) error {
	_, err := s.db.Site.Update().
		Where(site.SiteKeyEQ(siteKey)).
		SetConfigDriftCount(count).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	return err
}

func toJobRecord(r *ent.BatchJob) JobRecord {
	return JobRecord{
		JobID:          r.JobID,
		Operation:      r.Operation,
		Params:         r.Params,
		Concurrency:    r.Concurrency,
		Status:         string(r.Status),
		CreatedBy:      r.CreatedBy,
		CreatedByEmail: r.CreatedByEmail,
		ExecutedAt:     r.ExecutedAt,
		FinishedAt:     r.FinishedAt,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}

func toJobItemRecord(r *ent.BatchJobItem) JobItemRecord {
	return JobItemRecord{
		JobID:      r.JobID,
		OpID:       r.OpID,
		SiteID:     r.SiteID,
		SiteKey:    r.SiteKey,
		SiteName:   r.SiteName,
		DeviceID:   r.DeviceID,
		CommandID:  r.CommandID,
		Changes:    r.Changes,
		SkipReason: r.SkipReason,
		Status:     string(r.Status),
		Error:      r.Error,
		Attempts:   r.Attempts,
		DurationMS: r.DurationMs,
		StartedAt:  r.StartedAt,
		FinishedAt: r.FinishedAt,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
}
