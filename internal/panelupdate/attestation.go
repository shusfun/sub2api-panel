package panelupdate

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	releaseAttestationPredicateType = "https://in-toto.io/attestation/release/v0.2"
	githubReleaseSignerSAN          = "https://dotcom.releases.github.com"
	inTotoPayloadType               = "application/vnd.in-toto+json"
	maxAttestationResponse          = 2 << 20
)

// GitHub 官方公开 TUF 信任根中的 Internal Services Root（2023-2033）
const githubRootCAPEM = `-----BEGIN CERTIFICATE-----
MIIB9TCCAXqgAwIBAgIUNFryA06EHDIcd5EIbe8swbl9OY4wCgYIKoZIzj0EAwMw
ODEVMBMGA1UEChMMR2l0SHViLCBJbmMuMR8wHQYDVQQDExZJbnRlcm5hbCBTZXJ2
aWNlcyBSb290MB4XDTIzMDgwNzEyMDAwMFoXDTMzMDgwNDEyMDAwMFowODEVMBMG
A1UEChMMR2l0SHViLCBJbmMuMR8wHQYDVQQDExZJbnRlcm5hbCBTZXJ2aWNlcyBS
b290MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAEXYaXx4H0oNuVP/2cfydA3oaafvvk
kkgb5hbL8/j/BO25S7uTmDOCA5e4QLLWCKFuc+xp2j14tCH4WmHzMUDvf2tXtInV
liY5wZgQMM9L6klo/IwA9x4omdcjnT+kKJAjo0UwQzAOBgNVHQ8BAf8EBAMCAQYw
EgYDVR0TAQH/BAgwBgEB/wIBAjAdBgNVHQ4EFgQUfFJ5/6rhfHEZPnXAhrQLhGkJ
JMwwCgYIKoZIzj0EAwMDaQAwZgIxAPzXsV+eokrqOHSQZH/XhhHE1slOscKy3DQp
YpYJ1AWmJ2lJu/XOmubBX5s7apllUwIxALw2Ts8CDACiK42UymC8fk6sbNfoXUAW
qdyKTVt2Lst+wNdkRniGvx7jT65BKTkcsQ==
-----END CERTIFICATE-----`

// GitHub 官方公开 TUF 信任根中的 Fulcio Intermediate l1（2023-2028）
const githubIntermediateCAPEM = `-----BEGIN CERTIFICATE-----
MIICFTCCAZugAwIBAgIUD3Jlqt4qhrcZI4UnGfPGrEq/pjQwCgYIKoZIzj0EAwMw
ODEVMBMGA1UEChMMR2l0SHViLCBJbmMuMR8wHQYDVQQDExZJbnRlcm5hbCBTZXJ2
aWNlcyBSb290MB4XDTIzMDkxMTEyMDAwMFoXDTI4MDkwOTEyMDAwMFowODEVMBMG
A1UEChMMR2l0SHViLCBJbmMuMR8wHQYDVQQDExZGdWxjaW8gSW50ZXJtZWRpYXRl
IGwxMHYwEAYHKoZIzj0CAQYFK4EEACIDYgAE7X7nK0wC7uEmDjW+on0sXIX3FacL
3hhcrhneA+M/kl1OtvQiPmFrH9lbUQqOj/AfspJ8uGY3jaq8WuSg6ghatzYfuuzL
AJIK4nGpCBafncF8EynOssPq64/Dz+JUWXqlo2YwZDAOBgNVHQ8BAf8EBAMCAQYw
EgYDVR0TAQH/BAgwBgEB/wIBATAdBgNVHQ4EFgQUwOG4UqRLTz7eejgRBs9JjqFF
mzMwHwYDVR0jBBgwFoAUfFJ5/6rhfHEZPnXAhrQLhGkJJMwwCgYIKoZIzj0EAwMD
aAAwZQIxAI8HWLrke7uzhOpwlD1cNixPmoX9XFKe7bEPozo0D+vKi0Gt6VlC7xPe
dFIw4/AypAIwQP+FGRWvfx0IAH5/n0aRiN7/LVpyFA5RkJASZOVOib2Y8pNuhXa9
V3ZbWO6v6kW/
-----END CERTIFICATE-----`

