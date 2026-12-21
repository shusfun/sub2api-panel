package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/gate/collect/compat"
)

// Deployment modes recognized by Gate on the site host.
const (
	DeployMode1Panel        = "1panel"
	DeployModeDockerCompose = "docker_compose"
	DeployModeSystemd       = "systemd"
	DeployModeUnknown       = "unknown"
)

const (
	defaultOnePanelDB       = "/opt/1panel/db/core.db"
	defaultOnePanelAppsDir  = "/opt/1panel/apps"
	defaultHealthWaitWindow = 90 * time.Second

	// Controlled upgrade/rollback command error codes sent to center.
	errCodeUpgradeUnsupportedVersion = "upgrade_unsupported_version"
	errCodeUpgradeInvalidChecksum    = "upgrade_invalid_checksum"
	errCodeUpgradeDownloadFailed     = "upgrade_download_failed"
	errCodeUpgradeBackupFailed       = "upgrade_backup_failed"
	errCodeUpgradeApplyFailed        = "upgrade_apply_failed"
	errCodeUpgradeHealthTimeout      = "upgrade_health_timeout"
	errCodeUpgradeRollbackFailed     = "upgrade_rollback_failed"
	errCodeUpgradeACLRestoreFailed   = "acl_restore_failed"
	errCodeUpgradeDeployUnknown      = "upgrade_deploy_unknown"

	msgACLRestoreFailed = "回滚后只读授权未恢复，需重跑 deploy/official-grants-ro.sql"

	// Controlled capability reason tokens reported in heartbeat missing_capabilities.
	UpgradeReasonDeployUnknown        = "upgrade_reason:deploy_unknown"
	UpgradeReasonBackupDirUnwritable  = "upgrade_reason:backup_dir_unwritable"
	UpgradeReasonDockerUnavailable    = "upgrade_reason:docker_unavailable"
	UpgradeReasonSystemctlUnavailable = "upgrade_reason:systemctl_unavailable"
	UpgradeReasonBinaryUnwritable     = "upgrade_reason:binary_unwritable"
	UpgradeReasonComposeUnwritable    = "upgrade_reason:compose_unwritable"
	UpgradeReasonPgDumpUnavailable    = "upgrade_reason:pg_dump_unavailable"
	UpgradeReasonOfficialURLMissing   = "upgrade_reason:official_url_missing"
	UpgradeReasonACLRestoreFailed     = "upgrade_reason:acl_restore_failed"
)

// DeploymentInfo describes the detected local Sub2API deployment topology.
type DeploymentInfo struct {
	Mode        string `json:"mode"`
	WorkDir     string `json:"work_dir,omitempty"`
	ComposeFile string `json:"compose_file,omitempty"`
	UnitPath    string `json:"unit_path,omitempty"`
	BinaryPath  string `json:"binary_path,omitempty"`
}

// DeploymentFS abstracts filesystem probes for deterministic unit testing.
type DeploymentFS interface {
	Stat(path string) (fs.FileInfo, error)
	ReadFile(path string) ([]byte, error)
	ReadDir(path string) ([]fs.DirEntry, error)
}

// OSDeploymentFS implements DeploymentFS against the real local filesystem.
type OSDeploymentFS struct{}

func (OSDeploymentFS) Stat(path string) (fs.FileInfo, error)      { return os.Stat(path) }
func (OSDeploymentFS) ReadFile(path string) ([]byte, error)       { return os.ReadFile(path) }
func (OSDeploymentFS) ReadDir(path string) ([]fs.DirEntry, error) { return os.ReadDir(path) }

// DetectOptions lets deployments or tests provide custom search locations.
type DetectOptions struct {
	OnePanelDBPath   string
	OnePanelAppsDir  string
	ComposeDirs      []string
	SystemdUnitPaths []string
}

