package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

const (
	defaultConcurrency = 4
	maxConcurrency     = 16
	defaultCommandTTL  = 15 * time.Minute
)

// PresenceReader batch-reads real-time Gate presence from gatehub KV.
type PresenceReader interface {
	Presence(ctx context.Context, deviceIDs []string) map[string]gatehub.DevicePresence
}

// CommandDispatcher matches gatehub.Hub.EnqueueCommand and command lookup.
type CommandDispatcher interface {
	EnqueueCommand(ctx context.Context, deviceID, opID string, kind fleetproto.CommandKind, payload any, ttl time.Duration) (*gatehub.CommandRecord, bool, error)
	GetCommand(ctx context.Context, commandID string) (*gatehub.CommandRecord, error)
}

// TOTPVerifier verifies a sensitive-action TOTP code. Implementations must fail closed.
type TOTPVerifier func(ctx context.Context, operatorID int64, code string, now time.Time) error

// AuditFunc records an append-only console audit event.
type AuditFunc func(ctx context.Context, entry platform.AuditEntry) error

// Options configures a jobs.Service.
type Options struct {
	Store      Store
	Dispatcher CommandDispatcher
	Presence   PresenceReader
	Snapshots  SnapshotReader
	DB         *ent.Client
	VerifyTOTP TOTPVerifier
	AuditFn    AuditFunc
	CommandTTL time.Duration
	NowFn      func() time.Time
}

// Service orchestrates configuration templates, drift ingestion, and batch jobs.
type Service struct {
	store      Store
	dispatcher CommandDispatcher
	presence   PresenceReader
	snapshots  SnapshotReader
	db         *ent.Client
	verifyTOTP TOTPVerifier
	auditFn    AuditFunc
	commandTTL time.Duration
	nowFn      func() time.Time
}

// NewService constructs a jobs.Service.
func NewService(opts Options) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("jobs store required")
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	ttl := opts.CommandTTL
	if ttl <= 0 {
		ttl = defaultCommandTTL
	}
	auditFn := opts.AuditFn
	if auditFn == nil && opts.DB != nil {
		db := opts.DB
		auditFn = func(ctx context.Context, entry platform.AuditEntry) error {
			return platform.RecordAuditEvent(ctx, db, entry)
		}
	}
	return &Service{
		store:      opts.Store,
		dispatcher: opts.Dispatcher,
		presence:   opts.Presence,
		snapshots:  opts.Snapshots,
		db:         opts.DB,
		verifyTOTP: opts.VerifyTOTP,
		auditFn:    auditFn,
		commandTTL: ttl,
		nowFn:      nowFn,
	}, nil
}

// PlanRequest defines POST /api/fleet/jobs/plan.
type PlanRequest struct {
	Operation   string         `json:"operation"`
	Params      map[string]any `json:"params"`
	Sites       []string       `json:"sites"`
	Concurrency int            `json:"concurrency,omitempty"`
}

// PlanItemView is the per-site preview returned by POST /api/fleet/jobs/plan.
type PlanItemView struct {
	SiteKey    string     `json:"site_key"`
	SiteName   string     `json:"site_name"`
	Changes    []DiffItem `json:"changes"`
	SkipReason *string    `json:"skip_reason"`
}

// PlanResponse is returned by POST /api/fleet/jobs/plan.
type PlanResponse struct {
	PlanID string         `json:"plan_id"`
	Items  []PlanItemView `json:"items"`
}

// JobSummaryView is returned by GET /api/fleet/jobs.
type JobSummaryView struct {
	ID         string `json:"id"`
	Operation  string `json:"operation"`
	Status     string `json:"status"`
	Total      int    `json:"total"`
	Succeeded  int    `json:"succeeded"`
	Failed     int    `json:"failed"`
	Waiting    int    `json:"waiting"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at"`
}

// JobItemDetailView is the per-site execution item in GET /api/fleet/jobs/{id}.
type JobItemDetailView struct {
	SiteKey    string  `json:"site_key"`
	SiteName   string  `json:"site_name"`
	Status     string  `json:"status"`
	Error      *string `json:"error"`
	DurationMS *int64  `json:"duration_ms"`
}

// JobDetailView is returned by GET /api/fleet/jobs/{id}.
type JobDetailView struct {
	ID        string              `json:"id"`
	Operation string              `json:"operation"`
	Status    string              `json:"status"`
	Items     []JobItemDetailView `json:"items"`
}

func (s *Service) applyPresence(ctx context.Context, targets []SiteTarget) []SiteTarget {
	if s.presence == nil || len(targets) == 0 {
		return targets
	}
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		if t.DeviceID != "" {
			ids = append(ids, t.DeviceID)
		}
	}
	if len(ids) == 0 {
		return targets
	}
	pres := s.presence.Presence(ctx, ids)
	for i := range targets {
		if targets[i].DeviceID == "" {
			targets[i].GateOnline = false
			continue
		}
		p := pres[targets[i].DeviceID]
		targets[i].GateOnline = p.Online
		if p.LastSeenAt > targets[i].LastSeenAt {
			targets[i].LastSeenAt = p.LastSeenAt
		}
	}
	return targets
}

