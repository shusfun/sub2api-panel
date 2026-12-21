package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/gate/collect/compat"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/schemamigration"
)

func (r *HostUpgradeRunner) backupSystemdFiles(dir string, deploy DeploymentInfo, m *backupManifest) error {
	if deploy.BinaryPath == "" {
		return newUpgradeError(errCodeUpgradeBackupFailed, "systemd binary path is empty", false, errors.New("empty binary path"))
	}
	if err := r.ufs.CopyFile(deploy.BinaryPath, filepath.Join(dir, "sub2api.bin"), 0o700); err != nil {
		return newUpgradeError(errCodeUpgradeBackupFailed, "failed to back up official binary", false, err)
	}
	m.BinaryBackup = "sub2api.bin"

	if deploy.UnitPath != "" {
		if err := r.ufs.CopyFile(deploy.UnitPath, filepath.Join(dir, "sub2api.service"), 0o600); err == nil {
			m.UnitBackup = "sub2api.service"
		}
	}
	r.backupOptionalConfigs(dir, m, []string{
		"/etc/sub2api/config.yaml",
		filepath.Join(deploy.WorkDir, "data", "config.yaml"),
		filepath.Join(deploy.WorkDir, "config.yaml"),
	})
	return nil
}

func (r *HostUpgradeRunner) backupComposeFiles(dir string, deploy DeploymentInfo, m *backupManifest) error {
	if deploy.ComposeFile == "" {
		return newUpgradeError(errCodeUpgradeBackupFailed, "compose file path is empty", false, errors.New("empty compose file"))
	}
	raw, err := r.ufs.ReadFile(deploy.ComposeFile)
	if err != nil {
		return newUpgradeError(errCodeUpgradeBackupFailed, "failed to read compose file", false, err)
	}
	m.ComposeFile = deploy.ComposeFile
	if err := r.ufs.WriteFileAtomic(filepath.Join(dir, "compose.yaml"), raw, 0o600); err != nil {
		return newUpgradeError(errCodeUpgradeBackupFailed, "failed to back up compose file", false, err)
	}
	m.ComposeBackup = "compose.yaml"

	if _, svc, oldImg, _, rerr := rewriteComposeImageTag(string(raw), compat.MinSupportedVersion, r.composeImageRepo); rerr == nil {
		m.ComposeService = svc
		m.PreviousImage = oldImg
	}

	workDir := deploy.WorkDir
	if workDir == "" {
		workDir = filepath.Dir(deploy.ComposeFile)
	}
	r.backupOptionalConfigs(dir, m, []string{
		filepath.Join(workDir, ".env"),
		filepath.Join(workDir, "config.yaml"),
		filepath.Join(workDir, "data", "config.yaml"),
		filepath.Join(workDir, ".runtime", "config.yaml"),
	})
	return nil
}

func (r *HostUpgradeRunner) backupOptionalConfigs(dir string, m *backupManifest, candidates []string) {
	seen := make(map[string]struct{}, len(candidates))
	idx := 0
	for _, path := range candidates {
		if strings.TrimSpace(path) == "" {
			continue
		}
		clean := filepath.Clean(path)
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		st, err := r.ufs.Stat(clean)
		if err != nil || st.IsDir() {
			continue
		}
		idx++
		name := fmt.Sprintf("cfg-%d-%s", idx, filepath.Base(clean))
		if err := r.ufs.CopyFile(clean, filepath.Join(dir, name), 0o600); err != nil {
			r.log.Warn("optional config backup skipped", "file", clean, "error", err)
			continue
		}
		m.ConfigBackups = append(m.ConfigBackups, backupConfigEntry{
			OriginalPath: clean,
			BackupFile:   name,
			Perm:         uint32(st.Mode().Perm()),
		})
	}
}

