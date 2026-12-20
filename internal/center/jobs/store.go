package jobs

import (
	"context"
	"encoding/json"
	"errors"

	"sub2api-panel/ent"
	"sub2api-panel/ent/configtemplate"
	"sub2api-panel/ent/driftreport"
	"sub2api-panel/ent/sitetemplatebinding"
)

var (
	// ErrNotFound indicates a requested template, job, item, or site does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrConflict indicates an optimistic-lock version mismatch or unique constraint collision.
	ErrConflict = errors.New("conflict")
)

// TemplateRecord is the persistence model for ConfigTemplate.
type TemplateRecord struct {
	ID          int64
	Name        string
	Description string
	Version     int
	Config      map[string]any
	CreatedAt   int64
	UpdatedAt   int64
}

// BindingRecord is the persistence model for SiteTemplateBinding.
type BindingRecord struct {
	SiteKey        string
	TemplateID     int64
	AppliedVersion int
	AppliedAt      int64
	CreatedAt      int64
	UpdatedAt      int64
}

// DriftRecord is the persistence model for DriftReport.
type DriftRecord struct {
	SiteID        int64
	SiteKey       string
	TemplateID    int64
	Field         string
	TemplateValue json.RawMessage
	ActualValue   json.RawMessage
	Status        string // open, resolved
	DetectedAt    int64
	ResolvedAt    int64
}

// JobRecord is the persistence model for BatchJob.
type JobRecord struct {
	JobID          string
	Operation      string
	Params         json.RawMessage
	Concurrency    int
	Status         string
	CreatedBy      int64
	CreatedByEmail string
	ExecutedAt     int64
	FinishedAt     int64
	CreatedAt      int64
	UpdatedAt      int64
}

// JobItemRecord is the persistence model for BatchJobItem.
type JobItemRecord struct {
	JobID      string
	OpID       string
	SiteID     int64
	SiteKey    string
	SiteName   string
	DeviceID   string
	CommandID  string
	Changes    json.RawMessage
	SkipReason string
	Status     string
	Error      string
	Attempts   int
	DurationMS *int64
	StartedAt  int64
	FinishedAt int64
	CreatedAt  int64
	UpdatedAt  int64
}

// SiteTarget holds minimal site & Gate snapshot metadata used during planning and dispatch.
type SiteTarget struct {
	SiteID     int64
	SiteKey    string
	SiteName   string
	DeviceID   string
	GateOnline bool
	LastSeenAt int64
	ActualCfg  map[string]any // populated by optional snapshot provider
}

// Store abstracts Ent persistence so batch jobs and templates can be unit tested
// deterministically without a live database.
type Store interface {
	ListTemplates(ctx context.Context) ([]TemplateRecord, error)
	GetTemplate(ctx context.Context, id int64) (*TemplateRecord, error)
	CreateTemplate(ctx context.Context, rec TemplateRecord) (*TemplateRecord, error)
	UpdateTemplateCAS(ctx context.Context, id int64, expectedVersion int, name, description string, cfg map[string]any, updatedAt int64) (*TemplateRecord, error)

	ListBindings(ctx context.Context) ([]BindingRecord, error)
	GetBinding(ctx context.Context, siteKey string) (*BindingRecord, error)
	UpsertBinding(ctx context.Context, rec BindingRecord) error

	ListDrifts(ctx context.Context, siteIDs []int64, onlyOpen bool) ([]DriftRecord, error)
	UpsertDrift(ctx context.Context, rec DriftRecord) (changed bool, err error)
	ResolveDrift(ctx context.Context, siteID int64, field string, resolvedAt int64) (bool, error)

	CreateJobWithItems(ctx context.Context, job JobRecord, items []JobItemRecord) error
	GetJob(ctx context.Context, jobID string) (*JobRecord, error)
	ListJobs(ctx context.Context, limit int) ([]JobRecord, error)
	UpdateJob(ctx context.Context, job JobRecord) error

	ListJobItems(ctx context.Context, jobID string) ([]JobItemRecord, error)
	GetJobItem(ctx context.Context, jobID string, siteID int64) (*JobItemRecord, error)
	ListItemsByStatus(ctx context.Context, statuses []string, limit int) ([]JobItemRecord, error)
	ListWaitingGateItemsBySite(ctx context.Context, siteKey string, limit int) ([]JobItemRecord, error)
	UpdateJobItem(ctx context.Context, item JobItemRecord) error

	GetSitesByIDs(ctx context.Context, siteIDs []int64, onlineCutoffUnix int64) ([]SiteTarget, error)
	GetSitesByKeys(ctx context.Context, siteKeys []string, onlineCutoffUnix int64) ([]SiteTarget, error)
	UpdateSiteDriftCount(ctx context.Context, siteKey string, count int, updatedAt int64) error
}

