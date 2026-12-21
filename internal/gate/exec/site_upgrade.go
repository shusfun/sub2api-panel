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

// SiteUpgradePayload is the signed command payload for site.upgrade.
type SiteUpgradePayload struct {
	PlanID           string   `json:"plan_id"`
	WaveIndex        int      `json:"wave_index"`
	Version          string   `json:"version"`
	AssetSHA256      string   `json:"asset_sha256"`
	URLs             []string `json:"urls"`
	HealthTimeoutSec int      `json:"health_timeout_sec,omitempty"`
}

// SiteUpgradeResult is returned by site.upgrade.
type SiteUpgradeResult struct {
	PlanID          string       `json:"plan_id"`
	DeployMode      string       `json:"deploy_mode"`
	PreviousVersion string       `json:"previous_version,omitempty"`
	TargetVersion   string       `json:"target_version"`
	BackupRef       string       `json:"backup_ref,omitempty"`
	Health          HealthReport `json:"health"`
	RolledBack      bool         `json:"rolled_back"`
	RollbackError   string       `json:"rollback_error,omitempty"`
	Error           string       `json:"error,omitempty"`
}

// SiteRollbackPayload is the signed command payload for site.rollback.
type SiteRollbackPayload struct {
	PlanID           string `json:"plan_id"`
	BackupRef        string `json:"backup_ref"`
	TargetVersion    string `json:"target_version,omitempty"`
	HealthTimeoutSec int    `json:"health_timeout_sec,omitempty"`
}

// SiteRollbackResult is returned by site.rollback.
type SiteRollbackResult struct {
	PlanID     string       `json:"plan_id"`
	DeployMode string       `json:"deploy_mode"`
	BackupRef  string       `json:"backup_ref"`
	Health     HealthReport `json:"health"`
}

// ValidateUpgradePayload enforces version compatibility, valid SHA-256 digest, and HTTPS URLs.
func ValidateUpgradePayload(p SiteUpgradePayload) error {
	if _, err := compat.Check(p.Version); err != nil {
		return fmt.Errorf("target version unsupported: %w", err)
	}
	if !isLowerHexSHA256(p.AssetSHA256) {
		return errors.New("valid lowercase sha256 digest is required")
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

func isLowerHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validBackupRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 256 {
		return false
	}
	if strings.Contains(ref, "..") || strings.ContainsAny(ref, "\r\n\x00") {
		return false
	}
	return true
}

func newSiteUpgradeExecutor(deps SiteExecutorDeps) gate.ExecutorFunc {
	return func(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		if deps.UpgradeRunner == nil {
			return nil, newCmdError(errCodeCapabilityUnavailable, "site upgrade runner is not configured on this gate host", false)
		}
		var payload SiteUpgradePayload
		if err := strictUnmarshal(cmd.Payload, &payload); err != nil {
			return nil, fmt.Errorf("invalid site.upgrade payload: %w", err)
		}
		if err := ValidateUpgradePayload(payload); err != nil {
			return nil, err
		}
		deploy := DetectDeployment(deps.DeployFS, deps.DetectOptions)
		if deploy.Mode == DeployModeUnknown {
			return nil, newCmdError(errCodeCapabilityUnavailable, "unable to detect supported deployment mode (1panel/docker_compose/systemd)", false)
		}
		prevVer := ""
		if deps.CurrentVersion != nil {
			prevVer = deps.CurrentVersion()
		}
		backupRef, err := deps.UpgradeRunner.Backup(ctx, deploy)
		if err != nil {
			return nil, fmt.Errorf("pre-upgrade backup failed: %w", err)
		}
		artifact, err := deps.UpgradeRunner.DownloadAndVerify(ctx, payload.Version, payload.URLs, payload.AssetSHA256)
		if err != nil {
			return nil, fmt.Errorf("download and digest verify failed: %w", err)
		}

		res := SiteUpgradeResult{
			PlanID:          payload.PlanID,
			DeployMode:      deploy.Mode,
			PreviousVersion: prevVer,
			TargetVersion:   payload.Version,
			BackupRef:       backupRef,
		}

		applyErr := deps.UpgradeRunner.ApplyUpgrade(ctx, deploy, payload.Version, artifact)
		if applyErr == nil {
			timeout := defaultHealthWaitWindow
			if payload.HealthTimeoutSec > 0 && payload.HealthTimeoutSec <= 600 {
				timeout = time.Duration(payload.HealthTimeoutSec) * time.Second
			}
			hr, herr := deps.UpgradeRunner.WaitHealthy(ctx, payload.Version, timeout)
			res.Health = hr
			if herr != nil {
				applyErr = fmt.Errorf("post-upgrade health check failed: %w", herr)
			} else if !hr.Healthy {
				applyErr = errors.New("post-upgrade health check reported unhealthy")
			}
		}

		if applyErr != nil {
			res.Error = applyErr.Error()
			rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
			defer rbCancel()
			if rbErr := deps.UpgradeRunner.Rollback(rbCtx, deploy, backupRef); rbErr != nil {
				res.RolledBack = false
				res.RollbackError = rbErr.Error()
			} else {
				res.RolledBack = true
			}
			raw, _ := json.Marshal(res)
			return raw, applyErr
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
			return nil, fmt.Errorf("invalid site.rollback payload: %w", err)
		}
		if !validBackupRef(payload.BackupRef) {
			return nil, errors.New("invalid backup_ref")
		}
		deploy := DetectDeployment(deps.DeployFS, deps.DetectOptions)
		if deploy.Mode == DeployModeUnknown {
			return nil, newCmdError(errCodeCapabilityUnavailable, "unable to detect supported deployment mode", false)
		}
		if err := deps.UpgradeRunner.Rollback(ctx, deploy, payload.BackupRef); err != nil {
			return nil, fmt.Errorf("rollback failed: %w", err)
		}
		timeout := defaultHealthWaitWindow
		if payload.HealthTimeoutSec > 0 && payload.HealthTimeoutSec <= 600 {
			timeout = time.Duration(payload.HealthTimeoutSec) * time.Second
		}
		hr, err := deps.UpgradeRunner.WaitHealthy(ctx, payload.TargetVersion, timeout)
		if err != nil {
			return nil, fmt.Errorf("post-rollback health check failed: %w", err)
		}
		if !hr.Healthy {
			return nil, errors.New("post-rollback health check reported unhealthy")
		}
		return json.Marshal(SiteRollbackResult{
			PlanID:     payload.PlanID,
			DeployMode: deploy.Mode,
			BackupRef:  payload.BackupRef,
			Health:     hr,
		})
	}
}
