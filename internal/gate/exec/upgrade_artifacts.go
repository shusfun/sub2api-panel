package exec

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate/collect/compat"
)

const (
	timeSecond      = time.Second
	maxACLListBytes = 64 << 20 // 64 MiB safety cap for pg_restore -l TOC output
)

// upgradeStepError carries a controlled wire error code and safe summary while
// keeping the underlying cause strictly local for structured logging.
type upgradeStepError struct {
	code      string
	safeMsg   string
	retryable bool
	cause     error
}

func (e *upgradeStepError) Error() string { return e.safeMsg }
func (e *upgradeStepError) Unwrap() error { return e.cause }

func newUpgradeError(code, safeMsg string, retryable bool, cause error) *upgradeStepError {
	return &upgradeStepError{code: code, safeMsg: safeMsg, retryable: retryable, cause: cause}
}

func controlledUpgradeError(err error, fallbackCode, fallbackMsg string) *fleetproto.CommandError {
	if err == nil {
		return nil
	}
	var ce *fleetproto.CommandError
	if errors.As(err, &ce) && ce != nil && ce.Code != "" {
		return ce
	}
	var ue *upgradeStepError
	if errors.As(err, &ue) && ue != nil && ue.code != "" {
		return newCmdError(ue.code, ue.safeMsg, ue.retryable)
	}
	return newCmdError(fallbackCode, fallbackMsg, false)
}

func isValidMaxDBRollbackTimeoutSec(sec int) bool {
	return sec > 0 && int64(sec) <= math.MaxInt64/int64(time.Second)
}

func validateUpgradePayloadCmdError(p SiteUpgradePayload, _ error) *fleetproto.CommandError {
	if _, err := compat.Check(p.Version); err != nil {
		return newCmdError(errCodeUpgradeUnsupportedVersion, "target version is outside supported compatibility range", false)
	}
	if !isLowerHexSHA256(p.AssetSHA256) {
		return newCmdError(errCodeUpgradeInvalidChecksum, "valid lowercase sha256 digest is required", false)
	}
	if !isValidMaxDBRollbackTimeoutSec(p.MaxDBRollbackTimeoutSec) {
		return newCmdError(errCodeInvalidInput, "max_db_rollback_timeout_sec is required and must be positive", false)
	}
	return newCmdError(errCodeInvalidInput, "invalid upgrade payload", false)
}