type entStore struct {
	db *ent.Client
}

// NewEntStore backs jobs and templates with PostgreSQL via Ent.
func NewEntStore(db *ent.Client) Store {
	return &entStore{db: db}
}

func (s *entStore) ListTemplates(ctx context.Context) ([]TemplateRecord, error) {
	rows, err := s.db.ConfigTemplate.Query().Order(ent.Desc(configtemplate.FieldUpdatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TemplateRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toTemplateRecord(r))
	}
	return out, nil
}

func (s *entStore) GetTemplate(ctx context.Context, id int64) (*TemplateRecord, error) {
	row, err := s.db.ConfigTemplate.Get(ctx, int(id))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec := toTemplateRecord(row)
	return &rec, nil
}

func (s *entStore) CreateTemplate(ctx context.Context, rec TemplateRecord) (*TemplateRecord, error) {
	row, err := s.db.ConfigTemplate.Create().
		SetName(rec.Name).
		SetDescription(rec.Description).
		SetVersion(1).
		SetConfig(cloneMap(rec.Config)).
		SetCreatedAt(rec.CreatedAt).
		SetUpdatedAt(rec.UpdatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	out := toTemplateRecord(row)
	return &out, nil
}

func (s *entStore) UpdateTemplateCAS(ctx context.Context, id int64, expectedVersion int, name, description string, cfg map[string]any, updatedAt int64) (*TemplateRecord, error) {
	n, err := s.db.ConfigTemplate.Update().
		Where(configtemplate.IDEQ(int(id)), configtemplate.VersionEQ(expectedVersion)).
		SetName(name).
		SetDescription(description).
		SetConfig(cloneMap(cfg)).
		SetVersion(expectedVersion + 1).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	if n == 0 {
		exists, qerr := s.db.ConfigTemplate.Query().Where(configtemplate.IDEQ(int(id))).Exist(ctx)
		if qerr != nil {
			return nil, qerr
		}
		if !exists {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	return s.GetTemplate(ctx, id)
}

func (s *entStore) ListBindings(ctx context.Context) ([]BindingRecord, error) {
	rows, err := s.db.SiteTemplateBinding.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BindingRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, BindingRecord{
			SiteKey:        r.SiteKey,
			TemplateID:     r.TemplateID,
			AppliedVersion: r.AppliedVersion,
			AppliedAt:      r.AppliedAt,
			CreatedAt:      r.CreatedAt,
			UpdatedAt:      r.UpdatedAt,
		})
	}
	return out, nil
}

func (s *entStore) GetBinding(ctx context.Context, siteKey string) (*BindingRecord, error) {
	r, err := s.db.SiteTemplateBinding.Query().Where(sitetemplatebinding.SiteKeyEQ(siteKey)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &BindingRecord{
		SiteKey:        r.SiteKey,
		TemplateID:     r.TemplateID,
		AppliedVersion: r.AppliedVersion,
		AppliedAt:      r.AppliedAt,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}, nil
}

func (s *entStore) UpsertBinding(ctx context.Context, rec BindingRecord) error {
	existing, err := s.db.SiteTemplateBinding.Query().Where(sitetemplatebinding.SiteKeyEQ(rec.SiteKey)).Only(ctx)
	if ent.IsNotFound(err) {
		_, err = s.db.SiteTemplateBinding.Create().
			SetSiteKey(rec.SiteKey).
			SetTemplateID(rec.TemplateID).
			SetAppliedVersion(rec.AppliedVersion).
			SetAppliedAt(rec.AppliedAt).
			SetCreatedAt(rec.CreatedAt).
			SetUpdatedAt(rec.UpdatedAt).
			Save(ctx)
		return err
	}
	if err != nil {
		return err
	}
	_, err = s.db.SiteTemplateBinding.UpdateOne(existing).
		SetTemplateID(rec.TemplateID).
		SetAppliedVersion(rec.AppliedVersion).
		SetAppliedAt(rec.AppliedAt).
		SetUpdatedAt(rec.UpdatedAt).
		Save(ctx)
	return err
}

func (s *entStore) ListDrifts(ctx context.Context, siteIDs []int64, onlyOpen bool) ([]DriftRecord, error) {
	q := s.db.DriftReport.Query()
	if len(siteIDs) > 0 {
		q = q.Where(driftreport.SiteIDIn(siteIDs...))
	}
	if onlyOpen {
		q = q.Where(driftreport.StatusEQ(driftreport.StatusOpen))
	}
	rows, err := q.Order(ent.Desc(driftreport.FieldDetectedAt)).Limit(500).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DriftRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, DriftRecord{
			SiteID:        r.SiteID,
			SiteKey:       r.SiteKey,
			TemplateID:    r.TemplateID,
			Field:         r.Field,
			TemplateValue: r.TemplateValue,
			ActualValue:   r.ActualValue,
			Status:        string(r.Status),
			DetectedAt:    r.DetectedAt,
			ResolvedAt:    r.ResolvedAt,
		})
	}
	return out, nil
}

