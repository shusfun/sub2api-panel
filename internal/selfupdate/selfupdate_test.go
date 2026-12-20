package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"sub2api-panel/internal/ghrelease"
)

func TestValidateRelease(t *testing.T) {
	sum := "sha256:" + hex.EncodeToString(make([]byte, 32))
	rel := ghrelease.Release{
		Tag: "v1.2.3",
		Assets: []ghrelease.Asset{
			{Name: PrefetchName("1.2.3", "amd64"), State: "uploaded", Size: 100, Digest: sum},
			{Name: PrefetchName("1.2.3", "arm64"), State: "uploaded", Size: 100, Digest: sum},
			{Name: "checksums.txt", State: "uploaded", Size: 20, Digest: sum},
		},
	}
	if err := ValidateRelease(rel, "1.2.3"); err != nil {
		t.Fatalf("expected valid release: %v", err)
	}
	rel.Prerelease = true
	if err := ValidateRelease(rel, "1.2.3"); err == nil {
		t.Fatal("expected prerelease rejected")
	}
}

func TestDownloadMirrorFallbackAndAtomicReplace(t *testing.T) {
	data := bytes.Repeat([]byte("panel-release-"), 128)
	sum := sha256.Sum256(data)
	wantSHA := hex.EncodeToString(sum[:])

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("corrupted"))
	}))
	defer badSrv.Close()
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer goodSrv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "candidate.bin")
	err := Download(context.Background(), DownloadRequest{
		URLs:   []string{badSrv.URL, goodSrv.URL},
		Dest:   dest,
		SHA256: wantSHA,
		HTTP:   goodSrv.Client(),
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("downloaded bytes mismatch: err=%v", err)
	}

	target := filepath.Join(dir, "sub2api-panel")
	if err := os.WriteFile(target, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AtomicReplaceBinary(target, dest, wantSHA); err != nil {
		t.Fatalf("AtomicReplaceBinary failed: %v", err)
	}
	replaced, _ := os.ReadFile(target)
	if !bytes.Equal(replaced, data) {
		t.Fatal("target binary not updated")
	}
	if err := RollbackBinary(target); err != nil {
		t.Fatalf("RollbackBinary failed: %v", err)
	}
	rolled, _ := os.ReadFile(target)
	if string(rolled) != "old-binary" {
		t.Fatalf("unexpected rollback content: %q", string(rolled))
	}
}