// DetectDeployment inspects host markers to classify how Sub2API is deployed:
// 1Panel app, Docker Compose stack, systemd binary service, or unknown.
// Inspired by weir's panel_discovery.go without touching or modifying panel databases.
func DetectDeployment(dfs DeploymentFS, opts DetectOptions) DeploymentInfo {
	if dfs == nil {
		dfs = OSDeploymentFS{}
	}
	if info, ok := detect1Panel(dfs, opts); ok {
		return info
	}
	if info, ok := detectDockerCompose(dfs, opts); ok {
		return info
	}
	if info, ok := detectSystemd(dfs, opts); ok {
		return info
	}
	return DeploymentInfo{Mode: DeployModeUnknown}
}

func detect1Panel(dfs DeploymentFS, opts DetectOptions) (DeploymentInfo, bool) {
	dbPath := opts.OnePanelDBPath
	if dbPath == "" {
		dbPath = defaultOnePanelDB
	}
	if st, err := dfs.Stat(dbPath); err != nil || st.IsDir() {
		return DeploymentInfo{}, false
	}
	appsDir := opts.OnePanelAppsDir
	if appsDir == "" {
		appsDir = defaultOnePanelAppsDir
	}
	candidates := []string{
		filepath.Join(appsDir, "local", "sub2api"),
		filepath.Join(appsDir, "sub2api"),
	}
	if entries, err := dfs.ReadDir(appsDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() && strings.Contains(strings.ToLower(entry.Name()), "sub2api") {
				candidates = append(candidates, filepath.Join(appsDir, entry.Name()))
			}
		}
	}
	for _, dir := range candidates {
		if compose := findComposeInDir(dfs, dir); compose != "" {
			return DeploymentInfo{
				Mode:        DeployMode1Panel,
				WorkDir:     dir,
				ComposeFile: compose,
			}, true
		}
	}
	return DeploymentInfo{}, false
}

func detectDockerCompose(dfs DeploymentFS, opts DetectOptions) (DeploymentInfo, bool) {
	dirs := opts.ComposeDirs
	if len(dirs) == 0 {
		dirs = []string{"/opt/sub2api", "/srv/sub2api", "/app/sub2api", "/root/sub2api"}
	}
	for _, dir := range dirs {
		compose := findComposeInDir(dfs, dir)
		if compose == "" {
			continue
		}
		raw, err := dfs.ReadFile(compose)
		if err != nil {
			continue
		}
		if strings.Contains(strings.ToLower(string(raw)), "sub2api") {
			return DeploymentInfo{
				Mode:        DeployModeDockerCompose,
				WorkDir:     dir,
				ComposeFile: compose,
			}, true
		}
	}
	return DeploymentInfo{}, false
}

func findComposeInDir(dfs DeploymentFS, dir string) string {
	for _, name := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yaml", "compose.yml"} {
		full := filepath.Join(dir, name)
		if st, err := dfs.Stat(full); err == nil && !st.IsDir() {
			return full
		}
	}
	return ""
}

func detectSystemd(dfs DeploymentFS, opts DetectOptions) (DeploymentInfo, bool) {
	paths := opts.SystemdUnitPaths
	if len(paths) == 0 {
		paths = []string{
			"/etc/systemd/system/sub2api.service",
			"/lib/systemd/system/sub2api.service",
			"/usr/lib/systemd/system/sub2api.service",
		}
	}
	for _, p := range paths {
		raw, err := dfs.ReadFile(p)
		if err != nil {
			continue
		}
		execStart, workDir := parseSystemdUnit(string(raw))
		if execStart == "" {
			continue
		}
		return DeploymentInfo{
			Mode:       DeployModeSystemd,
			WorkDir:    workDir,
			UnitPath:   p,
			BinaryPath: execStart,
		}, true
	}
	return DeploymentInfo{}, false
}

func parseSystemdUnit(content string) (execStart, workDir string) {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if key, val, ok := strings.Cut(trimmed, "="); ok {
			key = strings.TrimSpace(key)
			val = strings.TrimSpace(val)
			switch key {
			case "ExecStart":
				if val != "" && execStart == "" {
					fields := strings.Fields(val)
					if len(fields) > 0 {
						execStart = strings.TrimPrefix(fields[0], "-")
					}
				}
			case "WorkingDirectory":
				if val != "" && workDir == "" {
					workDir = val
				}
			}
		}
	}
	return execStart, workDir
}