type attestationListResponse struct {
	Attestations []struct {
		Bundle sigstoreBundle `json:"bundle"`
	} `json:"attestations"`
}

type sigstoreBundle struct {
	VerificationMaterial struct {
		Certificate *struct {
			RawBytes string `json:"rawBytes"`
		} `json:"certificate"`
		X509CertificateChain *struct {
			Certificates []struct {
				RawBytes string `json:"rawBytes"`
			} `json:"certificates"`
		} `json:"x509CertificateChain"`
	} `json:"verificationMaterial"`
	DSSEEnvelope *struct {
		PayloadType string `json:"payloadType"`
		Payload     string `json:"payload"`
		Signatures  []struct {
			Sig string `json:"sig"`
		} `json:"signatures"`
	} `json:"dsseEnvelope"`
}

type releaseStatement struct {
	Type          string `json:"_type"`
	PredicateType string `json:"predicateType"`
	Subject       []struct {
		Name   string            `json:"name"`
		Digest map[string]string `json:"digest"`
	} `json:"subject"`
	Predicate struct {
		Repository string `json:"repository"`
		Tag        string `json:"tag"`
	} `json:"predicate"`
}

type attestationTrust struct {
	roots         *x509.CertPool
	intermediates *x509.CertPool
	now           func() time.Time
}

func defaultGitHubTrust() (attestationTrust, error) {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(githubRootCAPEM)) {
		return attestationTrust{}, errors.New("failed to parse GitHub root CA")
	}
	intermediates := x509.NewCertPool()
	if !intermediates.AppendCertsFromPEM([]byte(githubIntermediateCAPEM)) {
		return attestationTrust{}, errors.New("failed to parse GitHub intermediate CA")
	}
	return attestationTrust{roots: roots, intermediates: intermediates, now: time.Now}, nil
}

func verifyGitHubReleaseAsset(
	ctx context.Context,
	request func(context.Context, string) (*http.Response, error),
	tag, path string,
) error {
	trust, err := defaultGitHubTrust()
	if err != nil {
		return err
	}
	return verifyReleaseAssetWithTrust(ctx, request, trust, Repository, tag, path)
}

func verifyReleaseAssetWithTrust(
	ctx context.Context,
	request func(context.Context, string) (*http.Response, error),
	trust attestationTrust,
	repo, tag, path string,
) error {
	digest, err := fileSHA256Hex(path)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("https://api.github.com/repos/%s/attestations/sha256:%s", repo, digest)
	resp, err := request(ctx, url)
	if err != nil {
		return err
	}
	var payload attestationListResponse
	if err := decodeResponse(resp, maxAttestationResponse, &payload); err != nil {
		return err
	}
	if len(payload.Attestations) == 0 {
		return errors.New("no release attestations found for asset")
	}
	assetName := filepath.Base(path)
	var lastErr error
	for _, item := range payload.Attestations {
		if err := verifyBundle(item.Bundle, trust, repo, tag, assetName, digest); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr != nil {
		return fmt.Errorf("release attestation verification failed: %w", lastErr)
	}
	return errors.New("release attestation verification failed")
}

func verifyBundle(bundle sigstoreBundle, trust attestationTrust, repo, tag, assetName, digest string) error {
	if bundle.DSSEEnvelope == nil {
		return errors.New("attestation missing DSSE envelope")
	}
	env := bundle.DSSEEnvelope
	if env.PayloadType != inTotoPayloadType {
		return fmt.Errorf("unexpected DSSE payload type %q", env.PayloadType)
	}
	leaf, extraIntermediates, err := extractLeafCert(bundle)
	if err != nil {
		return err
	}
	intermediates := trust.intermediates.Clone()
	for _, c := range extraIntermediates {
		intermediates.AddCert(c)
	}
	verifyTime := time.Now()
	if trust.now != nil {
		verifyTime = trust.now()
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:         trust.roots,
		Intermediates: intermediates,
		CurrentTime:   verifyTime,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
	}); err != nil {
		return fmt.Errorf("certificate chain invalid: %w", err)
	}
	if !hasSignerSAN(leaf, githubReleaseSignerSAN) {
		return errors.New("certificate missing GitHub release signer SAN")
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return errors.New("certificate public key is not ECDSA")
	}
	rawPayload, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return fmt.Errorf("invalid DSSE payload encoding: %w", err)
	}
	pae := dssePAE(env.PayloadType, rawPayload)
	if !verifyDSSESignatures(pub, pae, env.Signatures) {
		return errors.New("DSSE signature verification failed")
	}
	var stmt releaseStatement
	if err := json.Unmarshal(rawPayload, &stmt); err != nil {
		return fmt.Errorf("invalid in-toto statement: %w", err)
	}
	if stmt.PredicateType != releaseAttestationPredicateType {
		return fmt.Errorf("unexpected attestation predicate type %q", stmt.PredicateType)
	}
	if stmt.Predicate.Repository != repo || stmt.Predicate.Tag != tag {
		return fmt.Errorf("attestation targets %s@%s instead of %s@%s", stmt.Predicate.Repository, stmt.Predicate.Tag, repo, tag)
	}
	for _, subject := range stmt.Subject {
		if subject.Name == assetName && subject.Digest["sha256"] == digest {
			return nil
		}
	}
	return fmt.Errorf("attestation does not cover asset %s with sha256 %s", assetName, digest)
}