// filterACLEntries extracts object-level ACL entries from `pg_restore -l` output
// while strictly excluding DEFAULT ACL entries (which fail under non-superuser
// site DB roles) and comments.
func filterACLEntries(toc []byte) ([]byte, int) {
	var buf bytes.Buffer
	count := 0
	for _, rawLine := range strings.Split(string(toc), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if !isTOCNumber(strings.TrimSuffix(fields[0], ";")) || !strings.HasSuffix(fields[0], ";") {
			continue
		}
		if !isTOCNumber(fields[1]) || !isTOCNumber(fields[2]) {
			continue
		}
		if fields[3] != "ACL" {
			continue
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
		count++
	}
	return buf.Bytes(), count
}

func isTOCNumber(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseComposeACLPrepOutput(out []byte) (string, int, error) {
	var lines []string
	for _, raw := range strings.Split(string(out), "\n") {
		t := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) != 2 {
		return "", 0, errors.New("unexpected acl prep output format")
	}
	listPath := lines[0]
	if !strings.HasPrefix(listPath, "/tmp/panel-acl.") || strings.Contains(listPath, "..") || len(listPath) > 128 {
		return "", 0, errors.New("invalid container acl list path")
	}
	for i := 0; i < len(listPath); i++ {
		c := listPath[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '/' || c == '.' || c == '-' || c == '_') {
			return "", 0, errors.New("unsafe container acl list path")
		}
	}
	count, err := strconv.Atoi(lines[1])
	if err != nil || count < 0 {
		return "", 0, errors.New("invalid acl entry count")
	}
	return listPath, count, nil
}

type backupConfigEntry struct {
	OriginalPath string `json:"original_path"`
	BackupFile   string `json:"backup_file"`
	Perm         uint32 `json:"perm,omitempty"`
}

type backupManifest struct {
	BackupRef         string              `json:"backup_ref"`
	DeployMode        string              `json:"deploy_mode"`
	CreatedAt         int64               `json:"created_at"`
	WorkDir           string              `json:"work_dir,omitempty"`
	ComposeFile       string              `json:"compose_file,omitempty"`
	ComposeService    string              `json:"compose_service,omitempty"`
	PreviousImage     string              `json:"previous_image,omitempty"`
	PreviousVersion   string              `json:"previous_version,omitempty"`
	UnitPath          string              `json:"unit_path,omitempty"`
	BinaryPath        string              `json:"binary_path,omitempty"`
	BinaryBackup      string              `json:"binary_backup,omitempty"`
	UnitBackup        string              `json:"unit_backup,omitempty"`
	ComposeBackup     string              `json:"compose_backup,omitempty"`
	DBBackupFile      string              `json:"db_backup_file,omitempty"`
	DBBackupFormat    string              `json:"db_backup_format,omitempty"`
	DBBackupSizeBytes int64               `json:"db_backup_size_bytes,omitempty"`
	DBBackupStatus    string              `json:"db_backup_status,omitempty"`
	PreMigrationID    string              `json:"pre_migration_id,omitempty"`
	ConfigBackups     []backupConfigEntry `json:"config_backups,omitempty"`
}

func pruneBackups(ufs UpgradeFS, backupRoot string, keep int) {
	if keep <= 0 {
		keep = defaultUpgradeRetention
	}
	entries, err := ufs.ReadDir(backupRoot)
	if err != nil {
		return
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "bak-") {
			dirs = append(dirs, e.Name())
		}
	}
	if len(dirs) <= keep {
		return
	}
	sort.Strings(dirs) // bak-YYYYMMDDTHHMMSSZ-<hex> sorts oldest first
	for _, name := range dirs[:len(dirs)-keep] {
		_ = ufs.RemoveAll(filepath.Join(backupRoot, name))
	}
}

func parsePostgresEnv(dsn string) (env []string, dbName string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		return nil, "", false
	}
	host := u.Hostname()
	if host == "" {
		return nil, "", false
	}
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	dbName = strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		return nil, "", false
	}
	env = append(env, "PGHOST="+host, "PGPORT="+port, "PGDATABASE="+dbName)
	if u.User != nil {
		if user := u.User.Username(); user != "" {
			env = append(env, "PGUSER="+user)
		}
		if pass, hasPass := u.User.Password(); hasPass {
			env = append(env, "PGPASSWORD="+pass)
		}
	}
	if sslMode := u.Query().Get("sslmode"); sslMode != "" {
		env = append(env, "PGSSLMODE="+sslMode)
	}
	return env, dbName, true
}