// HealthReport captures the result of waiting for official Sub2API health after upgrade/rollback.
type HealthReport struct {
	Healthy bool   `json:"healthy"`
	Version string `json:"version,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// UpgradeRunner abstracts host-side backup, verified artifact download, upgrade apply,
// rollback, and official health verification.
type UpgradeRunner interface {
	Backup(ctx context.Context, deploy DeploymentInfo) (string, error)
	DownloadAndVerify(ctx context.Context, version string, urls []string, expectedSHA256 string) (string, error)
	ApplyUpgrade(ctx context.Context, deploy DeploymentInfo, version, artifactPath string) error
	Rollback(ctx context.Context, deploy DeploymentInfo, backupRef string) error
	WaitHealthy(ctx context.Context, expectedVersion string, timeout time.Duration) (HealthReport, error)
}

// UpgradeStepResult records one step of a site.upgrade or site.rollback execution
// using controlled codes and sanitized summaries (no raw OS/stderr/credential leaks).
type UpgradeStepResult struct {
	Step      string `json:"step"`
	Status    string `json:"status"` // ok, failed, skipped
	Code      string `json:"code,omitempty"`
	Detail    string `json:"detail,omitempty"`
	StartedAt int64  `json:"started_at"`
	EndedAt   int64  `json:"ended_at"`
}

// RollbackOutcome reports database restoration decisions and step details for rollback.
type RollbackOutcome struct {
	DBRestored      bool                `json:"db_restored"`
	DBRestoreReason string              `json:"db_restore_reason,omitempty"`
	Health          HealthReport        `json:"health,omitempty"`
	Steps           []UpgradeStepResult `json:"steps,omitempty"`
}

// RollbackReporter is an optional extension of UpgradeRunner returning structured
// rollback outcome (including whether DB restore ran after confirming migrations).
type RollbackReporter interface {
	RollbackWithOutcome(ctx context.Context, deploy DeploymentInfo, backupRef string) (RollbackOutcome, error)
}

// RollbackTimeoutPlanner is an optional extension of UpgradeRunner returning the
// timeout budget required to roll back backupRef (short for app/config-only,
// size-scaled for database restore).
type RollbackTimeoutPlanner interface {
	PlanRollbackTimeout(ctx context.Context, deploy DeploymentInfo, backupRef string) (time.Duration, bool)
}

// ACLRestoreStatusReporter is an optional extension of UpgradeRunner reporting
// whether the last DB-restore rollback failed to restore object-level ACLs.
type ACLRestoreStatusReporter interface {
	ACLRestoreFailed() bool
}

// SiteUpgradePayload is the signed command payload for site.upgrade.
type SiteUpgradePayload struct {
	PlanID                  string   `json:"plan_id"`
	WaveIndex               int      `json:"wave_index"`
	Version                 string   `json:"version"`
	AssetSHA256             string   `json:"asset_sha256"`
	URLs                    []string `json:"urls"`
	HealthTimeoutSec        int      `json:"health_timeout_sec,omitempty"`
	MaxDBRollbackTimeoutSec int      `json:"max_db_rollback_timeout_sec"`
}

// SiteUpgradeResult is returned by site.upgrade.
type SiteUpgradeResult struct {
	PlanID          string              `json:"plan_id"`
	DeployMode      string              `json:"deploy_mode"`
	PreviousVersion string              `json:"previous_version,omitempty"`
	TargetVersion   string              `json:"target_version"`
	BackupRef       string              `json:"backup_ref,omitempty"`
	Health          HealthReport        `json:"health"`
	RolledBack      bool                `json:"rolled_back"`
	RollbackError   string              `json:"rollback_error,omitempty"`
	DBRestored      bool                `json:"db_restored"`
	DBRestoreReason string              `json:"db_restore_reason,omitempty"`
	ErrorCode       string              `json:"error_code,omitempty"`
	Error           string              `json:"error,omitempty"`
	Steps           []UpgradeStepResult `json:"steps,omitempty"`
}

// SiteRollbackPayload is the signed command payload for site.rollback.
type SiteRollbackPayload struct {
	PlanID                  string `json:"plan_id"`
	BackupRef               string `json:"backup_ref"`
	TargetVersion           string `json:"target_version,omitempty"`
	HealthTimeoutSec        int    `json:"health_timeout_sec,omitempty"`
	MaxDBRollbackTimeoutSec int    `json:"max_db_rollback_timeout_sec"`
}

// SiteRollbackResult is returned by site.rollback.
type SiteRollbackResult struct {
	PlanID          string              `json:"plan_id"`
	DeployMode      string              `json:"deploy_mode"`
	BackupRef       string              `json:"backup_ref"`
	Health          HealthReport        `json:"health"`
	DBRestored      bool                `json:"db_restored"`
	DBRestoreReason string              `json:"db_restore_reason,omitempty"`
	Steps           []UpgradeStepResult `json:"steps,omitempty"`
}

// ValidateUpgradePayload enforces version compatibility, valid SHA-256 digest,
// HTTPS URLs, and a positive center-issued DB rollback timeout cap.
func ValidateUpgradePayload(p SiteUpgradePayload) error {
	if _, err := compat.Check(p.Version); err != nil {
		return fmt.Errorf("target version unsupported: %w", err)
	}
	if !isLowerHexSHA256(p.AssetSHA256) {
		return errors.New("valid lowercase sha256 digest is required")
	}
	if !isValidMaxDBRollbackTimeoutSec(p.MaxDBRollbackTimeoutSec) {
		return errors.New("max_db_rollback_timeout_sec is required and must be positive")
	}
	if len(p.URLs) == 0 {
		return errors.New("at least one download url is required")
	}
	for _, raw := range p.URLs {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fmt.Errorf("invalid upgrade download url")
		}
	}
	return nil
}

func newSiteUpgradeExecutor(deps SiteExecutorDeps) gate.ExecutorFunc {
	return func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		if deps.UpgradeRunner == nil {
			return nil, newCmdError(errCodeCapabilityUnavailable, "site upgrade runner is not configured on this gate host", false)
		}
		var payload SiteUpgradePayload
		if err := strictUnmarshal(cmd.Payload, &payload); err != nil {
			return nil, newCmdError(errCodeInvalidInput, "invalid site.upgrade payload", false)
		}
		res := SiteUpgradeResult{
			PlanID:        payload.PlanID,
			TargetVersion: payload.Version,
		}
		recordStep := func(step, status, code, detail string, started time.Time) {
			res.Steps = append(res.Steps, UpgradeStepResult{
				Step:      step,
				Status:    status,
				Code:      code,
				Detail:    detail,
				StartedAt: started.Unix(),
				EndedAt:   time.Now().UTC().Unix(),
			})
		}

		t0 := time.Now().UTC()
		if err := ValidateUpgradePayload(payload); err != nil {
			ce := validateUpgradePayloadCmdError(payload, err)
			recordStep("validate", "failed", ce.Code, ce.Message, t0)
			res.ErrorCode = ce.Code
			res.Error = ce.Message
			raw, _ := json.Marshal(res)
			return raw, ce
		}
		recordStep("validate", "ok", "", "payload validated", t0)

		t0 = time.Now().UTC()
		deploy := DetectDeployment(deps.DeployFS, deps.DetectOptions)
		if deploy.Mode == DeployModeUnknown {
			ce := newCmdError(errCodeUpgradeDeployUnknown, "unable to detect supported deployment mode (1panel/docker_compose/systemd)", false)
			recordStep("detect_deploy", "failed", ce.Code, ce.Message, t0)
			res.ErrorCode = ce.Code
			res.Error = ce.Message
			raw, _ := json.Marshal(res)
			return raw, ce
		}
		res.DeployMode = deploy.Mode
		recordStep("detect_deploy", "ok", "", deploy.Mode, t0)

		if deps.CurrentVersion != nil {
			res.PreviousVersion = deps.CurrentVersion()
		}

		t0 = time.Now().UTC()
		backupRef, err := deps.UpgradeRunner.Backup(ctx, deploy)
		if err != nil {
			ce := controlledUpgradeError(err, errCodeUpgradeBackupFailed, "pre-upgrade backup failed")
			recordStep("backup", "failed", ce.Code, ce.Message, t0)
			res.ErrorCode = ce.Code
			res.Error = ce.Message
			raw, _ := json.Marshal(res)
			return raw, ce
		}
		res.BackupRef = backupRef
		recordStep("backup", "ok", "", "backup completed", t0)

		t0 = time.Now().UTC()
		artifact, err := deps.UpgradeRunner.DownloadAndVerify(ctx, payload.Version, payload.URLs, payload.AssetSHA256)
		if err != nil {
			ce := controlledUpgradeError(err, errCodeUpgradeDownloadFailed, "download and digest verify failed")
			recordStep("download_verify", "failed", ce.Code, ce.Message, t0)
			res.ErrorCode = ce.Code
			res.Error = ce.Message
			raw, _ := json.Marshal(res)
			return raw, ce
		}
		recordStep("download_verify", "ok", "", "artifact verified", t0)

		var applyCE *fleetproto.CommandError
		t0 = time.Now().UTC()
		if err := deps.UpgradeRunner.ApplyUpgrade(ctx, deploy, payload.Version, artifact); err != nil {
			applyCE = controlledUpgradeError(err, errCodeUpgradeApplyFailed, "upgrade apply failed")
			recordStep("apply_upgrade", "failed", applyCE.Code, applyCE.Message, t0)
		} else {
			recordStep("apply_upgrade", "ok", "", "upgrade applied", t0)
			timeout := defaultHealthWaitWindow
			if payload.HealthTimeoutSec > 0 && payload.HealthTimeoutSec <= 600 {
				timeout = time.Duration(payload.HealthTimeoutSec) * time.Second
			}
			t0 = time.Now().UTC()
			hr, herr := deps.UpgradeRunner.WaitHealthy(ctx, payload.Version, timeout)
			res.Health = hr
			if herr != nil {
				applyCE = controlledUpgradeError(herr, errCodeUpgradeHealthTimeout, "post-upgrade health check failed")
				recordStep("health_wait", "failed", applyCE.Code, applyCE.Message, t0)
			} else if !hr.Healthy {
				applyCE = newCmdError(errCodeUpgradeHealthTimeout, "post-upgrade health check reported unhealthy", false)
				recordStep("health_wait", "failed", applyCE.Code, applyCE.Message, t0)
			} else {
				recordStep("health_wait", "ok", "", "service healthy at target version", t0)
			}
		}

		if applyCE != nil {
			res.ErrorCode = applyCE.Code
			res.Error = applyCE.Message
			rbBaseCtx := withRollbackMaxCap(context.WithoutCancel(ctx), time.Duration(payload.MaxDBRollbackTimeoutSec)*time.Second)
			rbTimeout := planRollbackTimeout(rbBaseCtx, deps.UpgradeRunner, deploy, backupRef)
			rbCtx, rbCancel := context.WithTimeout(rbBaseCtx, rbTimeout)
			defer rbCancel()
			t0 = time.Now().UTC()
			outcome, rbErr := runRollbackWithOptionalOutcome(rbCtx, deps.UpgradeRunner, deploy, backupRef)
			res.DBRestored = outcome.DBRestored
			res.DBRestoreReason = outcome.DBRestoreReason
			if outcome.Health.Healthy || outcome.Health.Detail != "" {
				res.Health = outcome.Health
			}
			if len(outcome.Steps) > 0 {
				res.Steps = append(res.Steps, outcome.Steps...)
			}
			if rbErr != nil {
				rbCE := controlledUpgradeError(rbErr, errCodeUpgradeRollbackFailed, "rollback failed")
				res.RolledBack = false
				res.RollbackError = rbCE.Message
				recordStep("rollback", "failed", rbCE.Code, rbCE.Message, t0)
			} else {
				res.RolledBack = true
				recordStep("rollback", "ok", "", "rolled back to backup", t0)
			}
			raw, _ := json.Marshal(res)
			return raw, applyCE
		}

		return json.Marshal(res)
	}
}

func newSiteRollbackExecutor(deps SiteExecutorDeps) gate.ExecutorFunc {
	return func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		if deps.UpgradeRunner == nil {
			return nil, newCmdError(errCodeCapabilityUnavailable, "site upgrade runner is not configured on this gate host", false)
		}
		var payload SiteRollbackPayload
		if err := strictUnmarshal(cmd.Payload, &payload); err != nil {
			return nil, newCmdError(errCodeInvalidInput, "invalid site.rollback payload", false)
		}
		if !validBackupRef(payload.BackupRef) {
			return nil, newCmdError(errCodeInvalidInput, "invalid backup_ref", false)
		}
		if !isValidMaxDBRollbackTimeoutSec(payload.MaxDBRollbackTimeoutSec) {
			return nil, newCmdError(errCodeInvalidInput, "max_db_rollback_timeout_sec is required and must be positive", false)
		}
		deploy := DetectDeployment(deps.DeployFS, deps.DetectOptions)
		if deploy.Mode == DeployModeUnknown {
			return nil, newCmdError(errCodeUpgradeDeployUnknown, "unable to detect supported deployment mode", false)
		}
		var steps []UpgradeStepResult
		rbBaseCtx := withRollbackMaxCap(ctx, time.Duration(payload.MaxDBRollbackTimeoutSec)*time.Second)
		rbTimeout := planRollbackTimeout(rbBaseCtx, deps.UpgradeRunner, deploy, payload.BackupRef)
		rbCtx, rbCancel := context.WithTimeout(rbBaseCtx, rbTimeout)
		t0 := time.Now().UTC()
		outcome, err := runRollbackWithOptionalOutcome(rbCtx, deps.UpgradeRunner, deploy, payload.BackupRef)
		rbCancel()
		steps = append(steps, outcome.Steps...)
		if err != nil {
			ce := controlledUpgradeError(err, errCodeUpgradeRollbackFailed, "rollback failed")
			steps = append(steps, UpgradeStepResult{
				Step:      "rollback",
				Status:    "failed",
				Code:      ce.Code,
				Detail:    ce.Message,
				StartedAt: t0.Unix(),
				EndedAt:   time.Now().UTC().Unix(),
			})
			raw, _ := json.Marshal(SiteRollbackResult{
				PlanID:          payload.PlanID,
				DeployMode:      deploy.Mode,
				BackupRef:       payload.BackupRef,
				Health:          outcome.Health,
				DBRestored:      outcome.DBRestored,
				DBRestoreReason: outcome.DBRestoreReason,
				Steps:           steps,
			})
			return raw, ce
		}
		steps = append(steps, UpgradeStepResult{
			Step:      "rollback",
			Status:    "ok",
			Detail:    "rollback applied",
			StartedAt: t0.Unix(),
			EndedAt:   time.Now().UTC().Unix(),
		})
		hr := outcome.Health
		if !hasHealthyStep(outcome.Steps) {
			timeout := defaultHealthWaitWindow
			if payload.HealthTimeoutSec > 0 && payload.HealthTimeoutSec <= 600 {
				timeout = time.Duration(payload.HealthTimeoutSec) * time.Second
			}
			t0 = time.Now().UTC()
			hr, err = deps.UpgradeRunner.WaitHealthy(ctx, payload.TargetVersion, timeout)
			if err != nil {
				return nil, controlledUpgradeError(err, errCodeUpgradeHealthTimeout, "post-rollback health check failed")
			}
			if !hr.Healthy {
				return nil, newCmdError(errCodeUpgradeHealthTimeout, "post-rollback health check reported unhealthy", false)
			}
			steps = append(steps, UpgradeStepResult{
				Step:      "health_wait",
				Status:    "ok",
				Detail:    "service healthy after rollback",
				StartedAt: t0.Unix(),
				EndedAt:   time.Now().UTC().Unix(),
			})
		}
		return json.Marshal(SiteRollbackResult{
			PlanID:          payload.PlanID,
			DeployMode:      deploy.Mode,
			BackupRef:       payload.BackupRef,
			Health:          hr,
			DBRestored:      outcome.DBRestored,
			DBRestoreReason: outcome.DBRestoreReason,
			Steps:           steps,
		})
	}
}
