package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"sub2api-panel/internal/fleetproto"
)

// Supported batch job operations.
const (
	OpSyncRate        = "sync_rate"
	OpApplyTemplate   = "apply_template"
	OpUpstreamEnable  = "upstream_enable"
	OpUpstreamDisable = "upstream_disable"
	OpSyncModels      = "sync_models"
	OpUserAction      = "user_action"
)

// AccountSnapshotView is the minimal account metadata read by the planner from center snapshots.
type AccountSnapshotView struct {
	AccountID          int64
	Name               string
	UpstreamHost       string
	RateMicros         int64
	UpstreamRateMicros *int64
	Schedulable        bool
}

// SnapshotReader supplies read-only center snapshot views to the batch planner.
// It never calls remote site APIs.
type SnapshotReader interface {
	ListAccountsForSite(ctx context.Context, siteID int64) ([]AccountSnapshotView, error)
	GetSiteConfigSnapshot(ctx context.Context, siteID int64) (map[string]any, error)
}

type plannedSiteResult struct {
	changes    []DiffItem
	skipReason string
}

func (s *Service) planForSite(ctx context.Context, op string, params map[string]any, target SiteTarget, tpl *TemplateRecord) (plannedSiteResult, error) {
	switch op {
	case OpApplyTemplate:
		if tpl == nil {
			return plannedSiteResult{}, errors.New("template not loaded")
		}
		var actual map[string]any
		if s.snapshots != nil {
			cfg, err := s.snapshots.GetSiteConfigSnapshot(ctx, target.SiteID)
			if err != nil {
				return plannedSiteResult{}, err
			}
			actual = cfg
		}
		diffs := ComputeConfigDiff(actual, tpl.Config)
		if actual != nil && len(diffs) == 0 {
			return plannedSiteResult{changes: []DiffItem{}, skipReason: "already_matches_template"}, nil
		}
		if len(diffs) == 0 {
			// When no config snapshot exists yet, preview every desired template field.
			diffs = ComputeConfigDiff(nil, tpl.Config)
		}
		return plannedSiteResult{changes: diffs}, nil

	case OpSyncRate:
		if s.snapshots == nil {
			return plannedSiteResult{changes: []DiffItem{{
				Field: "account_rate_micros",
				From:  json.RawMessage(`"snapshot"`),
				To:    json.RawMessage(`"upstream_rate"`),
			}}}, nil
		}
		accounts, err := s.snapshots.ListAccountsForSite(ctx, target.SiteID)
		if err != nil {
			return plannedSiteResult{}, err
		}
		diffs := make([]DiffItem, 0)
		for _, a := range accounts {
			if a.UpstreamRateMicros == nil || *a.UpstreamRateMicros == a.RateMicros {
				continue
			}
			diffs = append(diffs, DiffItem{
				Field: fmt.Sprintf("account:%s.rate_micros", a.Name),
				From:  marshalRaw(a.RateMicros),
				To:    marshalRaw(*a.UpstreamRateMicros),
			})
		}
		if len(diffs) == 0 {
			return plannedSiteResult{changes: []DiffItem{}, skipReason: "no_rate_mismatch"}, nil
		}
		return plannedSiteResult{changes: diffs}, nil

	case OpUpstreamEnable, OpUpstreamDisable:
		host := strings.ToLower(strings.TrimSpace(strParam(params, "upstream_host")))
		if host == "" {
			return plannedSiteResult{}, errInvalidParam("upstream_host", "必须指定 upstream_host")
		}
		wantSched := op == OpUpstreamEnable
		if s.snapshots == nil {
			return plannedSiteResult{changes: []DiffItem{{
				Field: "upstream:" + host + ".schedulable",
				From:  marshalRaw(!wantSched),
				To:    marshalRaw(wantSched),
			}}}, nil
		}
		accounts, err := s.snapshots.ListAccountsForSite(ctx, target.SiteID)
		if err != nil {
			return plannedSiteResult{}, err
		}
		matched := 0
		diffs := make([]DiffItem, 0)
		for _, a := range accounts {
			if !strings.EqualFold(strings.TrimSpace(a.UpstreamHost), host) {
				continue
			}
			matched++
			if a.Schedulable != wantSched {
				diffs = append(diffs, DiffItem{
					Field: fmt.Sprintf("upstream:%s:%s.schedulable", host, a.Name),
					From:  marshalRaw(a.Schedulable),
					To:    marshalRaw(wantSched),
				})
			}
		}
		if matched == 0 {
			return plannedSiteResult{changes: []DiffItem{}, skipReason: "upstream_host_not_present"}, nil
		}
		if len(diffs) == 0 {
			return plannedSiteResult{changes: []DiffItem{}, skipReason: "already_in_target_state"}, nil
		}
		return plannedSiteResult{changes: diffs}, nil

	case OpSyncModels:
		return plannedSiteResult{changes: []DiffItem{{
			Field: "models_pricing",
			From:  json.RawMessage(`"current"`),
			To:    json.RawMessage(`"synced"`),
		}}}, nil

	case OpUserAction:
		action := strings.TrimSpace(strParam(params, "action"))
		if action == "" {
			return plannedSiteResult{}, errInvalidParam("action", "必须指定用户操作 action")
		}
		return plannedSiteResult{changes: []DiffItem{{
			Field: "user." + action,
			From:  json.RawMessage(`"current"`),
			To:    marshalRaw(params["params"]),
		}}}, nil

	default:
		return plannedSiteResult{}, errors.New("unsupported batch operation")
	}
}

func (s *Service) buildCommand(ctx context.Context, job JobRecord, item JobItemRecord) (fleetproto.CommandKind, any, error) {
	var params map[string]any
	if len(job.Params) > 0 {
		_ = json.Unmarshal(job.Params, &params)
	}
	switch job.Operation {
	case OpApplyTemplate:
		tplID, ok := int64Param(params, "template_id")
		if !ok || tplID <= 0 {
			return "", nil, errInvalidParam("template_id", "缺少有效 template_id")
		}
		tpl, err := s.store.GetTemplate(ctx, tplID)
		if err != nil {
			return "", nil, err
		}
		return fleetproto.CommandSiteConfigApply, map[string]any{
			"template_id":      tpl.ID,
			"template_version": tpl.Version,
			"desired":          tpl.Config,
		}, nil

	case OpSyncRate:
		return fleetproto.CommandAccountProbeSync, map[string]any{
			"job_id":    job.JobID,
			"operation": OpSyncRate,
			"params":    params,
		}, nil

	case OpUpstreamEnable, OpUpstreamDisable:
		return fleetproto.CommandAccountAction, map[string]any{
			"job_id":        job.JobID,
			"operation":     job.Operation,
			"upstream_host": strings.ToLower(strings.TrimSpace(strParam(params, "upstream_host"))),
			"schedulable":   job.Operation == OpUpstreamEnable,
		}, nil

	case OpSyncModels:
		return fleetproto.CommandAccountAction, map[string]any{
			"job_id":    job.JobID,
			"operation": OpSyncModels,
			"params":    params,
		}, nil

	case OpUserAction:
		return fleetproto.CommandUserAction, map[string]any{
			"job_id":  job.JobID,
			"site_id": item.SiteID,
			"action":  strings.TrimSpace(strParam(params, "action")),
			"params":  params["params"],
			"targets": params["targets"],
		}, nil

	default:
		return "", nil, errors.New("unsupported batch operation")
	}
}

func strParam(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func int64Param(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	switch v := m[key].(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case float64:
		if v < 0 || v != float64(int64(v)) {
			return 0, false
		}
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	default:
		return 0, false
	}
}
