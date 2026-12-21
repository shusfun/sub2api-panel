package testkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePreviewUpstreamMode(t *testing.T) {
	t.Setenv("PANEL_PREVIEW_UPSTREAM", "")
	got, err := resolvePreviewUpstreamMode()
	if err != nil || got != "mock" {
		t.Fatalf("expected default mock, got (%q, %v)", got, err)
	}
	t.Setenv("PANEL_PREVIEW_UPSTREAM", " SNAPSHOT ")
	got, err = resolvePreviewUpstreamMode()
	if err != nil || got != "snapshot" {
		t.Fatalf("expected snapshot, got (%q, %v)", got, err)
	}
	t.Setenv("PANEL_PREVIEW_UPSTREAM", "invalid")
	if _, err := resolvePreviewUpstreamMode(); err == nil {
		t.Fatal("expected error for invalid PANEL_PREVIEW_UPSTREAM")
	}
}

func TestLoadSnapshotPreviewEnvFailsFast(t *testing.T) {
	t.Run("missing runtime dir", func(t *testing.T) {
		t.Setenv("PANEL_PREVIEW_SNAPSHOT_DIR", filepath.Join(t.TempDir(), "does-not-exist"))
		if _, err := loadSnapshotPreviewEnv(t); err == nil || !strings.Contains(err.Error(), "PANEL_PREVIEW_SNAPSHOT_DIR") {
			t.Fatalf("expected missing dir error, got %v", err)
		}
	})

	t.Run("missing env file", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PANEL_PREVIEW_SNAPSHOT_DIR", dir)
		if _, err := loadSnapshotPreviewEnv(t); err == nil || !strings.Contains(err.Error(), "snapshot.env") {
			t.Fatalf("expected missing snapshot.env error, got %v", err)
		}
	})

	t.Run("missing ro password", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "snapshot.env"), []byte("SNAPSHOT_PG_PASSWORD=abc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PANEL_PREVIEW_SNAPSHOT_DIR", dir)
		if _, err := loadSnapshotPreviewEnv(t); err == nil || !strings.Contains(err.Error(), "SNAPSHOT_RO_PASSWORD") {
			t.Fatalf("expected missing SNAPSHOT_RO_PASSWORD error, got %v", err)
		}
	})

	t.Run("missing admin key file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "snapshot.env"), []byte("SNAPSHOT_RO_PASSWORD=dummy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PANEL_PREVIEW_SNAPSHOT_DIR", dir)
		if _, err := loadSnapshotPreviewEnv(t); err == nil || !strings.Contains(err.Error(), "admin-api-key.txt") {
			t.Fatalf("expected missing admin-api-key.txt error, got %v", err)
		}
	})
}
