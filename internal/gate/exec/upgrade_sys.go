package exec

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	defaultUpgradeRetention   = 5
	defaultMaxDownloadBytes   = 256 << 20 // 256 MiB
	defaultMaxDBBackupBytes   = 16 << 30  // 16 GiB (real snapshots with ops_system_logs exceed 4 GiB uncompressed)
	defaultHealthPollInterval = 2 * timeSecond
	maxCapturedOutputBytes    = 64 << 10 // 64 KiB
	maxHealthResponseBytes    = 1 << 20  // 1 MiB
	backupDirName             = "upgrade-backups"
	stagingDirName            = "upgrade-staging"
	backupManifestFile        = "manifest.json"
)

// CommandExecutor abstracts host command execution for deterministic unit tests.
type CommandExecutor interface {
	Run(ctx context.Context, env []string, name string, args ...string) (stdout, stderr []byte, err error)
	RunStreamToFile(ctx context.Context, env []string, dstPath string, maxBytes int64, name string, args ...string) (int64, error)
	RunStreamFromFile(ctx context.Context, env []string, srcPath string, name string, args ...string) error
	RunStreamFromFileOutput(ctx context.Context, env []string, srcPath string, name string, args ...string) (stdout, stderr []byte, err error)
	LookPath(file string) (string, error)
}

// UpgradeFS abstracts local filesystem operations used by HostUpgradeRunner.
type UpgradeFS interface {
	DeploymentFS
	MkdirAll(path string, perm fs.FileMode) error
	WriteFileAtomic(path string, data []byte, perm fs.FileMode) error
	CopyFile(src, dst string, perm fs.FileMode) error
	Rename(oldPath, newPath string) error
	Remove(path string) error
	RemoveAll(path string) error
	CreateTempCheck(dir string) error
	OpenWrite(path string, perm fs.FileMode) (io.WriteCloser, error)
	OpenRead(path string) (io.ReadCloser, error)
}

type limitedBuffer struct {
	limit int
	buf   bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	total := len(p)
	if b.buf.Len() < b.limit {
		rem := b.limit - b.buf.Len()
		if len(p) > rem {
			p = p[:rem]
		}
		_, _ = b.buf.Write(p)
	}
	return total, nil
}

// OSCommandExecutor runs real host commands with bounded stdout/stderr buffers.
type OSCommandExecutor struct{}

func (OSCommandExecutor) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (OSCommandExecutor) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	stdout := &limitedBuffer{limit: maxCapturedOutputBytes}
	stderr := &limitedBuffer{limit: maxCapturedOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	return stdout.buf.Bytes(), stderr.buf.Bytes(), err
}

func (OSCommandExecutor) RunStreamToFile(ctx context.Context, env []string, dstPath string, maxBytes int64, name string, args ...string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o700); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	cmdCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	stderr := &limitedBuffer{limit: maxCapturedOutputBytes}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = f.Close()
		_ = os.Remove(dstPath)
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		_ = f.Close()
		_ = os.Remove(dstPath)
		return 0, err
	}
	n, copyErr := io.Copy(f, io.LimitReader(stdout, maxBytes+1))
	var syncErr error
	if copyErr == nil && n <= maxBytes {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || n > maxBytes {
		_ = stdout.Close()
		cancel()
	}
	waitErr := cmd.Wait()
	if copyErr != nil || syncErr != nil || closeErr != nil || waitErr != nil || n > maxBytes {
		_ = os.Remove(dstPath)
		if n > maxBytes {
			return n, errors.New("command output exceeds max size")
		}
		if copyErr != nil {
			return n, copyErr
		}
		if syncErr != nil {
			return n, syncErr
		}
		if closeErr != nil {
			return n, closeErr
		}
		return n, waitErr
	}
	return n, nil
}

func (e OSCommandExecutor) RunStreamFromFile(ctx context.Context, env []string, srcPath string, name string, args ...string) error {
	_, _, err := e.RunStreamFromFileOutput(ctx, env, srcPath, name, args...)
	return err
}

func (OSCommandExecutor) RunStreamFromFileOutput(ctx context.Context, env []string, srcPath string, name string, args ...string) ([]byte, []byte, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	stdout := &limitedBuffer{limit: maxCapturedOutputBytes}
	stderr := &limitedBuffer{limit: maxCapturedOutputBytes}
	cmd.Stdin = f
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	return stdout.buf.Bytes(), stderr.buf.Bytes(), err
}

// OSUpgradeFS implements UpgradeFS on the local operating system.
type OSUpgradeFS struct {
	OSDeploymentFS
}

func (OSUpgradeFS) MkdirAll(path string, perm fs.FileMode) error {
	return os.MkdirAll(path, perm)
}

func (OSUpgradeFS) WriteFileAtomic(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (OSUpgradeFS) CopyFile(src, dst string, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	dir := filepath.Dir(dst)
	out, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".copy-*")
	if err != nil {
		return err
	}
	tmp := out.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		cleanup()
		return err
	}
	if err := out.Chmod(perm); err != nil {
		_ = out.Close()
		cleanup()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		cleanup()
		return err
	}
	if err := out.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (OSUpgradeFS) Rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }
func (OSUpgradeFS) Remove(path string) error             { return os.Remove(path) }
func (OSUpgradeFS) RemoveAll(path string) error          { return os.RemoveAll(path) }

func (OSUpgradeFS) CreateTempCheck(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".gate-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

func (OSUpgradeFS) OpenWrite(path string, perm fs.FileMode) (io.WriteCloser, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
}

func (OSUpgradeFS) OpenRead(path string) (io.ReadCloser, error) {
	return os.Open(path)
}
