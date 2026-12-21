package exec

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/gate/collect/compat"
	"sub2api-panel/internal/platform"
	officialent "sub2api-panel/official"
)

// HostUpgradeRunnerOptions configures the production Gate UpgradeRunner.
type HostUpgradeRunnerOptions struct {
	DataDir                     string
	OfficialURL                 string
	OfficialDatabaseURL         string
	OfficialDB                  *officialent.Client
	OfficialHTTPClient          *http.Client
	PublicHTTPClient            *http.Client
	DeployFS                    DeploymentFS
	UpgradeFS                   UpgradeFS
	Cmd                         CommandExecutor
	DetectOptions               DetectOptions
	Retention                   int
	HealthPollInterval          time.Duration
	MaxDownloadBytes            int64
	MaxDBBackupBytes            int64
	MaxDBRollbackTimeout        time.Duration
	ComposeImageRepo            string
	ComposeEnvFile              string
	SkipPullForLocalCompose     bool
	SkipDownloadForLocalCompose bool
	Now                         func() time.Time
	Logger                      *slog.Logger
}

// HostUpgradeRunner executes host-side backups, verified artifact downloads,
// systemd/compose/1Panel upgrades, health verification, and migration-gated rollback.
type HostUpgradeRunner struct {
	backupRoot                  string
	stagingDir                  string
	officialURL                 string
	officialDBURL               string
	officialDB                  *officialent.Client
	officialHTTP                *http.Client
	publicHTTP                  *http.Client
	ufs                         UpgradeFS
	cmd                         CommandExecutor
	retention                   int
	pollInterval                time.Duration
	maxDownloadBytes            int64
	maxDBBackupBytes            int64
	maxDBRollbackTimeout        time.Duration
	composeImageRepo            string
	composeEnvFile              string
	skipPullForLocalCompose     bool
	skipDownloadForLocalCompose bool
	now                         func() time.Time
	log                         *slog.Logger
}

