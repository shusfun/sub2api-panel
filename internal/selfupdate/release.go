package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"sub2api-panel/internal/ghrelease"
)

var safeVersionRe = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,5}(?:-[a-zA-Z0-9._-]+)?$`)

// SafeVersion validates a release version string without a leading "v".
func SafeVersion(v string) bool {
	return safeVersionRe.MatchString(v)
}

// PrefetchName returns the standard release archive name for version and arch.
func PrefetchName(version, arch string) string {
	return fmt.Sprintf("sub2api-panel-%s-linux-%s.tar.gz", version, arch)
}

// ValidateRelease verifies a GitHub release is published, non-draft, non-prerelease,
// and ships verified amd64/arm64 archives plus checksums.txt.
func ValidateRelease(r ghrelease.Release, version string) error {
	if !SafeVersion(version) || r.Tag != "v"+version || r.Draft || r.Prerelease {
		return fmt.Errorf("v%s is not a valid published release", version)
	}
	expected := map[string]bool{
		PrefetchName(version, "amd64"): false,
		PrefetchName(version, "arm64"): false,
		"checksums.txt":                false,
	}
	for _, a := range r.Assets {
		found, ok := expected[a.Name]
		if !ok || found {
			return fmt.Errorf("v%s contains unexpected or duplicate asset %q", version, a.Name)
		}
		if a.State != "uploaded" || a.Size <= 0 || a.SHA256() == "" {
			return fmt.Errorf("v%s asset %s is incomplete or missing sha256", version, a.Name)
		}
		expected[a.Name] = true
	}
	for name, ok := range expected {
		if !ok {
			return fmt.Errorf("v%s is missing required asset %s", version, name)
		}
	}
	return nil
}

// AtomicReplaceBinary verifies srcPath against expectedSHA256, backs up targetPath
// to targetPath+".prev", and atomically swaps srcPath into targetPath.
func AtomicReplaceBinary(targetPath, srcPath, expectedSHA256 string) error {
	want := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if !isLowerHex64(want) {
		return errors.New("invalid expected sha256")
	}
	got, err := fileSHA256(srcPath)
	if err != nil {
		return err
	}
	if got != want {
		return errors.New("candidate binary sha256 mismatch")
	}
	if err := os.Chmod(srcPath, 0o755); err != nil {
		return err
	}
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	staged := filepath.Join(dir, "."+filepath.Base(targetPath)+".new")
	_ = os.Remove(staged)
	if err := copyFile(srcPath, staged, 0o755); err != nil {
		_ = os.Remove(staged)
		return err
	}
	prev := targetPath + ".prev"
	if _, err := os.Stat(targetPath); err == nil {
		_ = os.Remove(prev)
		if err := os.Rename(targetPath, prev); err != nil {
			_ = os.Remove(staged)
			return err
		}
	}
	if err := os.Rename(staged, targetPath); err != nil {
		_ = os.Rename(prev, targetPath)
		_ = os.Remove(staged)
		return err
	}
	return nil
}

// RollbackBinary restores targetPath from targetPath+".prev".
func RollbackBinary(targetPath string) error {
	prev := targetPath + ".prev"
	if _, err := os.Stat(prev); err != nil {
		return fmt.Errorf("rollback backup unavailable: %w", err)
	}
	return os.Rename(prev, targetPath)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
