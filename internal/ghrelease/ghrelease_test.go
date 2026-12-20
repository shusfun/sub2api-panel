package ghrelease

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestAssetSHA256AndURLs(t *testing.T) {
	sum := sha256.Sum256([]byte("bin"))
	hexSum := hex.EncodeToString(sum[:])
	a := Asset{Digest: "sha256:" + hexSum}
	if a.SHA256() != hexSum {
		t.Fatalf("got %q want %q", a.SHA256(), hexSum)
	}
	if (Asset{Digest: "sha256:bad"}).SHA256() != "" {
		t.Fatal("expected invalid digest ignored")
	}
	c := Client{Mirrors: []string{"https://gh-proxy.com"}}
	urls, err := c.URLs("https://github.com/org/repo/releases/download/v1.0.0/app.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if len(urls) != 2 || urls[0] != "https://github.com/org/repo/releases/download/v1.0.0/app.tar.gz" || urls[1] != "https://gh-proxy.com/https://github.com/org/repo/releases/download/v1.0.0/app.tar.gz" {
		t.Fatalf("unexpected urls: %v", urls)
	}
	if _, err := c.URLs("https://evil.example.com/a.tar.gz"); err == nil {
		t.Fatal("expected non-github host rejected")
	}
}

func TestVerifiedPackage(t *testing.T) {
	bin := []byte("fake-sub2api-panel-binary")
	sum := sha256.Sum256(bin)
	manifest := hex.EncodeToString(sum[:]) + "  sub2api-panel\n"
	archive := buildTarGz(t, map[string][]byte{
		"sub2api-panel": bin,
		"SHA256SUMS":    []byte(manifest),
	})
	files, err := VerifiedPackage(archive, "sub2api-panel")
	if err != nil {
		t.Fatalf("VerifiedPackage failed: %v", err)
	}
	if !bytes.Equal(files["sub2api-panel"], bin) {
		t.Fatal("extracted binary mismatch")
	}
	tampered := buildTarGz(t, map[string][]byte{
		"sub2api-panel": []byte("tampered"),
		"SHA256SUMS":    []byte(manifest),
	})
	if _, err := VerifiedPackage(tampered, "sub2api-panel"); err == nil {
		t.Fatal("expected checksum mismatch rejected")
	}
}

func buildTarGz(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