// NewHostUpgradeRunner constructs a production UpgradeRunner with safe defaults.
// Public downloads always default to platform.NewPublicHTTPClient (SSRF-safe dialer).
func NewHostUpgradeRunner(opts HostUpgradeRunnerOptions) *HostUpgradeRunner {
	ufs := opts.UpgradeFS
	if ufs == nil {
		ufs = OSUpgradeFS{}
	}
	cmd := opts.Cmd
	if cmd == nil {
		cmd = OSCommandExecutor{}
	}
	pubHTTP := opts.PublicHTTPClient
	if pubHTTP == nil {
		pubHTTP = platform.NewPublicHTTPClient(2*time.Minute, 5)
	}
	offHTTP := opts.OfficialHTTPClient
	if offHTTP == nil {
		offHTTP = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	retention := opts.Retention
	if retention <= 0 {
		retention = defaultUpgradeRetention
	}
	pollInterval := opts.HealthPollInterval
	if pollInterval <= 0 {
		pollInterval = defaultHealthPollInterval
	}
	maxDownload := opts.MaxDownloadBytes
	if maxDownload <= 0 {
		maxDownload = defaultMaxDownloadBytes
	}
	maxDB := opts.MaxDBBackupBytes
	if maxDB <= 0 {
		maxDB = defaultMaxDBBackupBytes
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	maxDBRollback := resolveMaxDBRollbackTimeout(opts.MaxDBRollbackTimeout, os.Getenv, log)
	return &HostUpgradeRunner{
		backupRoot:                  filepath.Join(opts.DataDir, backupDirName),
		stagingDir:                  filepath.Join(opts.DataDir, stagingDirName),
		officialURL:                 strings.TrimRight(strings.TrimSpace(opts.OfficialURL), "/"),
		officialDBURL:               strings.TrimSpace(opts.OfficialDatabaseURL),
		officialDB:                  opts.OfficialDB,
		officialHTTP:                offHTTP,
		publicHTTP:                  pubHTTP,
		ufs:                         ufs,
		cmd:                         cmd,
		retention:                   retention,
		pollInterval:                pollInterval,
		maxDownloadBytes:            maxDownload,
		maxDBBackupBytes:            maxDB,
		maxDBRollbackTimeout:        maxDBRollback,
		composeImageRepo:            strings.TrimSpace(opts.ComposeImageRepo),
		composeEnvFile:              strings.TrimSpace(opts.ComposeEnvFile),
		skipPullForLocalCompose:     opts.SkipPullForLocalCompose,
		skipDownloadForLocalCompose: opts.SkipDownloadForLocalCompose,
		now:                         nowFn,
		log:                         log,
	}
}

// ProbeUpgradeCapabilities verifies host prerequisites before exposing site.upgrade/site.rollback.
// Returns detected deployment info and a sorted list of UpgradeReason* tokens when unavailable.
func ProbeUpgradeCapabilities(ctx context.Context, opts HostUpgradeRunnerOptions) (DeploymentInfo, []string) {
	dfs := opts.DeployFS
	if dfs == nil && opts.UpgradeFS != nil {
		dfs = opts.UpgradeFS
	}
	if dfs == nil {
		dfs = OSDeploymentFS{}
	}
	ufs := opts.UpgradeFS
	if ufs == nil {
		ufs = OSUpgradeFS{}
	}
	cmd := opts.Cmd
	if cmd == nil {
		cmd = OSCommandExecutor{}
	}

	var reasons []string
	if strings.TrimSpace(opts.OfficialURL) == "" {
		reasons = append(reasons, UpgradeReasonOfficialURLMissing)
	}
	deploy := DetectDeployment(dfs, opts.DetectOptions)
	if deploy.Mode == DeployModeUnknown {
		reasons = append(reasons, UpgradeReasonDeployUnknown)
	}
	backupRoot := filepath.Join(opts.DataDir, backupDirName)
	if strings.TrimSpace(opts.DataDir) == "" || ufs.CreateTempCheck(backupRoot) != nil {
		reasons = append(reasons, UpgradeReasonBackupDirUnwritable)
	}

	switch deploy.Mode {
	case DeployModeSystemd:
		if _, err := cmd.LookPath("systemctl"); err != nil {
			reasons = append(reasons, UpgradeReasonSystemctlUnavailable)
		}
		if deploy.BinaryPath == "" || ufs.CreateTempCheck(filepath.Dir(deploy.BinaryPath)) != nil {
			reasons = append(reasons, UpgradeReasonBinaryUnwritable)
		}
		if strings.TrimSpace(opts.OfficialDatabaseURL) != "" {
			if _, err := cmd.LookPath("pg_dump"); err != nil {
				reasons = append(reasons, UpgradeReasonPgDumpUnavailable)
			} else if _, err := cmd.LookPath("pg_restore"); err != nil {
				reasons = append(reasons, UpgradeReasonPgDumpUnavailable)
			}
		}
	case DeployModeDockerCompose, DeployMode1Panel:
		if _, err := cmd.LookPath("docker"); err != nil {
			reasons = append(reasons, UpgradeReasonDockerUnavailable)
		} else {
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, _, err := cmd.Run(probeCtx, nil, "docker", "compose", "version")
			cancel()
			if err != nil {
				reasons = append(reasons, UpgradeReasonDockerUnavailable)
			}
		}
		if deploy.ComposeFile == "" || ufs.CreateTempCheck(filepath.Dir(deploy.ComposeFile)) != nil {
			reasons = append(reasons, UpgradeReasonComposeUnwritable)
		}
	}

	sort.Strings(reasons)
	return deploy, reasons
}

// Backup saves official database (when reachable via pg_dump or compose postgres),
// program binary/compose manifest, and config files into Gate's backup directory with retention.
func (r *HostUpgradeRunner) Backup(ctx context.Context, deploy DeploymentInfo) (string, error) {
	if deploy.Mode == DeployModeUnknown {
		return "", newUpgradeError(errCodeUpgradeDeployUnknown, "unable to detect supported deployment mode", false, errors.New("unknown deploy mode"))
	}
	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	now := r.now().UTC()
	ref := fmt.Sprintf("bak-%s-%s", now.Format("20060102T150405Z"), hex.EncodeToString(rnd[:]))
	dir := filepath.Join(r.backupRoot, ref)
	if err := r.ufs.MkdirAll(dir, 0o700); err != nil {
		return "", newUpgradeError(errCodeUpgradeBackupFailed, "failed to create backup directory", false, err)
	}

	manifest := backupManifest{
		BackupRef:  ref,
		DeployMode: deploy.Mode,
		CreatedAt:  now.Unix(),
		WorkDir:    deploy.WorkDir,
		UnitPath:   deploy.UnitPath,
		BinaryPath: deploy.BinaryPath,
	}

	switch deploy.Mode {
	case DeployModeSystemd:
		if err := r.backupSystemdFiles(dir, deploy, &manifest); err != nil {
			_ = r.ufs.RemoveAll(dir)
			return "", err
		}
	case DeployModeDockerCompose, DeployMode1Panel:
		if err := r.backupComposeFiles(dir, deploy, &manifest); err != nil {
			_ = r.ufs.RemoveAll(dir)
			return "", err
		}
	default:
		_ = r.ufs.RemoveAll(dir)
		return "", newUpgradeError(errCodeUpgradeDeployUnknown, "unsupported deployment mode", false, errors.New(deploy.Mode))
	}

	manifest.PreMigrationID = r.readMigrationState(ctx, deploy, manifest)
	if r.officialURL != "" {
		if healthy, ver, _ := r.probeOfficialHealth(ctx); healthy && ver != "" {
			manifest.PreviousVersion = ver
		}
	}
	if err := r.backupDatabase(ctx, dir, deploy, &manifest); err != nil {
		_ = r.ufs.RemoveAll(dir)
		return "", err
	}

	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = r.ufs.RemoveAll(dir)
		return "", newUpgradeError(errCodeUpgradeBackupFailed, "failed to encode backup manifest", false, err)
	}
	if err := r.ufs.WriteFileAtomic(filepath.Join(dir, backupManifestFile), raw, 0o600); err != nil {
		_ = r.ufs.RemoveAll(dir)
		return "", newUpgradeError(errCodeUpgradeBackupFailed, "failed to write backup manifest", false, err)
	}

	pruneBackups(r.ufs, r.backupRoot, r.retention)
	return ref, nil
}

// DownloadAndVerify validates version compatibility and SHA-256 format, then downloads
// and verifies the release artifact via the SSRF-safe public HTTP client.
func (r *HostUpgradeRunner) DownloadAndVerify(ctx context.Context, version string, urls []string, expectedSHA256 string) (string, error) {
	if _, err := compat.Check(version); err != nil {
		return "", newUpgradeError(errCodeUpgradeUnsupportedVersion, "target version is outside supported compatibility range", false, err)
	}
	if !isLowerHexSHA256(strings.ToLower(strings.TrimSpace(expectedSHA256))) {
		return "", newUpgradeError(errCodeUpgradeInvalidChecksum, "valid lowercase sha256 digest is required", false, errors.New("invalid digest"))
	}
	if r.skipDownloadForLocalCompose {
		return "local:" + normalizeVersionTag(version), nil
	}
	return downloadAndVerifyArtifact(ctx, r.publicHTTP, r.ufs, r.stagingDir, version, urls, expectedSHA256, r.maxDownloadBytes)
}

// ApplyUpgrade performs host-side upgrade for systemd, docker_compose, or 1panel deployments.
func (r *HostUpgradeRunner) ApplyUpgrade(ctx context.Context, deploy DeploymentInfo, version, artifactPath string) error {
	if _, err := compat.Check(version); err != nil {
		return newUpgradeError(errCodeUpgradeUnsupportedVersion, "target version is outside supported compatibility range", false, err)
	}
	switch deploy.Mode {
	case DeployModeSystemd:
		return r.applySystemdUpgrade(ctx, deploy, artifactPath)
	case DeployModeDockerCompose, DeployMode1Panel:
		return r.applyComposeUpgrade(ctx, deploy, version)
	default:
		return newUpgradeError(errCodeUpgradeDeployUnknown, "unsupported deployment mode", false, errors.New(deploy.Mode))
	}
}

func (r *HostUpgradeRunner) applySystemdUpgrade(ctx context.Context, deploy DeploymentInfo, artifactPath string) error {
	if deploy.BinaryPath == "" || artifactPath == "" {
		return newUpgradeError(errCodeUpgradeApplyFailed, "binary path or artifact is missing", false, errors.New("missing path"))
	}
	unit := systemdUnitName(deploy.UnitPath)
	_, _, _ = r.cmd.Run(ctx, nil, "systemctl", "stop", unit)

	staged := filepath.Join(filepath.Dir(deploy.BinaryPath), "."+filepath.Base(deploy.BinaryPath)+".new")
	if err := r.ufs.CopyFile(artifactPath, staged, 0o755); err != nil {
		return newUpgradeError(errCodeUpgradeApplyFailed, "failed to stage new binary", false, err)
	}
	if err := r.ufs.Rename(staged, deploy.BinaryPath); err != nil {
		_ = r.ufs.Remove(staged)
		return newUpgradeError(errCodeUpgradeApplyFailed, "failed to atomically replace binary", false, err)
	}
	_ = r.ufs.Remove(artifactPath)
	if _, _, err := r.cmd.Run(ctx, nil, "systemctl", "start", unit); err != nil {
		return newUpgradeError(errCodeUpgradeApplyFailed, "failed to start systemd service", false, err)
	}
	return nil
}

func (r *HostUpgradeRunner) applyComposeUpgrade(ctx context.Context, deploy DeploymentInfo, version string) error {
	raw, err := r.ufs.ReadFile(deploy.ComposeFile)
	if err != nil {
		return newUpgradeError(errCodeUpgradeApplyFailed, "failed to read compose file", false, err)
	}
	updated, _, _, newImage, err := rewriteComposeImageTag(string(raw), version, r.composeImageRepo)
	if err != nil {
		return err
	}
	if !r.skipPullForLocalCompose {
		if _, _, err := r.cmd.Run(ctx, nil, "docker", "pull", newImage); err != nil {
			return newUpgradeError(errCodeUpgradeApplyFailed, "failed to pull target container image", true, err)
		}
	}
	if err := r.ufs.WriteFileAtomic(deploy.ComposeFile, []byte(updated), 0o644); err != nil {
		return newUpgradeError(errCodeUpgradeApplyFailed, "failed to update compose file", false, err)
	}
	upArgs := []string{"up", "-d"}
	if r.skipPullForLocalCompose {
		upArgs = append(upArgs, "--pull", "never")
	}
	args := r.composeArgs(deploy.ComposeFile, upArgs...)
	if _, _, err := r.cmd.Run(ctx, nil, "docker", args...); err != nil {
		return newUpgradeError(errCodeUpgradeApplyFailed, "docker compose up failed", false, err)
	}
	return nil
}

func (r *HostUpgradeRunner) composeArgs(composeFile string, rest ...string) []string {
	args := []string{"compose", "-f", composeFile}
	if r.composeEnvFile != "" {
		args = append(args, "--env-file", r.composeEnvFile)
	}
	return append(args, rest...)
}

func (r *HostUpgradeRunner) loadBackupManifest(backupRef string) (string, backupManifest, error) {
	if !validBackupRef(backupRef) {
		return "", backupManifest{}, newUpgradeError(errCodeInvalidInput, "invalid backup reference", false, errors.New("invalid ref"))
	}
	dir := filepath.Join(r.backupRoot, backupRef)
	manifestRaw, err := r.ufs.ReadFile(filepath.Join(dir, backupManifestFile))
	if err != nil {
		return "", backupManifest{}, newUpgradeError(errCodeUpgradeRollbackFailed, "backup manifest not found", false, err)
	}
	var m backupManifest
	if err := json.Unmarshal(manifestRaw, &m); err != nil {
		return "", backupManifest{}, newUpgradeError(errCodeUpgradeRollbackFailed, "backup manifest corrupted", false, err)
	}
	return dir, m, nil
}

func (r *HostUpgradeRunner) backupDumpSize(dir string, m backupManifest) int64 {
	if m.DBBackupSizeBytes > 0 {
		return m.DBBackupSizeBytes
	}
	if m.DBBackupFile == "" {
		return 0
	}
	if st, err := r.ufs.Stat(filepath.Join(dir, m.DBBackupFile)); err == nil && !st.IsDir() {
		return st.Size()
	}
	return 0
}

// PlanRollbackTimeout determines whether rolling back backupRef requires a
// database restore and returns the corresponding timeout budget.
func (r *HostUpgradeRunner) PlanRollbackTimeout(ctx context.Context, deploy DeploymentInfo, backupRef string) (time.Duration, bool) {
	dir, m, err := r.loadBackupManifest(backupRef)
	if err != nil || m.DBBackupFile == "" || m.PreMigrationID == "" {
		return DefaultAppRollbackTimeout, false
	}
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), migrationProbeWindow)
	defer cancel()
	curMigration := r.readMigrationState(probeCtx, deploy, m)
	if curMigration == "" || curMigration == m.PreMigrationID {
		return DefaultAppRollbackTimeout, false
	}
	return DeriveDBRollbackTimeout(r.backupDumpSize(dir, m), r.maxDBRollbackTimeout), true
}

