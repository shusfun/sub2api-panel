package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

const (
	errCodeInvalidInput     = "invalid_input"
	errCodeBadRequest       = "bad_request"
	errCodeAuthFailed       = "official_auth_failed"
	errCodeForbidden        = "official_forbidden"
	errCodeNotFound         = "not_found"
	errCodeConflict         = "conflict"
	errCodeValidationFailed = "validation_failed"
	errCodeLocked           = "locked"
	errCodeRateLimited      = "rate_limited"
	errCodeServerError      = "official_server_error"
	errCodeUnreachable      = "official_unreachable"
	errCodeInvalidResponse  = "invalid_official_response"
	errCodeNotAllowed       = "not_allowed"
	errCodeCodeMismatch     = "code_mismatch"
	errCodeProbeFailed      = "probe_failed"

	maxOfficialBodyBytes = 4 << 20
	maxLogRawErrBytes    = 512
)

type officialClient struct {
	baseURL  string
	adminKey string
	http     *http.Client
	log      *slog.Logger
}

func newOfficialClient(baseURL, adminKey string, hc *http.Client, log *slog.Logger) *officialClient {
	if hc == nil {
		hc = &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	if log == nil {
		log = slog.Default()
	}
	return &officialClient{
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		adminKey: strings.TrimSpace(adminKey),
		http:     hc,
		log:      log,
	}
}

func (c *officialClient) withTimeout(d time.Duration) *officialClient {
	clone := *c.http
	clone.Timeout = d
	return &officialClient{
		baseURL:  c.baseURL,
		adminKey: c.adminKey,
		http:     &clone,
		log:      c.log,
	}
}

func (c *officialClient) open(ctx context.Context, method, fullPath, opID string, body any) (*http.Response, error) {
	if c.baseURL == "" {
		return nil, newCmdError(errCodeCapabilityUnavailable, "official base url not configured", false)
	}
	if strings.HasPrefix(fullPath, "/admin/") && c.adminKey == "" {
		return nil, newCmdError(errCodeCapabilityUnavailable, "site admin api key not configured", false)
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, newCmdError(errCodeInvalidInput, "failed to encode request payload", false)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+fullPath, reader)
	if err != nil {
		return nil, newCmdError(errCodeInvalidInput, "invalid official request path", false)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.adminKey != "" {
		req.Header.Set("X-API-Key", c.adminKey)
	}
	if opID != "" {
		req.Header.Set("Idempotency-Key", opID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.log.Warn("official request transport error",
			"method", method,
			"path", fullPath,
			"op_id", opID,
			"error", gate.RedactSecret(err.Error(), c.adminKey),
		)
		return nil, newCmdError(errCodeUnreachable, "local official service unreachable", true)
	}
	return resp, nil
}

// doJSON calls /api/v1 + path, validates the official {code, data} envelope,
// maps HTTP errors to controlled codes, and logs raw errors only locally.
func (c *officialClient) doJSON(ctx context.Context, method, path, opID string, body any, out any) error {
	resp, err := c.open(ctx, method, "/api/v1"+path, opID, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxOfficialBodyBytes+1))
	if readErr != nil || int64(len(raw)) > maxOfficialBodyBytes {
		return newCmdError(errCodeInvalidResponse, "official response unreadable or too large", false)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.log.Warn("official api returned error",
			"method", method,
			"path", path,
			"op_id", opID,
			"status", resp.StatusCode,
			"raw", c.sanitizeForLog(raw),
		)
		return mapOfficialStatus(resp.StatusCode)
	}

	var env struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&env); err != nil || env.Code == nil {
		c.log.Warn("official api returned invalid envelope",
			"method", method,
			"path", path,
			"op_id", opID,
			"raw", c.sanitizeForLog(raw),
		)
		return newCmdError(errCodeInvalidResponse, "invalid official response envelope", false)
	}
	if *env.Code != 0 {
		c.log.Warn("official api returned non-zero code",
			"method", method,
			"path", path,
			"op_id", opID,
			"code", *env.Code,
			"raw_message", gate.RedactSecret(truncateStr(env.Message, maxLogRawErrBytes), c.adminKey),
		)
		return newCmdError(errCodeInvalidResponse, "official operation rejected", false)
	}
	if out == nil {
		return nil
	}
	if len(env.Data) == 0 || bytes.Equal(bytes.TrimSpace(env.Data), []byte("null")) {
		return newCmdError(errCodeInvalidResponse, "official response missing data", false)
	}
	dataDec := json.NewDecoder(bytes.NewReader(env.Data))
	dataDec.UseNumber()
	if err := dataDec.Decode(out); err != nil {
		c.log.Warn("official api data decode failed",
			"method", method,
			"path", path,
			"op_id", opID,
			"error", gate.RedactSecret(err.Error(), c.adminKey),
		)
		return newCmdError(errCodeInvalidResponse, "invalid official response data", false)
	}
	return nil
}

func (c *officialClient) sanitizeForLog(raw []byte) string {
	return gate.RedactSecret(truncateStr(string(raw), maxLogRawErrBytes), c.adminKey)
}

func mapOfficialStatus(status int) *fleetproto.CommandError {
	switch status {
	case http.StatusBadRequest:
		return newCmdError(errCodeBadRequest, "official rejected request parameters", false)
	case http.StatusUnauthorized:
		return newCmdError(errCodeAuthFailed, "local official admin authentication failed", false)
	case http.StatusForbidden:
		return newCmdError(errCodeForbidden, "official denied operation", false)
	case http.StatusNotFound:
		return newCmdError(errCodeNotFound, "target resource not found", false)
	case http.StatusConflict:
		return newCmdError(errCodeConflict, "official state conflict", false)
	case http.StatusUnprocessableEntity:
		return newCmdError(errCodeValidationFailed, "official validation failed", false)
	case http.StatusLocked:
		return newCmdError(errCodeLocked, "target resource is locked", false)
	case http.StatusTooManyRequests:
		return newCmdError(errCodeRateLimited, "official rate limit exceeded", true)
	default:
		if status >= 500 {
			return newCmdError(errCodeServerError, "official server error", true)
		}
		return newCmdError(errCodeInvalidResponse, "unexpected official status", false)
	}
}

func decodeStrict(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return newCmdError(errCodeInvalidInput, "command payload is required", false)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return newCmdError(errCodeInvalidInput, "invalid or unknown payload field", false)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return newCmdError(errCodeInvalidInput, "trailing data in payload", false)
	}
	return nil
}