func (r *HostUpgradeRunner) backupDatabase(ctx context.Context, dir string, deploy DeploymentInfo, m *backupManifest) error {
	dumpPath := filepath.Join(dir, dbBackupFilename)
	if r.officialDBURL != "" {
		env, _, ok := parsePostgresEnv(r.officialDBURL)
		if !ok {
			return newUpgradeError(errCodeUpgradeBackupFailed, "invalid official database url for backup", false, errors.New("parse dsn failed"))
		}
		if _, err := r.cmd.LookPath("pg_dump"); err != nil {
			return newUpgradeError(errCodeUpgradeBackupFailed, "pg_dump tool is unavailable", false, err)
		}
		written, err := r.cmd.RunStreamToFile(ctx, env, dumpPath, r.maxDBBackupBytes, "pg_dump", "-Fc", "--no-owner")
		if err != nil {
			return newUpgradeError(errCodeUpgradeBackupFailed, "database backup failed", false, err)
		}
		m.DBBackupFile = dbBackupFilename
		m.DBBackupFormat = dbBackupFormatCustom
		m.DBBackupSizeBytes = written
		m.DBBackupStatus = "ok"
		return nil
	}

	if (deploy.Mode == DeployModeDockerCompose || deploy.Mode == DeployMode1Panel) && deploy.ComposeFile != "" {
		raw, err := r.ufs.ReadFile(deploy.ComposeFile)
		if err == nil {
			if pgSvc := detectComposePostgresService(string(raw)); pgSvc != "" {
				args := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc,
					"sh", "-c", `pg_dump -Fc --no-owner -U "${POSTGRES_USER:-sub2api}" "${POSTGRES_DB:-sub2api}"`)
				written, err := r.cmd.RunStreamToFile(ctx, nil, dumpPath, r.maxDBBackupBytes, "docker", args...)
				if err != nil {
					return newUpgradeError(errCodeUpgradeBackupFailed, "compose database backup failed", false, err)
				}
				m.DBBackupFile = dbBackupFilename
				m.DBBackupFormat = dbBackupFormatCustom
				m.DBBackupSizeBytes = written
				m.DBBackupStatus = "ok_compose"
				return nil
			}
		}
	}

	m.DBBackupStatus = "skipped_no_dsn"
	return nil
}

func (r *HostUpgradeRunner) resolveComposeAppService(deploy DeploymentInfo, m backupManifest) (string, error) {
	if svc := strings.TrimSpace(m.ComposeService); svc != "" {
		return svc, nil
	}
	composePath := firstNonEmpty(deploy.ComposeFile, m.ComposeFile)
	if composePath == "" {
		return "", newUpgradeError(errCodeUpgradeRollbackFailed, "compose file missing for app stop", false, errors.New("missing compose file"))
	}
	raw, err := r.ufs.ReadFile(composePath)
	if err != nil {
		return "", err
	}
	_, svc, _, _, err := rewriteComposeImageTag(string(raw), compat.MinSupportedVersion, r.composeImageRepo)
	if err != nil || strings.TrimSpace(svc) == "" {
		return "", newUpgradeError(errCodeUpgradeRollbackFailed, "compose app service could not be identified", false, err)
	}
	return svc, nil
}

func (r *HostUpgradeRunner) stopApp(ctx context.Context, deploy DeploymentInfo, m backupManifest) error {
	switch deploy.Mode {
	case DeployModeSystemd:
		unit := systemdUnitName(firstNonEmpty(deploy.UnitPath, m.UnitPath))
		if _, _, err := r.cmd.Run(ctx, nil, "systemctl", "stop", unit); err != nil {
			return err
		}
		return nil
	case DeployModeDockerCompose, DeployMode1Panel:
		composePath := firstNonEmpty(deploy.ComposeFile, m.ComposeFile)
		if composePath == "" {
			return newUpgradeError(errCodeUpgradeRollbackFailed, "compose file missing", false, errors.New("missing compose file"))
		}
		svc, err := r.resolveComposeAppService(deploy, m)
		if err != nil {
			return err
		}
		args := r.composeArgs(composePath, "stop", svc)
		if _, _, err := r.cmd.Run(ctx, nil, "docker", args...); err != nil {
			return err
		}
		return nil
	default:
		return newUpgradeError(errCodeUpgradeDeployUnknown, "unsupported deployment mode", false, errors.New(deploy.Mode))
	}
}

func (r *HostUpgradeRunner) startApp(ctx context.Context, deploy DeploymentInfo, m backupManifest) error {
	switch deploy.Mode {
	case DeployModeSystemd:
		unit := systemdUnitName(firstNonEmpty(deploy.UnitPath, m.UnitPath))
		if _, _, err := r.cmd.Run(ctx, nil, "systemctl", "start", unit); err != nil {
			return err
		}
		return nil
	case DeployModeDockerCompose, DeployMode1Panel:
		composePath := firstNonEmpty(deploy.ComposeFile, m.ComposeFile)
		if composePath == "" {
			return newUpgradeError(errCodeUpgradeRollbackFailed, "compose file missing", false, errors.New("missing compose file"))
		}
		upArgs := []string{"up", "-d"}
		if r.skipPullForLocalCompose {
			upArgs = append(upArgs, "--pull", "never")
		}
		args := r.composeArgs(composePath, upArgs...)
		if _, _, err := r.cmd.Run(ctx, nil, "docker", args...); err != nil {
			return err
		}
		return nil
	default:
		return newUpgradeError(errCodeUpgradeDeployUnknown, "unsupported deployment mode", false, errors.New(deploy.Mode))
	}
}

