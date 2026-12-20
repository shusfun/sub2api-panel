package ghrelease

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// MaxExtractedFileBytes caps each extracted release artifact to guard against zip bombs.
const MaxExtractedFileBytes = 256 << 20

// VerifiedPackage extracts a tar.gz release bundle, verifies required entries
// against SHA256SUMS inside the archive, and returns verified file contents.
func VerifiedPackage(data []byte, required ...string) (map[string][]byte, error) {
	if len(required) == 0 {
		required = []string{"sub2api-panel"}
	}
	wantFiles := make(map[string]bool, len(required)+2)
	wantFiles["SHA256SUMS"] = true
	wantFiles["checksums.txt"] = true
	for _, name := range required {
		wantFiles[name] = true
	}

	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	files := make(map[string][]byte, len(wantFiles))
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag != tar.TypeReg || strings.Contains(name, "..") || strings.Contains(name, "/") {
			continue
		}
		if !wantFiles[name] {
			continue
		}
		content, err := io.ReadAll(io.LimitReader(tr, MaxExtractedFileBytes+1))
		if err != nil {
			return nil, err
		}
		if len(content) > MaxExtractedFileBytes {
			return nil, fmt.Errorf("archive entry %s exceeds size limit", name)
		}
		files[name] = content
	}

	sumDoc := files["SHA256SUMS"]
	if len(sumDoc) == 0 {
		sumDoc = files["checksums.txt"]
	}
	if len(sumDoc) == 0 {
		return nil, errors.New("release archive missing checksum manifest")
	}

	sums := parseChecksums(sumDoc)
	for _, name := range required {
		body := files[name]
		if len(body) == 0 {
			return nil, fmt.Errorf("release archive missing %s", name)
		}
		got := sha256.Sum256(body)
		if sums[name] == "" || sums[name] != hex.EncodeToString(got[:]) {
			return nil, fmt.Errorf("checksum mismatch for %s", name)
		}
	}
	return files, nil
}

func parseChecksums(raw []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./")
		out[name] = strings.ToLower(fields[0])
	}
	return out
}