func (s *entStore) UpsertDrift(ctx context.Context, rec DriftRecord) (bool, error) {
	existing, err := s.db.DriftReport.Query().
		Where(driftreport.SiteIDEQ(rec.SiteID), driftreport.FieldEQ(rec.Field)).
		Only(ctx)
	if ent.IsNotFound(err) {
		_, err = s.db.DriftReport.Create().
			SetSiteID(rec.SiteID).
			SetSiteKey(rec.SiteKey).
			SetTemplateID(rec.TemplateID).
			SetField(rec.Field).
			SetTemplateValue(rec.TemplateValue).
			SetActualValue(rec.ActualValue).
			SetStatus(driftreport.StatusOpen).
			SetDetectedAt(rec.DetectedAt).
			SetResolvedAt(0).
			Save(ctx)
		return err == nil, err
	}
	if err != nil {
		return false, err
	}
	if existing.Status == driftreport.StatusOpen &&
		existing.TemplateID == rec.TemplateID &&
		jsonEqual(existing.TemplateValue, rec.TemplateValue) &&
		jsonEqual(existing.ActualValue, rec.ActualValue) {
		return false, nil
	}
	_, err = s.db.DriftReport.UpdateOne(existing).
		SetSiteKey(rec.SiteKey).
		SetTemplateID(rec.TemplateID).
		SetTemplateValue(rec.TemplateValue).
		SetActualValue(rec.ActualValue).
		SetStatus(driftreport.StatusOpen).
		SetDetectedAt(rec.DetectedAt).
		SetResolvedAt(0).
		Save(ctx)
	return err == nil, err
}

func (s *entStore) ResolveDrift(ctx context.Context, siteID int64, field string, resolvedAt int64) (bool, error) {
	n, err := s.db.DriftReport.Update().
		Where(
			driftreport.SiteIDEQ(siteID),
			driftreport.FieldEQ(field),
			driftreport.StatusEQ(driftreport.StatusOpen),
		).
		SetStatus(driftreport.StatusResolved).
		SetResolvedAt(resolvedAt).
		Save(ctx)
	return n > 0, err
}

func toTemplateRecord(r *ent.ConfigTemplate) TemplateRecord {
	return TemplateRecord{
		ID:          int64(r.ID),
		Name:        r.Name,
		Description: r.Description,
		Version:     r.Version,
		Config:      cloneMap(r.Config),
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}