func (r *HostUpgradeRunner) restoreAppConfigOnly(dir string, deploy DeploymentInfo, m backupManifest) error {
	switch deploy.Mode {
	case DeployModeSystemd:
		return r.restoreSystemdFilesOnly(dir, deploy, m)
	case DeployModeDockerCompose, DeployMode1Panel:
		return r.restoreComposeFilesOnly(dir, deploy, m)
	default:
		return newUpgradeError(errCodeUpgradeDeployUnknown, "unsupported deployment mode", false, errors.New(deploy.Mode))
	}
}

func (r *HostUpgradeRunner) restoreSystemdFilesOnly(dir string, deploy DeploymentInfo, m backupManifest) error {
	binPath := firstNonEmpty(deploy.BinaryPath, m.BinaryPath)
	if binPath == "" || m.BinaryBackup == "" {
		return newUpgradeError(errCodeUpgradeRollbackFailed, "binary backup missing", false, errors.New("missing binary backup"))
	}
	staged := filepath.Join(filepath.Dir(binPath), "."+filepath.Base(binPath)+".rollback")
	if err := r.ufs.CopyFile(filepath.Join(dir, m.BinaryBackup), staged, 0o755); err != nil {
		return err
	}
	if err := r.ufs.Rename(staged, binPath); err != nil {
		_ = r.ufs.Remove(staged)
		return err
	}
	r.restoreConfigs(dir, m.ConfigBackups)
	return nil
}

func (r *HostUpgradeRunner) restoreSystemd(ctx context.Context, dir string, deploy DeploymentInfo, m backupManifest) error {
	unit := systemdUnitName(firstNonEmpty(deploy.UnitPath, m.UnitPath))
	binPath := firstNonEmpty(deploy.BinaryPath, m.BinaryPath)
	if binPath == "" || m.BinaryBackup == "" {
		return newUpgradeError(errCodeUpgradeRollbackFailed, "binary backup missing", false, errors.New("missing binary backup"))
	}
	_, _, _ = r.cmd.Run(ctx, nil, "systemctl", "stop", unit)
	if err := r.restoreSystemdFilesOnly(dir, deploy, m); err != nil {
		return err
	}
	if _, _, err := r.cmd.Run(ctx, nil, "systemctl", "start", unit); err != nil {
		return err
	}
	return nil
}

func (r *HostUpgradeRunner) restoreComposeFilesOnly(dir string, deploy DeploymentInfo, m backupManifest) error {
	composePath := firstNonEmpty(deploy.ComposeFile, m.ComposeFile)
	if composePath == "" || m.ComposeBackup == "" {
		return newUpgradeError(errCodeUpgradeRollbackFailed, "compose backup missing", false, errors.New("missing compose backup"))
	}
	raw, err := r.ufs.ReadFile(filepath.Join(dir, m.ComposeBackup))
	if err != nil {
		return err
	}
	if err := r.ufs.WriteFileAtomic(composePath, raw, 0o644); err != nil {
		return err
	}
	r.restoreConfigs(dir, m.ConfigBackups)
	return nil
}

func (r *HostUpgradeRunner) restoreCompose(ctx context.Context, dir string, deploy DeploymentInfo, m backupManifest) error {
	if err := r.restoreComposeFilesOnly(dir, deploy, m); err != nil {
		return err
	}
	return r.startApp(ctx, deploy, m)
}

func (r *HostUpgradeRunner) restoreConfigs(dir string, entries []backupConfigEntry) {
	for _, entry := range entries {
		perm := os.FileMode(entry.Perm)
		if perm == 0 {
			perm = 0o600
		}
		if err := r.ufs.CopyFile(filepath.Join(dir, entry.BackupFile), entry.OriginalPath, perm); err != nil {
			r.log.Warn("config restore failed", "file", entry.OriginalPath, "error", err)
		}
	}
}