func normalizeVersionTag(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

func isSub2APIImageRef(ref string) bool {
	lower := strings.ToLower(strings.TrimSpace(ref))
	return strings.Contains(lower, "wei-shaw/sub2api") ||
		strings.Contains(lower, "weishaw/sub2api") ||
		strings.HasPrefix(lower, "sub2api:") ||
		strings.Contains(lower, "/sub2api:") ||
		strings.HasSuffix(lower, "/sub2api")
}

func replaceImageTag(imgRef, targetVersion, imageRepo string) string {
	target := normalizeVersionTag(targetVersion)
	if strings.TrimSpace(imageRepo) != "" {
		return strings.TrimRight(strings.TrimSpace(imageRepo), "/") + ":" + target
	}
	trimmed := strings.TrimSpace(imgRef)
	lastSlash := strings.LastIndex(trimmed, "/")
	lastColon := strings.LastIndex(trimmed, ":")
	if lastColon > lastSlash {
		return trimmed[:lastColon+1] + target
	}
	return trimmed + ":" + target
}

// rewriteComposeImageTag updates the sub2api service image tag in a Docker Compose YAML file
// while preserving indentation, quotes, comments, and ${VAR:-default} wrappers.
func rewriteComposeImageTag(raw, targetVersion, imageRepo string) (updated, service, oldImage, newImage string, err error) {
	if _, cerr := compat.Check(targetVersion); cerr != nil {
		return "", "", "", "", newUpgradeError(errCodeUpgradeUnsupportedVersion, "target version is outside supported compatibility range", false, cerr)
	}
	lines := strings.Split(raw, "\n")
	inServices := false
	servicesIndent := -1
	curService := ""
	serviceIndent := -1
	replaced := false

	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if !inServices {
			if trimmed == "services:" {
				inServices = true
				servicesIndent = indent
			}
			continue
		}
		if indent <= servicesIndent && !strings.HasPrefix(trimmed, "-") {
			break
		}
		if strings.HasSuffix(trimmed, ":") && (serviceIndent == -1 || indent <= serviceIndent) {
			curService = strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			serviceIndent = indent
			continue
		}
		if !replaced && serviceIndent != -1 && indent > serviceIndent && strings.HasPrefix(trimmed, "image:") {
			prefixIdx := strings.Index(line, "image:")
			valPart := line[prefixIdx+len("image:"):]
			eol := ""
			if strings.HasSuffix(valPart, "\r") {
				eol = "\r"
				valPart = strings.TrimSuffix(valPart, "\r")
			}
			comment := ""
			if hashIdx := strings.Index(valPart, " #"); hashIdx >= 0 {
				comment = valPart[hashIdx:]
				valPart = valPart[:hashIdx]
			}
			leadSpace := valPart[:len(valPart)-len(strings.TrimLeft(valPart, " \t"))]
			trailSpace := valPart[len(strings.TrimRight(valPart, " \t")):]
			rawVal := strings.TrimSpace(valPart)
			quote := ""
			unquoted := rawVal
			if len(rawVal) >= 2 && ((rawVal[0] == '"' && rawVal[len(rawVal)-1] == '"') || (rawVal[0] == '\'' && rawVal[len(rawVal)-1] == '\'')) {
				quote = rawVal[:1]
				unquoted = rawVal[1 : len(rawVal)-1]
			}

			if strings.HasPrefix(unquoted, "${") && strings.HasSuffix(unquoted, "}") {
				inner := unquoted[2 : len(unquoted)-1]
				if sep := strings.Index(inner, ":-"); sep >= 0 {
					defVal := inner[sep+2:]
					if isSub2APIImageRef(defVal) {
						oldImage = defVal
						newImage = replaceImageTag(defVal, targetVersion, imageRepo)
						newUnquoted := "${" + inner[:sep+2] + newImage + "}"
						lines[i] = line[:prefixIdx+len("image:")] + leadSpace + quote + newUnquoted + quote + trailSpace + comment + eol
						service = curService
						replaced = true
					}
				}
			} else if isSub2APIImageRef(unquoted) {
				oldImage = unquoted
				newImage = replaceImageTag(unquoted, targetVersion, imageRepo)
				lines[i] = line[:prefixIdx+len("image:")] + leadSpace + quote + newImage + quote + trailSpace + comment + eol
				service = curService
				replaced = true
			}
		}
	}
	if !replaced {
		return "", "", "", "", newUpgradeError(errCodeUpgradeApplyFailed, "sub2api image entry not found in compose file", false, errors.New("image line not found"))
	}
	return strings.Join(lines, "\n"), service, oldImage, newImage, nil
}

func detectComposePostgresService(raw string) string {
	lines := strings.Split(raw, "\n")
	inServices := false
	servicesIndent := -1
	curService := ""
	serviceIndent := -1

	for _, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if !inServices {
			if trimmed == "services:" {
				inServices = true
				servicesIndent = indent
			}
			continue
		}
		if indent <= servicesIndent && !strings.HasPrefix(trimmed, "-") {
			break
		}
		if strings.HasSuffix(trimmed, ":") && (serviceIndent == -1 || indent <= serviceIndent) {
			curService = strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			serviceIndent = indent
			if strings.EqualFold(curService, "postgres") || strings.EqualFold(curService, "postgresql") {
				return curService
			}
			continue
		}
		if serviceIndent != -1 && indent > serviceIndent && strings.HasPrefix(trimmed, "image:") {
			img := strings.ToLower(strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "image:")), "\"'"))
			if strings.HasPrefix(img, "postgres:") || strings.Contains(img, "/postgres:") {
				return curService
			}
		}
	}
	return ""
}

