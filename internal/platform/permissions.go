package platform

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/operatorrole"
)

const (
	RoleOwner    = "owner"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
	RoleIssuer   = "issuer"

	OperatorStatusActive   = "active"
	OperatorStatusDisabled = "disabled"
)

// Canonical authorization actions shared between backend handlers and frontend canX checks.
const (
	ActionSiteRead       = "site.read"
	ActionSiteWrite      = "site.write"
	ActionSiteCreate     = "site.create"
	ActionSiteDelete     = "site.delete"
	ActionGatePair       = "gate.pair"
	ActionGateRevoke     = "gate.revoke"
	ActionUserRead       = "user.read"
	ActionUserWrite      = "user.write"
	ActionPoolRead       = "pool.read"
	ActionPoolWrite      = "pool.write"
	ActionBatchExecute   = "batch.execute"
	ActionUpgradeExecute = "upgrade.execute"
	ActionGrantManage    = "grant.manage"
	ActionCodeIssue      = "code.issue"
	ActionAuditRead      = "audit.read"
	ActionOperatorManage = "operator.manage"
	ActionSystemSettings = "system.settings"
)

// AllActions lists every valid permission action in deterministic order.
var AllActions = []string{
	ActionSiteRead,
	ActionSiteWrite,
	ActionSiteCreate,
	ActionSiteDelete,
	ActionGatePair,
	ActionGateRevoke,
	ActionUserRead,
	ActionUserWrite,
	ActionPoolRead,
	ActionPoolWrite,
	ActionBatchExecute,
	ActionUpgradeExecute,
	ActionGrantManage,
	ActionCodeIssue,
	ActionAuditRead,
	ActionOperatorManage,
	ActionSystemSettings,
}

var validActions = func() map[string]bool {
	m := make(map[string]bool, len(AllActions))
	for _, a := range AllActions {
		m[a] = true
	}
	return m
}()

// RoleRuleTable is the single source of truth mapping each role to allowed actions.
var RoleRuleTable = map[string][]string{
	RoleOwner: slices.Clone(AllActions),
	RoleOperator: {
		ActionSiteRead,
		ActionSiteWrite,
		ActionUserRead,
		ActionUserWrite,
		ActionPoolRead,
		ActionPoolWrite,
		ActionBatchExecute,
		ActionAuditRead,
	},
	RoleViewer: {
		ActionSiteRead,
		ActionUserRead,
		ActionPoolRead,
		ActionAuditRead,
	},
	RoleIssuer: {
		ActionSiteRead,
		ActionCodeIssue,
	},
}

type RoleSpec struct {
	Code        string
	Name        string
	Description string
	AllSites    bool
	Actions     []string
}

var DefaultRoleSpecs = []RoleSpec{
	{Code: RoleOwner, Name: "站长", Description: "拥有全部站点与中控台管理权限", AllSites: true, Actions: RoleRuleTable[RoleOwner]},
	{Code: RoleOperator, Name: "运营", Description: "可管理授权站点配置、用户、货源与批量任务", AllSites: false, Actions: RoleRuleTable[RoleOperator]},
	{Code: RoleViewer, Name: "只读", Description: "可查看授权站点、用户、货源与审计记录", AllSites: false, Actions: RoleRuleTable[RoleViewer]},
	{Code: RoleIssuer, Name: "发码员", Description: "可在授权站点额度范围内发放卡密", AllSites: false, Actions: RoleRuleTable[RoleIssuer]},
}

var roleActionSets = func() map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(RoleRuleTable))
	for role, actions := range RoleRuleTable {
		set := make(map[string]bool, len(actions))
		for _, a := range actions {
			set[a] = true
		}
		out[role] = set
	}
	return out
}()

// OperatorGrant binds a role to a site scope (SiteID == 0 means all sites).
type OperatorGrant struct {
	RoleCode string `json:"role_code"`
	SiteID   int64  `json:"site_id"`
}

// OperatorPrincipal is the authenticated console operator identity loaded from PostgreSQL.
type OperatorPrincipal struct {
	ID          int64           `json:"id"`
	Email       string          `json:"email"`
	DisplayName string          `json:"display_name,omitempty"`
	RoleCode    string          `json:"role_code"`
	Status      string          `json:"status"`
	TOTPEnabled bool            `json:"totp_enabled"`
	Grants      []OperatorGrant `json:"grants"`
}

// PermissionRule is exported to the frontend in GET /api/session so client canX
// checks use the exact same rule table enforced by backend write handlers.
// SiteKey == "" represents global/all-sites scope (equivalent to OperatorGrant.SiteID == 0);
// a non-empty SiteKey represents a specific site (Site.site_key is unique and non-empty).
type PermissionRule struct {
	RoleCode string   `json:"role_code"`
	SiteKey  string   `json:"site_key"`
	Actions  []string `json:"actions"`
}

type PermissionSnapshot struct {
	AllActions []string            `json:"all_actions"`
	RoleRules  map[string][]string `json:"role_rules"`
	Effective  []PermissionRule    `json:"effective"`
}