const terminateDBSessionsSQL = `WITH victim AS (SELECT pg_terminate_backend(pid) AS ok FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()) SELECT COUNT(*) FROM victim WHERE ok`

func (r *HostUpgradeRunner) terminateDBConnections(ctx context.Context, deploy DeploymentInfo) (int, error) {
	if r.officialDBURL != "" {
		env, _, ok := parsePostgresEnv(r.officialDBURL)
		if !ok {
			return 0, errors.New("invalid official database url")
		}
		out, _, err := r.cmd.Run(ctx, env, "psql", "-Atqc", terminateDBSessionsSQL)
		if err != nil {
			return 0, err
		}
		return parseTerminatedCount(out), nil
	}
	if (deploy.Mode == DeployModeDockerCompose || deploy.Mode == DeployMode1Panel) && deploy.ComposeFile != "" {
		raw, err := r.ufs.ReadFile(deploy.ComposeFile)
		if err == nil {
			if pgSvc := detectComposePostgresService(string(raw)); pgSvc != "" {
				args := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc,
					"sh", "-c", `psql -Atqc "`+terminateDBSessionsSQL+`" -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}"`)
				out, _, err := r.cmd.Run(ctx, nil, "docker", args...)
				if err != nil {
					return 0, err
				}
				return parseTerminatedCount(out), nil
			}
		}
	}
	return 0, errors.New("database termination channel unavailable")
}

func parseTerminatedCount(out []byte) int {
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (r *HostUpgradeRunner) cleanupAfterFailedDBRestore(deploy DeploymentInfo) (int, error) {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), dbCleanupTimeout)
	defer cancel()
	terminated, err := r.terminateDBConnections(cleanupCtx, deploy)
	// On Windows, canceling docker.exe may leave an exec'd pg_restore running inside the container.
	if r.officialDBURL == "" && (deploy.Mode == DeployModeDockerCompose || deploy.Mode == DeployMode1Panel) && deploy.ComposeFile != "" {
		if raw, rerr := r.ufs.ReadFile(deploy.ComposeFile); rerr == nil {
			if pgSvc := detectComposePostgresService(string(raw)); pgSvc != "" {
				args := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc, "sh", "-c", "pkill -x pg_restore >/dev/null 2>&1 || true")
				_, _, _ = r.cmd.Run(cleanupCtx, nil, "docker", args...)
			}
		}
	}
	return terminated, err
}

const (
	composePrepACLScript = `set -e; raw=$(mktemp /tmp/panel-toc.XXXXXX); acl=$(mktemp /tmp/panel-acl.XXXXXX); trap 'rm -f "$raw"' EXIT; if ! pg_restore -l > "$raw"; then rm -f "$acl"; exit 1; fi; if ! awk '$1 ~ /^[0-9]+;$/ && $2 ~ /^[0-9]+$/ && $3 ~ /^[0-9]+$/ && $4 == "ACL" { print }' "$raw" > "$acl"; then rm -f "$acl"; exit 1; fi; printf '%s\n' "$acl"; wc -l < "$acl"`

	composeRestoreACLScript = `set -e; acl="$1"; trap 'rm -f "$acl"' EXIT; pg_restore -L "$acl" --single-transaction --no-owner --exit-on-error -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}"`

	composeRemoveACLScript = `rm -f "$1"`
)

func (r *HostUpgradeRunner) restoreDatabase(ctx context.Context, dumpPath string, deploy DeploymentInfo) error {
	if r.officialDBURL != "" {
		env, dbName, ok := parsePostgresEnv(r.officialDBURL)
		if !ok {
			return errors.New("invalid official database url")
		}
		return r.cmd.RunStreamFromFile(ctx, env, dumpPath, "pg_restore", "--clean", "--if-exists", "--single-transaction", "--no-owner", "--no-acl", "--exit-on-error", "-d", dbName)
	}
	if (deploy.Mode == DeployModeDockerCompose || deploy.Mode == DeployMode1Panel) && deploy.ComposeFile != "" {
		raw, err := r.ufs.ReadFile(deploy.ComposeFile)
		if err == nil {
			if pgSvc := detectComposePostgresService(string(raw)); pgSvc != "" {
				args := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc,
					"sh", "-c", `pg_restore --clean --if-exists --single-transaction --no-owner --no-acl --exit-on-error -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}"`)
				return r.cmd.RunStreamFromFile(ctx, nil, dumpPath, "docker", args...)
			}
		}
	}
	return errors.New("database restore channel unavailable")
}