func downloadAndVerifyArtifact(
	ctx context.Context,
	client *http.Client,
	ufs UpgradeFS,
	stagingDir string,
	version string,
	urls []string,
	expectedSHA256 string,
	maxBytes int64,
) (string, error) {
	if _, err := compat.Check(version); err != nil {
		return "", newUpgradeError(errCodeUpgradeUnsupportedVersion, "target version is outside supported compatibility range", false, err)
	}
	wantSHA := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if !isLowerHexSHA256(wantSHA) {
		return "", newUpgradeError(errCodeUpgradeInvalidChecksum, "valid lowercase sha256 digest is required", false, errors.New("invalid sha256 format"))
	}
	if len(urls) == 0 {
		return "", newUpgradeError(errCodeInvalidInput, "at least one download url is required", false, errors.New("empty urls"))
	}
	if err := ufs.MkdirAll(stagingDir, 0o700); err != nil {
		return "", newUpgradeError(errCodeUpgradeDownloadFailed, "cannot prepare upgrade staging directory", false, err)
	}

	var lastErr error
	var sawChecksumMismatch bool
	for idx, rawURL := range urls {
		tmpPath := filepath.Join(stagingDir, fmt.Sprintf("artifact-%s-%d.part", normalizeVersionTag(version), idx))
		baseURL := strings.ToLower(strings.Split(rawURL, "?")[0])
		isArchive := strings.HasSuffix(baseURL, ".tar.gz") || strings.HasSuffix(baseURL, ".tgz")
		if err := streamDownloadAndVerify(ctx, client, ufs, rawURL, tmpPath, wantSHA, maxBytes); err != nil {
			_ = ufs.Remove(tmpPath)
			var ue *upgradeStepError
			if errors.As(err, &ue) && ue.code == errCodeUpgradeInvalidChecksum {
				sawChecksumMismatch = true
			}
			lastErr = err
			continue
		}
		if !isArchive {
			finalPath := filepath.Join(stagingDir, "sub2api-"+normalizeVersionTag(version)+".bin")
			_ = ufs.Remove(finalPath)
			if err := ufs.Rename(tmpPath, finalPath); err != nil {
				_ = ufs.Remove(tmpPath)
				return "", newUpgradeError(errCodeUpgradeDownloadFailed, "failed to stage verified artifact", false, err)
			}
			return finalPath, nil
		}
		binPath := filepath.Join(stagingDir, "sub2api-"+normalizeVersionTag(version)+".bin")
		if err := extractSub2APIBinary(ufs, tmpPath, binPath, maxBytes); err != nil {
			_ = ufs.Remove(tmpPath)
			_ = ufs.Remove(binPath)
			return "", newUpgradeError(errCodeUpgradeDownloadFailed, "failed to extract sub2api binary from archive", false, err)
		}
		_ = ufs.Remove(tmpPath)
		return binPath, nil
	}
	if sawChecksumMismatch {
		return "", newUpgradeError(errCodeUpgradeInvalidChecksum, "downloaded artifact sha256 mismatch", false, lastErr)
	}
	return "", newUpgradeError(errCodeUpgradeDownloadFailed, "failed to download release artifact", true, lastErr)
}

func streamDownloadAndVerify(
	ctx context.Context,
	client *http.Client,
	ufs UpgradeFS,
	rawURL, dstPath, wantSHA string,
	maxBytes int64,
) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return newUpgradeError(errCodeInvalidInput, "invalid upgrade download url", false, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return newUpgradeError(errCodeUpgradeDownloadFailed, "release artifact exceeds size limit", false, errors.New("content length too large"))
	}
	out, err := ufs.OpenWrite(dstPath, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, maxBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxBytes {
		return newUpgradeError(errCodeUpgradeDownloadFailed, "release artifact exceeds size limit", false, errors.New("download exceeded limit"))
	}
	gotSHA := hex.EncodeToString(h.Sum(nil))
	if gotSHA != wantSHA {
		return newUpgradeError(errCodeUpgradeInvalidChecksum, "downloaded artifact sha256 mismatch", false, fmt.Errorf("got %s want %s", gotSHA, wantSHA))
	}
	return nil
}

func extractSub2APIBinary(ufs UpgradeFS, archivePath, dstPath string, maxBytes int64) error {
	in, err := ufs.OpenRead(archivePath)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return errors.New("sub2api binary not found in archive")
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(strings.ReplaceAll(hdr.Name, "\\", "/"), "./")
		if hdr.Typeflag != tar.TypeReg || strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
			continue
		}
		if filepath.Base(name) != "sub2api" || strings.Contains(name, "/") {
			continue
		}
		out, err := ufs.OpenWrite(dstPath, 0o755)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(tr, maxBytes+1))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n == 0 || n > maxBytes {
			return errors.New("extracted binary size invalid")
		}
		return nil
	}
}