// PlanJob computes per-site diffs from center snapshots and templates without dispatching commands.
func (s *Service) PlanJob(ctx context.Context, op platform.OperatorPrincipal, req PlanRequest) (*PlanResponse, error) {
	operation := strings.TrimSpace(req.Operation)
	if err := validateSupportedOperation(operation); err != nil {
		return nil, platform.FailField("operation", err.Error())
	}
	siteKeys, err := uniqueValidSiteKeys(req.Sites)
	if err != nil {
		return nil, err
	}
	if len(siteKeys) == 0 {
		return nil, platform.FailField("sites", "至少选择一个站点")
	}
	now := s.nowFn()
	targets, err := s.store.GetSitesByKeys(ctx, siteKeys)
	if err != nil {
		return nil, err
	}
	targets = s.applyPresence(ctx, targets)
	byKey := make(map[string]SiteTarget, len(targets))
	for _, t := range targets {
		byKey[t.SiteKey] = t
	}
	for _, sk := range siteKeys {
		target, ok := byKey[sk]
		if !ok {
			return nil, platform.Fail(404, "not_found")
		}
		if err := platform.CheckAccess(op, platform.ActionBatchExecute, target.SiteID); err != nil {
			s.audit(ctx, op, "job.plan", target.SiteID, "batch_job", operation, platform.AuditResultDenied, 403, "not_allowed")
			return nil, err
		}
	}
	var tpl *TemplateRecord
	if operation == OpApplyTemplate {
		tplID, ok := templateIDParam(req.Params, "template_id")
		if !ok || tplID <= 0 {
			return nil, platform.FailField("params.template_id", "必须指定有效 template_id")
		}
		var err error
		tpl, err = s.store.GetTemplate(ctx, tplID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, platform.Fail(404, "not_found")
			}
			return nil, err
		}
	}
	if (operation == OpUpstreamEnable || operation == OpUpstreamDisable) && strings.TrimSpace(strParam(req.Params, "upstream_host")) == "" {
		return nil, platform.FailField("params.upstream_host", "必须指定 upstream_host")
	}
	if operation == OpUserAction && strings.TrimSpace(strParam(req.Params, "action")) == "" {
		return nil, platform.FailField("params.action", "必须指定 action")
	}

	conc := req.Concurrency
	if conc <= 0 {
		conc = defaultConcurrency
	}
	if conc > maxConcurrency {
		conc = maxConcurrency
	}
	jobID := "job_" + randomHex(8)
	rawParams, _ := json.Marshal(req.Params)
	if req.Params == nil {
		rawParams = json.RawMessage(`{}`)
	}

	items := make([]JobItemRecord, 0, len(siteKeys))
	views := make([]PlanItemView, 0, len(siteKeys))
	for _, sk := range siteKeys {
		target := byKey[sk]
		res, err := s.planForSite(ctx, operation, req.Params, target, tpl)
		if err != nil {
			return nil, err
		}
		rawChanges, _ := json.Marshal(res.changes)
		status := "planned"
		var skipPtr *string
		if res.skipReason != "" {
			status = "skipped"
			r := res.skipReason
			skipPtr = &r
		}
		items = append(items, JobItemRecord{
			JobID:      jobID,
			OpID:       fmt.Sprintf("%s-s%d-a1", jobID, target.SiteID),
			SiteID:     target.SiteID,
			SiteKey:    target.SiteKey,
			SiteName:   target.SiteName,
			DeviceID:   target.DeviceID,
			Changes:    rawChanges,
			SkipReason: res.skipReason,
			Status:     status,
			CreatedAt:  now.Unix(),
			UpdatedAt:  now.Unix(),
		})
		views = append(views, PlanItemView{
			SiteKey:    target.SiteKey,
			SiteName:   target.SiteName,
			Changes:    res.changes,
			SkipReason: skipPtr,
		})
	}

	job := JobRecord{
		JobID:          jobID,
		Operation:      operation,
		Params:         rawParams,
		Concurrency:    conc,
		Status:         "planned",
		CreatedBy:      op.ID,
		CreatedByEmail: op.Email,
		CreatedAt:      now.Unix(),
		UpdatedAt:      now.Unix(),
	}
	if err := s.store.CreateJobWithItems(ctx, job, items); err != nil {
		return nil, err
	}
	s.audit(ctx, op, "job.plan", 0, "batch_job", jobID, platform.AuditResultSuccess, 200, "")
	return &PlanResponse{PlanID: jobID, Items: views}, nil
}