// restoreDatabaseACL restores only object-level ACL entries (excluding DEFAULT ACL)
// from a custom-format (-Fc) backup dump. In compose/1panel mode the TOC list is
// generated, filtered, and removed strictly inside the PostgreSQL container without
// creating host temp files; in direct/systemd mode temp files stay inside the Gate
// backup directory and are removed before returning.
func (r *HostUpgradeRunner) restoreDatabaseACL(ctx context.Context, dumpPath string, deploy DeploymentInfo) (skipped bool, err error) {
	if r.officialDBURL != "" {
		env, dbName, ok := parsePostgresEnv(r.officialDBURL)
		if !ok {
			return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, errors.New("invalid official database url"))
		}
		dir := filepath.Dir(dumpPath)
		tocPath := filepath.Join(dir, ".toc-"+filepath.Base(dir)+".list")
		aclPath := filepath.Join(dir, ".acl-"+filepath.Base(dir)+".list")
		defer func() { _ = r.ufs.Remove(tocPath) }()
		defer func() { _ = r.ufs.Remove(aclPath) }()

		if _, err := r.cmd.RunStreamToFile(ctx, env, tocPath, maxACLListBytes, "pg_restore", "-l", dumpPath); err != nil {
			return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
		}
		tocRaw, err := r.ufs.ReadFile(tocPath)
		if err != nil {
			return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
		}
		aclBytes, count := filterACLEntries(tocRaw)
		if count == 0 {
			return true, nil
		}
		if err := r.ufs.WriteFileAtomic(aclPath, aclBytes, 0o600); err != nil {
			return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
		}
		if _, _, err := r.cmd.Run(ctx, env, "pg_restore", "-L", aclPath, "--single-transaction", "--no-owner", "--exit-on-error", "-d", dbName, dumpPath); err != nil {
			return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
		}
		return false, nil
	}
	if (deploy.Mode == DeployModeDockerCompose || deploy.Mode == DeployMode1Panel) && deploy.ComposeFile != "" {
		raw, err := r.ufs.ReadFile(deploy.ComposeFile)
		if err == nil {
			if pgSvc := detectComposePostgresService(string(raw)); pgSvc != "" {
				prepArgs := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc, "sh", "-c", composePrepACLScript)
				out, _, err := r.cmd.RunStreamFromFileOutput(ctx, nil, dumpPath, "docker", prepArgs...)
				if err != nil {
					return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
				}
				listPath, count, err := parseComposeACLPrepOutput(out)
				if err != nil {
					return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
				}
				defer func() {
					cleanCtx, cancel := context.WithTimeout(context.Background(), dbCleanupTimeout)
					defer cancel()
					rmArgs := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc, "sh", "-c", composeRemoveACLScript, "_", listPath)
					_, _, _ = r.cmd.Run(cleanCtx, nil, "docker", rmArgs...)
				}()
				if count == 0 {
					return true, nil
				}
				applyArgs := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc, "sh", "-c", composeRestoreACLScript, "_", listPath)
				if err := r.cmd.RunStreamFromFile(ctx, nil, dumpPath, "docker", applyArgs...); err != nil {
					return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, err)
				}
				return false, nil
			}
		}
	}
	return false, newUpgradeError(errCodeUpgradeACLRestoreFailed, msgACLRestoreFailed, false, errors.New("database acl restore channel unavailable"))
}

func (r *HostUpgradeRunner) readMigrationState(ctx context.Context, deploy DeploymentInfo, _ backupManifest) string {
	if r.officialDB != nil {
		cnt, err := r.officialDB.SchemaMigration.Query().Count(ctx)
		if err == nil {
			latest, lerr := r.officialDB.SchemaMigration.Query().Order(officialent.Desc(schemamigration.FieldID)).Limit(1).All(ctx)
			if lerr == nil {
				top := ""
				if len(latest) > 0 {
					top = latest[0].ID
				}
				return fmt.Sprintf("%d:%s", cnt, top)
			}
		}
	}
	query := "SELECT COUNT(*) || ':' || COALESCE(MAX(filename), '') FROM schema_migrations"
	if r.officialDBURL != "" {
		if env, _, ok := parsePostgresEnv(r.officialDBURL); ok {
			out, _, err := r.cmd.Run(ctx, env, "psql", "-Atqc", query)
			if err == nil {
				if sig := strings.TrimSpace(string(out)); sig != "" {
					return sig
				}
			}
		}
	}
	if (deploy.Mode == DeployModeDockerCompose || deploy.Mode == DeployMode1Panel) && deploy.ComposeFile != "" {
		raw, err := r.ufs.ReadFile(deploy.ComposeFile)
		if err == nil {
			if pgSvc := detectComposePostgresService(string(raw)); pgSvc != "" {
				args := r.composeArgs(deploy.ComposeFile, "exec", "-T", pgSvc,
					"sh", "-c", `psql -Atqc "`+query+`" -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}"`)
				out, _, err := r.cmd.Run(ctx, nil, "docker", args...)
				if err == nil {
					if sig := strings.TrimSpace(string(out)); sig != "" {
						return sig
					}
				}
			}
		}
	}
	return ""
}