func extractLeafCert(bundle sigstoreBundle) (*x509.Certificate, []*x509.Certificate, error) {
	if bundle.VerificationMaterial.Certificate != nil && bundle.VerificationMaterial.Certificate.RawBytes != "" {
		cert, err := parseBase64Cert(bundle.VerificationMaterial.Certificate.RawBytes)
		return cert, nil, err
	}
	if bundle.VerificationMaterial.X509CertificateChain != nil && len(bundle.VerificationMaterial.X509CertificateChain.Certificates) > 0 {
		chain := bundle.VerificationMaterial.X509CertificateChain.Certificates
		leaf, err := parseBase64Cert(chain[0].RawBytes)
		if err != nil {
			return nil, nil, err
		}
		var extras []*x509.Certificate
		for _, item := range chain[1:] {
			c, err := parseBase64Cert(item.RawBytes)
			if err != nil {
				return nil, nil, err
			}
			extras = append(extras, c)
		}
		return leaf, extras, nil
	}
	return nil, nil, errors.New("attestation missing signing certificate")
}

func parseBase64Cert(raw string) (*x509.Certificate, error) {
	der, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	if block, _ := pem.Decode(der); block != nil {
		der = block.Bytes
	}
	return x509.ParseCertificate(der)
}

func hasSignerSAN(cert *x509.Certificate, expected string) bool {
	var uris []string
	for _, u := range cert.URIs {
		uris = append(uris, u.String())
	}
	return slices.Contains(uris, expected)
}

func dssePAE(payloadType string, payload []byte) []byte {
	prefix := fmt.Sprintf("DSSEv1 %d %s %d ", len(payloadType), payloadType, len(payload))
	out := make([]byte, 0, len(prefix)+len(payload))
	out = append(out, prefix...)
	out = append(out, payload...)
	return out
}

func verifyDSSESignatures(pub *ecdsa.PublicKey, pae []byte, sigs []struct {
	Sig string `json:"sig"`
}) bool {
	if len(sigs) == 0 {
		return false
	}
	var digests [][]byte
	switch pub.Curve {
	case elliptic.P384():
		h384 := sha512.Sum384(pae)
		h256 := sha256.Sum256(pae)
		digests = [][]byte{h384[:], h256[:]}
	case elliptic.P521():
		h512 := sha512.Sum512(pae)
		digests = [][]byte{h512[:]}
	default:
		h256 := sha256.Sum256(pae)
		digests = [][]byte{h256[:]}
	}
	for _, item := range sigs {
		sigBytes, err := base64.StdEncoding.DecodeString(item.Sig)
		if err != nil {
			continue
		}
		for _, d := range digests {
			if ecdsa.VerifyASN1(pub, d, sigBytes) {
				return true
			}
		}
	}
	return false
}

func fileSHA256Hex(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