func microsToDecimal(v int64) json.Number {
	neg := v < 0
	abs := uint64(v)
	if neg {
		abs = uint64(^v) + 1
	}
	scale := uint64(fleetproto.MicroScale)
	whole := abs / scale
	frac := abs % scale
	sign := ""
	if neg {
		sign = "-"
	}
	if frac == 0 {
		return json.Number(fmt.Sprintf("%s%d", sign, whole))
	}
	fracStr := strings.TrimRight(fmt.Sprintf("%06d", frac), "0")
	return json.Number(fmt.Sprintf("%s%d.%s", sign, whole, fracStr))
}

func centsToJSONNumber(cents int64) json.Number {
	neg := cents < 0
	abs := uint64(cents)
	if neg {
		abs = uint64(^cents) + 1
	}
	sign := ""
	if neg {
		sign = "-"
	}
	whole := abs / 100
	frac := abs % 100
	if frac == 0 {
		return json.Number(fmt.Sprintf("%s%d", sign, whole))
	}
	return json.Number(fmt.Sprintf("%s%d.%02d", sign, whole, frac))
}

func parseNumberToMicros(n json.Number) (int64, error) {
	s := strings.TrimSpace(n.String())
	if s == "" {
		return 0, newCmdError(errCodeInvalidResponse, "empty numeric value", false)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, newCmdError(errCodeInvalidResponse, "invalid numeric value", false)
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(fleetproto.MicroScale, 1))
	num := new(big.Int).Set(scaled.Num())
	den := scaled.Denom()
	neg := num.Sign() < 0
	if neg {
		num.Neg(num)
	}
	quot, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	// Round half away from zero: if 2*rem >= den, increment quot.
	if new(big.Int).Lsh(rem, 1).Cmp(den) >= 0 {
		quot.Add(quot, big.NewInt(1))
	}
	if neg {
		quot.Neg(quot)
	}
	if !quot.IsInt64() {
		if neg {
			return math.MinInt64, nil
		}
		return math.MaxInt64, nil
	}
	return quot.Int64(), nil
}

// parseExactCents parses a JSON decimal USD number strictly into integer cents.
// Returns an error if the value has sub-cent precision or overflows int64.
func parseExactCents(n json.Number) (int64, error) {
	s := strings.TrimSpace(n.String())
	if s == "" {
		return 0, newCmdError(errCodeCodeMismatch, "empty redeem code value", false)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, newCmdError(errCodeCodeMismatch, "invalid redeem code value", false)
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(100, 1))
	if !scaled.IsInt() {
		return 0, newCmdError(errCodeCodeMismatch, "redeem code value has sub-cent precision", false)
	}
	val := scaled.Num()
	if !val.IsInt64() {
		return 0, newCmdError(errCodeCodeMismatch, "redeem code value out of range", false)
	}
	return val.Int64(), nil
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