// WaitHealthy polls official /health and /api/v1/settings/public until healthy and
// reporting expectedVersion (when non-empty), or until timeout expires.
func (r *HostUpgradeRunner) WaitHealthy(ctx context.Context, expectedVersion string, timeout time.Duration) (HealthReport, error) {
	if r.officialURL == "" {
		return HealthReport{Healthy: false, Detail: "official_url_missing"}, newUpgradeError(errCodeUpgradeHealthTimeout, "official site url is not configured", false, errors.New("empty url"))
	}
	if timeout <= 0 {
		timeout = defaultHealthWaitWindow
	}
	wantVer := normalizeVersionTag(expectedVersion)
	deadline := r.now().Add(timeout)
	var lastVer, lastDetail string

	for {
		healthy, ver, detail := r.probeOfficialHealth(ctx)
		if ver != "" {
			lastVer = ver
		}
		lastDetail = detail
		if healthy && (wantVer == "" || ver == wantVer) {
			return HealthReport{Healthy: true, Version: ver, Detail: "ok"}, nil
		}
		if !r.now().Before(deadline) {
			return HealthReport{Healthy: false, Version: lastVer, Detail: lastDetail},
				newUpgradeError(errCodeUpgradeHealthTimeout, "official health check timed out", false, errors.New(lastDetail))
		}
		sleepDur := r.pollInterval
		if rem := deadline.Sub(r.now()); rem < sleepDur {
			sleepDur = rem
		}
		if sleepDur <= 0 {
			continue
		}
		timer := time.NewTimer(sleepDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return HealthReport{Healthy: false, Version: lastVer, Detail: "cancelled"},
				newUpgradeError(errCodeUpgradeHealthTimeout, "health wait cancelled", false, ctx.Err())
		case <-timer.C:
		}
	}
}

func (r *HostUpgradeRunner) probeOfficialHealth(ctx context.Context) (healthy bool, version string, detail string) {
	healthReq, err := http.NewRequestWithContext(ctx, http.MethodGet, r.officialURL+"/health", nil)
	if err != nil {
		return false, "", "invalid_health_request"
	}
	hResp, err := r.officialHTTP.Do(healthReq)
	if err != nil {
		return false, "", "health_unreachable"
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(hResp.Body, maxHealthResponseBytes))
	_ = hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		return false, "", fmt.Sprintf("health_http_%d", hResp.StatusCode)
	}

	settingsReq, err := http.NewRequestWithContext(ctx, http.MethodGet, r.officialURL+"/api/v1/settings/public", nil)
	if err != nil {
		return false, "", "invalid_settings_request"
	}
	sResp, err := r.officialHTTP.Do(settingsReq)
	if err != nil {
		return false, "", "settings_unreachable"
	}
	body, rerr := io.ReadAll(io.LimitReader(sResp.Body, maxHealthResponseBytes+1))
	_ = sResp.Body.Close()
	if rerr != nil || sResp.StatusCode != http.StatusOK || len(body) > maxHealthResponseBytes {
		return false, "", "settings_unavailable"
	}
	var env struct {
		Code *int `json:"code"`
		Data *struct {
			Version string `json:"version"`
		} `json:"data"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return false, "", "settings_invalid_json"
	}
	rawVer := env.Version
	if env.Code != nil {
		if *env.Code != 0 || env.Data == nil {
			return false, "", "settings_envelope_error"
		}
		rawVer = env.Data.Version
	}
	ver := normalizeVersionTag(rawVer)
	if ver == "" {
		return false, "", "version_missing"
	}
	return true, ver, "ok"
}
