package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"sub2api-panel/internal/platform"
)

// TemplateView is the whitelisted JSON representation returned by GET /api/fleet/templates.
type TemplateView struct {
	ID          int64                      `json:"id"`
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Version     int                        `json:"version"`
	Config      map[string]json.RawMessage `json:"config"`
	SiteCount   int                        `json:"site_count"`
	DriftCount  int                        `json:"drift_count"`
	UpdatedAt   int64                      `json:"updated_at"`
}

func templateConfigView(cfg map[string]any) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(cfg))
	for k, v := range cfg {
		out[k] = marshalRaw(v)
	}
	return out
}

// DriftView is the whitelisted JSON representation returned by drift queries.
type DriftView struct {
	SiteID        int64           `json:"site_id"`
	SiteKey       string          `json:"site_key"`
	TemplateID    int64           `json:"template_id"`
	Field         string          `json:"field"`
	TemplateValue any             `json:"template_value"`
	ActualValue   any             `json:"actual_value"`
	Status        string          `json:"status"`
	DetectedAt    int64           `json:"detected_at"`
}

// CreateTemplateInput defines the payload for creating a configuration template.
type CreateTemplateInput struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Config      map[string]any `json:"config"`
}

// UpdateTemplateInput defines the payload for optimistic-locked template updates.
type UpdateTemplateInput struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Version     int            `json:"version"`
	Config      map[string]any `json:"config"`
}

// ListTemplates returns templates enriched with binding counts and open drift counts.
func (s *Service) ListTemplates(ctx context.Context, op platform.OperatorPrincipal) ([]TemplateView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) {
		return nil, platform.Fail(403, "not_allowed")
	}
	tpls, err := s.store.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}
	bindings, err := s.store.ListBindings(ctx)
	if err != nil {
		return nil, err
	}
	allSites, allowedIDs := platform.AllowedSiteIDs(op, platform.ActionSiteRead)
	var driftFilter []int64
	if !allSites {
		driftFilter = allowedIDs
	}
	var drifts []DriftRecord
	if allSites || len(allowedIDs) > 0 {
		drifts, err = s.store.ListDrifts(ctx, driftFilter, true)
		if err != nil {
			return nil, err
		}
	}
	bindCount := map[int64]int{}
	for _, b := range bindings {
		bindCount[b.TemplateID]++
	}
	driftCount := map[int64]int{}
	for _, d := range drifts {
		driftCount[d.TemplateID]++
	}
	out := make([]TemplateView, 0, len(tpls))
	for _, t := range tpls {
		out = append(out, TemplateView{
			ID:          t.ID,
			Name:        t.Name,
			Description: t.Description,
			Version:     t.Version,
			Config:      templateConfigView(t.Config),
			SiteCount:   bindCount[t.ID],
			DriftCount:  driftCount[t.ID],
			UpdatedAt:   t.UpdatedAt,
		})
	}
	return out, nil
}

// CreateTemplate validates whitelist config fields and creates version 1.
func (s *Service) CreateTemplate(ctx context.Context, op platform.OperatorPrincipal, in CreateTemplateInput) (*TemplateView, error) {
	if err := platform.CheckAccess(op, platform.ActionSiteWrite, 0); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 80 {
		return nil, platform.FailField("name", "模板名称不能为空且不超过 80 字符")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 256 {
		return nil, platform.FailField("description", "模板说明不能超过 256 字符")
	}
	if err := ValidateTemplateConfig(in.Config); err != nil {
		return nil, platform.FailField("config", err.Error())
	}
	now := s.nowFn().Unix()
	rec, err := s.store.CreateTemplate(ctx, TemplateRecord{
		Name:        name,
		Description: desc,
		Version:     1,
		Config:      in.Config,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return nil, platform.Fail(409, "conflict")
		}
		return nil, err
	}
	s.audit(ctx, op, "template.create", 0, "config_template", name, platform.AuditResultSuccess, 201, "")
	return &TemplateView{
		ID:          rec.ID,
		Name:        rec.Name,
		Description: rec.Description,
		Version:     rec.Version,
		Config:      templateConfigView(rec.Config),
		UpdatedAt:   rec.UpdatedAt,
	}, nil
}

// UpdateTemplate updates a configuration template using optimistic locking.
// Returns HTTP 409 conflict when input.Version does not match the persisted version.
func (s *Service) UpdateTemplate(ctx context.Context, op platform.OperatorPrincipal, id int64, in UpdateTemplateInput) (*TemplateView, error) {
	if err := platform.CheckAccess(op, platform.ActionSiteWrite, 0); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, platform.Fail(400, "invalid_input")
	}
	if in.Version <= 0 {
		return nil, platform.FailField("version", "必须提供有效的当前版本号")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 80 {
		return nil, platform.FailField("name", "模板名称不能为空且不超过 80 字符")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 256 {
		return nil, platform.FailField("description", "模板说明不能超过 256 字符")
	}
	if err := ValidateTemplateConfig(in.Config); err != nil {
		return nil, platform.FailField("config", err.Error())
	}
	rec, err := s.store.UpdateTemplateCAS(ctx, id, in.Version, name, desc, in.Config, s.nowFn().Unix())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, platform.Fail(404, "not_found")
		}
		if errors.Is(err, ErrConflict) {
			s.audit(ctx, op, "template.update", 0, "config_template", name, platform.AuditResultDenied, 409, "version_conflict")
			return nil, platform.Fail(409, "conflict")
		}
		return nil, err
	}
	s.audit(ctx, op, "template.update", 0, "config_template", rec.Name, platform.AuditResultSuccess, 200, "")
	return &TemplateView{
		ID:          rec.ID,
		Name:        rec.Name,
		Description: rec.Description,
		Version:     rec.Version,
		Config:      templateConfigView(rec.Config),
		UpdatedAt:   rec.UpdatedAt,
	}, nil
}

// RecordDriftReport ingests a site.config_check result into DriftReport with zero
// write amplification when drift entries have not changed.
func (s *Service) RecordDriftReport(ctx context.Context, siteID int64, siteKey string, templateID int64, reported []DriftItem) error {
	if siteID <= 0 || siteKey == "" {
		return errors.New("invalid site identity for drift report")
	}
	now := s.nowFn().Unix()
	openNow := map[string]struct{}{}
	changed := false

	for _, item := range reported {
		field := strings.TrimSpace(item.Field)
		if field == "" {
			continue
		}
		openNow[field] = struct{}{}
		c, err := s.store.UpsertDrift(ctx, DriftRecord{
			SiteID:        siteID,
			SiteKey:       siteKey,
			TemplateID:    templateID,
			Field:         field,
			TemplateValue: item.TemplateValue,
			ActualValue:   item.ActualValue,
			Status:        "open",
			DetectedAt:    now,
		})
		if err != nil {
			return err
		}
		if c {
			changed = true
		}
	}

	existing, err := s.store.ListDrifts(ctx, []int64{siteID}, true)
	if err != nil {
		return err
	}
	for _, ex := range existing {
		if _, stillOpen := openNow[ex.Field]; !stillOpen {
			c, err := s.store.ResolveDrift(ctx, siteID, ex.Field, now)
			if err != nil {
				return err
			}
			if c {
				changed = true
			}
		}
	}

	if changed {
		return s.store.UpdateSiteDriftCount(ctx, siteKey, len(openNow), now)
	}
	return nil
}
