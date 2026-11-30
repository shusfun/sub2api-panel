package panelupdate

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildTestAttestationFixture(t *testing.T, sanURI, repo, tag, assetName, shaHex string) (attestationTrust, []byte) {
	t.Helper()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	rootKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Root", Organization: []string{"GitHub, Inc."}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	parsedSAN, err := url.Parse(sanURI)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Attester", Organization: []string{"GitHub, Inc."}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		URIs:                  []*url.URL{parsedSAN},
		BasicConstraintsValid: true,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, rootCert, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}

	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"predicateType": releaseAttestationPredicateType,
		"subject": []map[string]any{
			{"name": assetName, "digest": map[string]string{"sha256": shaHex}},
		},
		"predicate": map[string]any{
			"repository": repo,
			"tag":        tag,
		},
	}
	stmtBytes, err := json.Marshal(stmt)
	if err != nil {
		t.Fatal(err)
	}
	pae := dssePAE(inTotoPayloadType, stmtBytes)
	sum := sha512.Sum384(pae)
	sig, err := ecdsa.SignASN1(rand.Reader, leafKey, sum[:])
	if err != nil {
		t.Fatal(err)
	}

	respObj := map[string]any{
		"attestations": []map[string]any{
			{
				"bundle": map[string]any{
					"verificationMaterial": map[string]any{
						"certificate": map[string]any{
							"rawBytes": base64.StdEncoding.EncodeToString(leafDER),
						},
					},
					"dsseEnvelope": map[string]any{
						"payloadType": inTotoPayloadType,
						"payload":     base64.StdEncoding.EncodeToString(stmtBytes),
						"signatures": []map[string]any{
							{"sig": base64.StdEncoding.EncodeToString(sig)},
						},
					},
				},
			},
		},
	}
	body, err := json.Marshal(respObj)
	if err != nil {
		t.Fatal(err)
	}

	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	return attestationTrust{
		roots:         roots,
		intermediates: x509.NewCertPool(),
		now:           func() time.Time { return now },
	}, body
}

func TestVerifyReleaseAssetWithTrust(t *testing.T) {
	dir := t.TempDir()
	assetPath := filepath.Join(dir, "update-manifest.json")
	if err := os.WriteFile(assetPath, []byte(`{"version":"0.1.0-rc.11"}`), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := fileSHA256Hex(assetPath)
	if err != nil {
		t.Fatal(err)
	}

	trust, body := buildTestAttestationFixture(t, githubReleaseSignerSAN, Repository, "v0.1.0-rc.11", "update-manifest.json", digest)
	mockReq := func(_ context.Context, _ string) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(body)),
		}, nil
	}

	if err := verifyReleaseAssetWithTrust(context.Background(), mockReq, trust, Repository, "v0.1.0-rc.11", assetPath); err != nil {
		t.Fatalf("expected valid attestation to pass, got: %v", err)
	}

	// Tag mismatch must fail
	if err := verifyReleaseAssetWithTrust(context.Background(), mockReq, trust, Repository, "v0.1.0-rc.10", assetPath); err == nil {
		t.Fatal("expected tag mismatch to fail")
	}

	// Wrong signer SAN must fail
	badTrust, badBody := buildTestAttestationFixture(t, "https://evil.example.com", Repository, "v0.1.0-rc.11", "update-manifest.json", digest)
	badReq := func(_ context.Context, _ string) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(badBody)),
		}, nil
	}
	if err := verifyReleaseAssetWithTrust(context.Background(), badReq, badTrust, Repository, "v0.1.0-rc.11", assetPath); err == nil {
		t.Fatal("expected wrong SAN to fail")
	}

	// Tampered asset must fail
	if err := os.WriteFile(assetPath, []byte(`{"version":"0.1.0-rc.99"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyReleaseAssetWithTrust(context.Background(), mockReq, trust, Repository, "v0.1.0-rc.11", assetPath); err == nil {
		t.Fatal("expected tampered file to fail")
	}
}

func TestLiveGitHubReleaseFindAnonymous(t *testing.T) {
	if os.Getenv("PANEL_LIVE_ATTESTATION_TEST") != "1" {
		t.Skip("set PANEL_LIVE_ATTESTATION_TEST=1 to run live GitHub anonymous verification")
	}
	cand, err := githubSource().find(context.Background(), t.TempDir(), "0.1.0-rc.8", "rc", "")
	if err != nil {
		t.Fatalf("live anonymous find failed: %v", err)
	}
	if cand == nil || cand.info.Availability != "ready" {
		t.Fatalf("expected ready candidate, got: %+v", cand)
	}
	t.Logf("verified live release %s (availability=%s, url=%s)", cand.info.Version, cand.info.Availability, cand.info.URL)
}