// Rollback implements UpgradeRunner.Rollback delegating to RollbackWithOutcome.
func (r *HostUpgradeRunner) Rollback(ctx context.Context, deploy DeploymentInfo, backupRef string) error {
	_, err := r.RollbackWithOutcome(ctx, deploy, backupRef)
	return err
}

// RollbackWithOutcome restores program and config from backupRef. When schema
// migrations are confirmed to have changed, it enforces strict ordering:
// stop_app -> terminate_db_connections -> restore_db -> restore_app_config ->
// start_app -> health_wait, and cleans up orphaned DB sessions on restore failure.
func (r *HostUpgradeRunner) RollbackWithOutcome(ctx context.Context, deploy DeploymentInfo, backupRef string) (RollbackOutcome, error) {
	dir, m, err := r.loadBackupManifest(backupRef)
	if err != nil {
		return RollbackOutcome{}, err
	}

	var outcome RollbackOutcome
	addStep := func(step, status, code, detail string, started time.Time) {
		outcome.Steps = append(outcome.Steps, UpgradeStepResult{
			Step:      step,
			Status:    status,
			Code:      code,
			Detail:    detail,
			StartedAt: started.Unix(),
			EndedAt:   r.now().UTC().Unix(),
		})
	}

	var dbSkipReason, dbSkipDetail string
	needsDBRestore := false
	if m.DBBackupFile == "" {
		dbSkipReason = "no_db_backup"
		dbSkipDetail = "no database backup present"
	} else {
		curMigration := r.readMigrationState(ctx, deploy, m)
		if m.PreMigrationID == "" || curMigration == "" {
			dbSkipReason = "migration_status_unknown"
			dbSkipDetail = "migration status unknown; skipped db restore"
		} else if curMigration == m.PreMigrationID {
			dbSkipReason = "migration_unchanged"
			dbSkipDetail = "schema migrations unchanged; skipped db restore"
		} else {
			needsDBRestore = true
		}
	}

	if !needsDBRestore {
		t0 := r.now().UTC()
		var restoreErr error
		switch deploy.Mode {
		case DeployModeSystemd:
			restoreErr = r.restoreSystemd(ctx, dir, deploy, m)
		case DeployModeDockerCompose, DeployMode1Panel:
			restoreErr = r.restoreCompose(ctx, dir, deploy, m)
		default:
			restoreErr = newUpgradeError(errCodeUpgradeDeployUnknown, "unsupported deployment mode", false, errors.New(deploy.Mode))
		}
		if restoreErr != nil {
			ce := controlledUpgradeError(restoreErr, errCodeUpgradeRollbackFailed, "failed to restore program and config")
			addStep("restore_app_config", "failed", ce.Code, ce.Message, t0)
			return outcome, ce
		}
		addStep("restore_app_config", "ok", "", "program and config restored", t0)
		outcome.DBRestoreReason = dbSkipReason
		addStep("restore_db", "skipped", "", dbSkipDetail, r.now().UTC())
		return outcome, nil
	}

	// 1. Stop app before touching database connections or schema.
	t0 := r.now().UTC()
	if err := r.stopApp(ctx, deploy, m); err != nil {
		ce := controlledUpgradeError(err, errCodeUpgradeRollbackFailed, "failed to stop app before database restore")
		addStep("stop_app", "failed", ce.Code, ce.Message, t0)
		return outcome, ce
	}
	addStep("stop_app", "ok", "", "app stopped before database restore", t0)

	// 2. Terminate lingering sessions connected to target DB (excluding current session).
	t0 = r.now().UTC()
	terminated, err := r.terminateDBConnections(ctx, deploy)
	if err != nil {
		ce := controlledUpgradeError(err, errCodeUpgradeRollbackFailed, "failed to terminate lingering database connections")
		addStep("terminate_db_connections", "failed", ce.Code, ce.Message, t0)
		return outcome, ce
	}
	addStep("terminate_db_connections", "ok", "", fmt.Sprintf("terminated %d connection(s)", terminated), t0)

	// 3. Restore database with size-derived timeout; clean up orphaned backends on failure.
	t0 = r.now().UTC()
	dbTimeout := DeriveDBRollbackTimeout(r.backupDumpSize(dir, m), r.maxDBRollbackTimeout)
	restoreCtx, restoreCancel := context.WithTimeout(ctx, dbTimeout)
	restoreDBErr := r.restoreDatabase(restoreCtx, filepath.Join(dir, m.DBBackupFile), deploy)
	restoreCancel()
	if restoreDBErr != nil {
		outcome.DBRestoreReason = "migration_changed_restore_failed"
		ce := controlledUpgradeError(restoreDBErr, errCodeUpgradeRollbackFailed, "database restore failed")
		addStep("restore_db", "failed", ce.Code, ce.Message, t0)
		tc := r.now().UTC()
		if n, cerr := r.cleanupAfterFailedDBRestore(deploy); cerr != nil {
			r.log.Warn("cleanup after failed db restore failed", "error", cerr)
			addStep("cleanup_db_connections", "failed", errCodeUpgradeRollbackFailed, "post-failure connection cleanup failed", tc)
		} else {
			addStep("cleanup_db_connections", "ok", "", fmt.Sprintf("terminated %d orphaned connection(s)", n), tc)
		}
		return outcome, ce
	}
	outcome.DBRestored = true
	outcome.DBRestoreReason = "migration_changed"
	addStep("restore_db", "ok", "", "database restored after migration change", t0)

	// 4. Restore program binary / compose manifest and config files.
	t0 = r.now().UTC()
	if err := r.restoreAppConfigOnly(dir, deploy, m); err != nil {
		ce := controlledUpgradeError(err, errCodeUpgradeRollbackFailed, "failed to restore program and config")
		addStep("restore_app_config", "failed", ce.Code, ce.Message, t0)
		return outcome, ce
	}
	addStep("restore_app_config", "ok", "", "program and config restored", t0)

	// 5. Start app.
	t0 = r.now().UTC()
	if err := r.startApp(ctx, deploy, m); err != nil {
		ce := controlledUpgradeError(err, errCodeUpgradeRollbackFailed, "failed to start app after restore")
		addStep("start_app", "failed", ce.Code, ce.Message, t0)
		return outcome, ce
	}
	addStep("start_app", "ok", "", "app started after restore", t0)

	// 6. Wait for official health check.
	t0 = r.now().UTC()
	hr, herr := r.WaitHealthy(ctx, m.PreviousVersion, defaultHealthWaitWindow)
	outcome.Health = hr
	if herr != nil {
		ce := controlledUpgradeError(herr, errCodeUpgradeHealthTimeout, "post-rollback health check failed")
		addStep("health_wait", "failed", ce.Code, ce.Message, t0)
		return outcome, ce
	}
	if !hr.Healthy {
		ce := newCmdError(errCodeUpgradeHealthTimeout, "post-rollback health check reported unhealthy", false)
		addStep("health_wait", "failed", ce.Code, ce.Message, t0)
		return outcome, ce
	}
	addStep("health_wait", "ok", "", "service healthy after rollback", t0)
	return outcome, nil
}

func systemdUnitName(unitPath string) string {
	base := filepath.Base(strings.TrimSpace(unitPath))
	if base == "" || base == "." || base == "/" {
		return "sub2api.service"
	}
	return base
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
