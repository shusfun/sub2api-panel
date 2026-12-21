package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemoryKiB = 64 * 1024
	argonTime      = 3
	argonThreads   = 2
	argonKeyLen    = 32
	argonSaltLen   = 16

	totpPeriodSeconds = 30
	totpWindowSteps   = 1
	totpSecretBytes   = 20
)

var (
	ErrInvalidPasswordHash = errors.New("invalid password hash")
	ErrWeakPassword        = errors.New("password must be at least 12 characters")
)

// HashPassword hashes a plaintext password using argon2id and returns a PHC string.
func HashPassword(password string) (string, error) {
	if len(password) < 12 || len(password) > 256 {
		return "", ErrWeakPassword
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemoryKiB,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword verifies a plaintext password against an argon2id PHC string
// in constant time, rejecting malformed or extreme parameter sets.
func VerifyPassword(password, encoded string) bool {
	if password == "" || len(password) > 256 || encoded == "" {
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}
	if parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}
	var mem uint32
	var iter uint32
	var threads uint8
	if !parseArgonParams(parts[3], &mem, &iter, &threads) {
		return false
	}
	// Bound work parameters to avoid DoS from corrupted rows.
	if mem < 8*1024 || mem > 256*1024 || iter < 1 || iter > 10 || threads < 1 || threads > 8 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, iter, mem, threads, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func parseArgonParams(raw string, mem, iter *uint32, threads *uint8) bool {
	var gotM, gotT, gotP bool
	for _, kv := range strings.Split(raw, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return false
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false
		}
		switch k {
		case "m":
			*mem = uint32(n)
			gotM = true
		case "t":
			*iter = uint32(n)
			gotT = true
		case "p":
			if n > 255 {
				return false
			}
			*threads = uint8(n)
			gotP = true
		default:
			return false
		}
	}
	return gotM && gotT && gotP
}

// GenerateTOTPSecret generates a base32-encoded (no padding) RFC 6238 secret.
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, totpSecretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw), nil
}

// TOTPProvisioningURI builds an otpauth URI for authenticator apps.
func TOTPProvisioningURI(issuer, account, secretBase32 string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secretBase32)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", strconv.Itoa(totpPeriodSeconds))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// ComputeTOTP computes the 6-digit RFC 6238 TOTP code for the given instant.
func ComputeTOTP(secretBase32 string, at time.Time) (string, error) {
	secret, err := decodeTOTPSecret(secretBase32)
	if err != nil {
		return "", err
	}
	step := at.Unix() / totpPeriodSeconds
	return totpAtStep(secret, step), nil
}

// VerifyTOTP validates a 6-digit code within +/- totpWindowSteps and strictly
// enforces monotonic step > lastStep for replay protection when lastStep > 0.
func VerifyTOTP(secretBase32, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.TrimSpace(code)
	if !OTPPattern.MatchString(code) {
		return 0, false
	}
	secret, err := decodeTOTPSecret(secretBase32)
	if err != nil {
		return 0, false
	}
	currentStep := now.Unix() / totpPeriodSeconds
	for delta := int64(-totpWindowSteps); delta <= totpWindowSteps; delta++ {
		step := currentStep + delta
		if step < 0 {
			continue
		}
		if lastStep > 0 && step <= lastStep {
			continue
		}
		expected := totpAtStep(secret, step)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func decodeTOTPSecret(raw string) ([]byte, error) {
	cleaned := strings.ToUpper(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""), "="))
	if cleaned == "" {
		return nil, errors.New("empty totp secret")
	}
	decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(cleaned)
	if err != nil || len(decoded) < 10 {
		return nil, errors.New("invalid totp secret")
	}
	return decoded, nil
}

func totpAtStep(secret []byte, step int64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", bin%1_000_000)
}

// SecretBox encrypts and authenticates operator secrets (such as TOTP seeds)
// using AES-256-GCM bound to caller-supplied associated data.
type SecretBox struct {
	aead cipher.AEAD
}

// NewSecretBox derives a domain-separated AES-256-GCM key from secret.
func NewSecretBox(secret string) *SecretBox {
	var rawKey []byte
	if secret != "" {
		sum := sha256.Sum256([]byte("sub2api-panel:operator-secret:v1:" + secret))
		rawKey = sum[:]
	} else {
		rawKey = RandomBytes(32)
	}
	block, _ := aes.NewCipher(rawKey)
	aead, _ := cipher.NewGCM(block)
	return &SecretBox{aead: aead}
}

func (b *SecretBox) Seal(aad string, plain []byte) string {
	nonce := RandomBytes(b.aead.NonceSize())
	sealed := b.aead.Seal(nonce, nonce, plain, []byte(aad))
	return base64.RawStdEncoding.EncodeToString(sealed)
}

// PatrolAPIKeyPrefix marks AES-256-GCM ciphertexts stored in patrol_policies.patrol_api_key_enc.
const PatrolAPIKeyPrefix = "enc:v1:"

// PatrolAPIKeyAAD returns domain-separated associated data binding an encrypted
// patrol API key to its owning site ID.
func PatrolAPIKeyAAD(siteID int64) string {
	return fmt.Sprintf("patrol-api-key:%d", siteID)
}

func (b *SecretBox) Open(aad, encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, errors.New("empty ciphertext")
	}
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	size := b.aead.NonceSize()
	if len(data) < size {
		return nil, errors.New("short ciphertext")
	}
	return b.aead.Open(nil, data[:size], data[size:], []byte(aad))
}