// ExecuteJob requires TOTP fail-closed verification, then dispatches signed Gate
// commands concurrently bounded by job.Concurrency. Offline Gates are marked waiting_gate.
func (s *Service) ExecuteJob(ctx context.Context, op platform.OperatorPrincipal, planID, totpCode string) (string, error) {
	job, err := s.store.GetJob(ctx, strings.TrimSpace(planID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", platform.Fail(404, "not_found")
		}
		return "", err
	}
	items, err := s.store.ListJobItems(ctx, job.JobID)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if err := platform.CheckAccess(op, platform.ActionBatchExecute, it.SiteID); err != nil {
			s.audit(ctx, op, "job.execute", it.SiteID, "batch_job", job.JobID, platform.AuditResultDenied, 403, "not_allowed")
			return "", err
		}
	}
	// Fail-closed TOTP verification: missing verifier or any error denies execution.
	if err := s.checkTOTP(ctx, op.ID, totpCode); err != nil {
		s.audit(ctx, op, "job.execute", 0, "batch_job", job.JobID, platform.AuditResultDenied, 403, "totp_required")
		return "", err
	}
	if job.Status != "planned" {
		return "", platform.Fail(409, "conflict")
	}
	if s.dispatcher == nil {
		return "", platform.Fail(503, "service_unavailable")
	}

	now := s.nowFn()
	job.Status = "running"
	job.ExecutedAt = now.Unix()
	job.UpdatedAt = now.Unix()
	if err := s.store.UpdateJob(ctx, *job); err != nil {
		return "", err
	}

	siteIDs := make([]int64, 0, len(items))
	for _, it := range items {
		if it.Status == "planned" {
			siteIDs = append(siteIDs, it.SiteID)
		}
	}
	targets, err := s.store.GetSitesByIDs(ctx, siteIDs)
	if err != nil {
		return "", err
	}
	targets = s.applyPresence(ctx, targets)
	targetMap := make(map[int64]SiteTarget, len(targets))
	for _, t := range targets {
		targetMap[t.SiteID] = t
	}

	s.dispatchBatch(ctx, *job, items, targetMap)
	_ = s.recomputeJobStatus(ctx, job.JobID)
	s.audit(ctx, op, "job.execute", 0, "batch_job", job.JobID, platform.AuditResultSuccess, 200, "")
	return job.JobID, nil
}

// GetJob returns job details scoped to the operator's granted sites.
func (s *Service) GetJob(ctx context.Context, op platform.OperatorPrincipal, jobID string) (*JobDetailView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) && !platform.CanAny(op, platform.ActionBatchExecute) {
		return nil, platform.Fail(403, "not_allowed")
	}
	job, err := s.store.GetJob(ctx, strings.TrimSpace(jobID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, platform.Fail(404, "not_found")
		}
		return nil, err
	}
	items, err := s.store.ListJobItems(ctx, job.JobID)
	if err != nil {
		return nil, err
	}
	out := make([]JobItemDetailView, 0, len(items))
	for _, it := range items {
		if !platform.Can(op, platform.ActionSiteRead, it.SiteID) && !platform.Can(op, platform.ActionBatchExecute, it.SiteID) {
			continue
		}
		var errPtr *string
		if it.Error != "" {
			e := it.Error
			errPtr = &e
		}
		out = append(out, JobItemDetailView{
			SiteKey:    it.SiteKey,
			SiteName:   it.SiteName,
			Status:     it.Status,
			Error:      errPtr,
			DurationMS: it.DurationMS,
		})
	}
	return &JobDetailView{
		ID:        job.JobID,
		Operation: job.Operation,
		Status:    job.Status,
		Items:     out,
	}, nil
}

// ListJobs returns recent batch jobs visible to the operator.
func (s *Service) ListJobs(ctx context.Context, op platform.OperatorPrincipal, limit int) ([]JobSummaryView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) && !platform.CanAny(op, platform.ActionBatchExecute) {
		return nil, platform.Fail(403, "not_allowed")
	}
	jobsList, err := s.store.ListJobs(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]JobSummaryView, 0, len(jobsList))
	for _, j := range jobsList {
		items, err := s.store.ListJobItems(ctx, j.JobID)
		if err != nil {
			continue
		}
		var succ, fail, wait int
		for _, it := range items {
			switch it.Status {
			case "succeeded":
				succ++
			case "failed":
				fail++
			case "waiting_gate", "queued", "running", "planned":
				wait++
			}
		}
		out = append(out, JobSummaryView{
			ID:         j.JobID,
			Operation:  j.Operation,
			Status:     j.Status,
			Total:      len(items),
			Succeeded:  succ,
			Failed:     fail,
			Waiting:    wait,
			CreatedAt:  j.CreatedAt,
			FinishedAt: j.FinishedAt,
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

func uniqueValidSiteKeys(in []string) ([]string, error) {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		key, err := platform.ParseFleetID(raw)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	slices.Sort(out)
	return out, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}