// Can returns true iff op is active and permitted to perform action on siteID.
// siteID == 0 represents global/console-level scope; siteID > 0 represents a specific site.
// Unknown actions, negative siteIDs, and disabled operators are always denied.
func Can(op OperatorPrincipal, action string, siteID int64) bool {
	if op.ID <= 0 || op.Status != OperatorStatusActive {
		return false
	}
	if !validActions[action] || siteID < 0 {
		return false
	}
	if op.RoleCode == RoleOwner {
		return true
	}
	for _, g := range op.Grants {
		if g.SiteID < 0 {
			continue
		}
		if g.SiteID != 0 && (siteID == 0 || g.SiteID != siteID) {
			continue
		}
		if roleActionSets[g.RoleCode][action] {
			return true
		}
	}
	return false
}

// CanAny returns true iff op may perform action on at least one site (or globally).
// Useful for list endpoints that filter rows to the operator's granted sites.
func CanAny(op OperatorPrincipal, action string) bool {
	if op.ID <= 0 || op.Status != OperatorStatusActive || !validActions[action] {
		return false
	}
	if op.RoleCode == RoleOwner {
		return true
	}
	for _, g := range op.Grants {
		if g.SiteID < 0 {
			continue
		}
		if roleActionSets[g.RoleCode][action] {
			return true
		}
	}
	return false
}

// AllowedSiteIDs returns (allSites=true, nil) when op has global scope for action,
// or (false, sorted unique site IDs) for site-scoped grants.
func AllowedSiteIDs(op OperatorPrincipal, action string) (bool, []int64) {
	if op.ID <= 0 || op.Status != OperatorStatusActive || !validActions[action] {
		return false, nil
	}
	if op.RoleCode == RoleOwner {
		return true, nil
	}
	seen := make(map[int64]struct{})
	for _, g := range op.Grants {
		if !roleActionSets[g.RoleCode][action] || g.SiteID < 0 {
			continue
		}
		if g.SiteID == 0 {
			return true, nil
		}
		seen[g.SiteID] = struct{}{}
	}
	if len(seen) == 0 {
		return false, nil
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return false, ids
}

// BuildPermissionSnapshot exports the canonical rule table and operator's effective grants.
// siteKeys maps site primary key IDs (> 0) to their unique non-empty site_key values.
// Site-scoped grants whose site_key cannot be resolved or fails segment validation are omitted
// (fail-closed) so they can never be misinterpreted as a global ("") grant.
func BuildPermissionSnapshot(op OperatorPrincipal, siteKeys map[int64]string) PermissionSnapshot {
	rules := make(map[string][]string, len(RoleRuleTable))
	for role, actions := range RoleRuleTable {
		rules[role] = slices.Clone(actions)
	}
	effective := make([]PermissionRule, 0, len(op.Grants)+1)
	if op.ID > 0 && op.Status == OperatorStatusActive {
		if op.RoleCode == RoleOwner {
			effective = append(effective, PermissionRule{
				RoleCode: RoleOwner,
				SiteKey:  "",
				Actions:  slices.Clone(RoleRuleTable[RoleOwner]),
			})
		} else {
			for _, g := range op.Grants {
				actions := RoleRuleTable[g.RoleCode]
				if len(actions) == 0 || g.SiteID < 0 {
					continue
				}
				siteKey := ""
				if g.SiteID > 0 {
					resolved, ok := siteKeys[g.SiteID]
					if !ok || !IsFleetSegmentID(resolved) {
						slog.Warn("omitting operator grant rule with unresolved site_key",
							"operator_id", op.ID,
							"role_code", g.RoleCode,
							"site_id", g.SiteID,
						)
						continue
					}
					siteKey = resolved
				}
				effective = append(effective, PermissionRule{
					RoleCode: g.RoleCode,
					SiteKey:  siteKey,
					Actions:  slices.Clone(actions),
				})
			}
		}
	}
	return PermissionSnapshot{
		AllActions: slices.Clone(AllActions),
		RoleRules:  rules,
		Effective:  effective,
	}
}

// CheckAccess enforces Can(op, action, siteID) and returns 403 not_allowed on denial.
func CheckAccess(op OperatorPrincipal, action string, siteID int64) error {
	if !Can(op, action, siteID) {
		return Fail(403, "not_allowed")
	}
	return nil
}

// EnsureDefaultRoles idempotently seeds the four fixed OperatorRole rows.
func EnsureDefaultRoles(ctx context.Context, db *ent.Client, now time.Time) error {
	if db == nil {
		return nil
	}
	ts := now.Unix()
	for _, spec := range DefaultRoleSpecs {
		code := operatorrole.Code(spec.Code)
		existing, err := db.OperatorRole.Query().Where(operatorrole.CodeEQ(code)).Only(ctx)
		if ent.IsNotFound(err) {
			if _, err := db.OperatorRole.Create().
				SetCode(code).
				SetName(spec.Name).
				SetDescription(spec.Description).
				SetAllSites(spec.AllSites).
				SetActions(slices.Clone(spec.Actions)).
				SetCreatedAt(ts).
				SetUpdatedAt(ts).
				Save(ctx); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if existing.Name != spec.Name || existing.Description != spec.Description || existing.AllSites != spec.AllSites || !slices.Equal(existing.Actions, spec.Actions) {
			if _, err := db.OperatorRole.UpdateOne(existing).
				SetName(spec.Name).
				SetDescription(spec.Description).
				SetAllSites(spec.AllSites).
				SetActions(slices.Clone(spec.Actions)).
				SetUpdatedAt(ts).
				Save(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
