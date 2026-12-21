package sitecall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	defaultHTTPTimeout = 30 * time.Second
	maxLogErrorBytes   = 512
)

// Config configures a Gate-side local Sub2API sitecall Client.
type Config struct {
	BaseURL          string
	AdminAPIKey      string
	HTTPClient       *http.Client
	Registry         *Registry
	Logger           *slog.Logger
	FetchPluginStage PluginStageFetcher
}

// Client calls allowlisted local Sub2API management endpoints using the
// site-local admin API key, enforcing strict input filtering and response caps.
type Client struct {
	baseURL          *url.URL
	adminAPIKey      string
	httpClient       *http.Client
	registry         *Registry
	logger           *slog.Logger
	fetchPluginStage PluginStageFetcher
}

// NewClient validates cfg and returns a ready-to-use Client.
func NewClient(cfg Config) (*Client, error) {
	base, err := parseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, newErr(ErrCodeConfigInvalid)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{
			Timeout: defaultHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				// Prevent redirects from leaking the local admin key or leaving the site host.
				return http.ErrUseLastResponse
			},
		}
	}
	reg := cfg.Registry
	if reg == nil {
		reg = DefaultRegistry()
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		baseURL:          base,
		adminAPIKey:      strings.TrimSpace(cfg.AdminAPIKey),
		httpClient:       hc,
		registry:         reg,
		logger:           logger,
		fetchPluginStage: cfg.FetchPluginStage,
	}, nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid base url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("unsupported base url scheme")
	}
	return u, nil
}

// ExecuteQuery implements gate.ExecutorFunc for CommandSiteQuery ("site.query").
func (c *Client) ExecuteQuery(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
	if cmd.Kind != fleetproto.CommandSiteQuery {
		return nil, newErr(ErrCodeKindMismatch)
	}
	return c.executeWithOpID(ctx, fleetproto.CommandSiteQuery, cmd.Payload, cmd.OpID)
}

// ExecuteMutate implements gate.ExecutorFunc for CommandSiteMutate ("site.mutate").
func (c *Client) ExecuteMutate(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
	if cmd.Kind != fleetproto.CommandSiteMutate {
		return nil, newErr(ErrCodeKindMismatch)
	}
	return c.executeWithOpID(ctx, fleetproto.CommandSiteMutate, cmd.Payload, cmd.OpID)
}

// Execute validates rawPayload against the allowlist for kind, invokes the local
// official endpoint, enforces response size caps, and returns sanitized errors.
func (c *Client) Execute(ctx context.Context, kind fleetproto.CommandKind, rawPayload json.RawMessage) (json.RawMessage, error) {
	return c.executeWithOpID(ctx, kind, rawPayload, "")
}

func (c *Client) executeWithOpID(ctx context.Context, kind fleetproto.CommandKind, rawPayload json.RawMessage, opID string) (json.RawMessage, error) {
	params, err := decodeParams(rawPayload)
	if err != nil {
		return nil, err
	}
	ce, ok := c.registry.lookupCompiled(params.EndpointID)
	if !ok {
		c.logger.Warn("sitecall rejected unknown endpoint", "endpoint_id", params.EndpointID)
		return nil, newErr(ErrCodeUnknownEndpoint)
	}
	if ce.ep.Kind != kind {
		c.logger.Warn("sitecall kind mismatch", "endpoint_id", params.EndpointID, "want", ce.ep.Kind, "got", kind)
		return nil, newErr(ErrCodeKindMismatch)
	}
	if !ce.ep.NoAuth && c.adminAPIKey == "" {
		return nil, newErr(ErrCodeAdminKeyMissing)
	}
	renderedPath, err := ce.renderPath(params.PathParams)
	if err != nil {
		return nil, err
	}
	encodedQuery := ce.filterQuery(params.Query)
	bodyBytes, err := ce.filterBody(params.Body)
	if err != nil {
		return nil, err
	}
	if ce.ep.TransformBody != nil {
		bodyBytes, err = ce.ep.TransformBody(bodyBytes)
		if err != nil {
			return nil, err
		}
	}
	if ce.ep.LocalExec != nil {
		execCtx := withPathParams(ctx, params.PathParams)
		return ce.ep.LocalExec(c, execCtx, opID, bodyBytes)
	}
	return c.doEndpointProjected(ctx, ce.ep.ID, ce.ep.Method, renderedPath, encodedQuery, bodyBytes, opID, ce.ep.NoAuth, ce.ep.SendIdempotencyKey, ce.ep.RedactResponseLog, ce.ep.MaxResponseBytes, ce.ep.MaxRawResponseBytes, ce.ep.RawJSON, ce.ep.ProjectResponse)
}

func (c *Client) doEndpoint(
	ctx context.Context,
	endpointID string,
	method string,
	renderedPath string,
	encodedQuery string,
	bodyBytes []byte,
	opID string,
	noAuth bool,
	sendIdempotencyKey bool,
	redactResponseLog bool,
	maxBytes int64,
) (json.RawMessage, error) {
	return c.doEndpointProjected(ctx, endpointID, method, renderedPath, encodedQuery, bodyBytes, opID, noAuth, sendIdempotencyKey, redactResponseLog, maxBytes, 0, false, nil)
}

func (c *Client) doEndpointMode(
	ctx context.Context,
	endpointID string,
	method string,
	renderedPath string,
	encodedQuery string,
	bodyBytes []byte,
	opID string,
	noAuth bool,
	sendIdempotencyKey bool,
	redactResponseLog bool,
	maxBytes int64,
	rawJSON bool,
) (json.RawMessage, error) {
	return c.doEndpointProjected(ctx, endpointID, method, renderedPath, encodedQuery, bodyBytes, opID, noAuth, sendIdempotencyKey, redactResponseLog, maxBytes, 0, rawJSON, nil)
}

func (c *Client) doEndpointProjected(
	ctx context.Context,
	endpointID string,
	method string,
	renderedPath string,
	encodedQuery string,
	bodyBytes []byte,
	opID string,
	noAuth bool,
	sendIdempotencyKey bool,
	redactResponseLog bool,
	maxBytes int64,
	maxRawBytes int64,
	rawJSON bool,
	project func(io.Reader) (json.RawMessage, error),
) (json.RawMessage, error) {
	target := *c.baseURL
	target.Path = strings.TrimRight(c.baseURL.Path, "/") + renderedPath
	target.RawPath = ""
	target.RawQuery = encodedQuery
	target.Fragment = ""

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bodyReader)
	if err != nil {
		return nil, newErr(ErrCodeConfigInvalid)
	}
	req.Header.Set("Accept", "application/json")
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if !noAuth {
		req.Header.Set("x-api-key", c.adminAPIKey)
	}
	if sendIdempotencyKey && strings.TrimSpace(opID) != "" {
		req.Header.Set("Idempotency-Key", strings.TrimSpace(opID))
	}

	return c.readJSONResponse(endpointID, req, redactResponseLog, maxBytes, maxRawBytes, rawJSON, project)
}

// doMultipartFile sends a single multipart/form-data file upload strictly for
// the allowlisted plugins.upload endpoint.
func (c *Client) doMultipartFile(
	ctx context.Context,
	endpointID string,
	renderedPath string,
	fieldName string,
	filename string,
	fileData []byte,
	opID string,
	maxRespBytes int64,
) (json.RawMessage, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	if _, err := part.Write(fileData); err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	if err := mw.Close(); err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}

	target := *c.baseURL
	target.Path = strings.TrimRight(c.baseURL.Path, "/") + renderedPath
	target.RawPath = ""
	target.RawQuery = ""
	target.Fragment = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), &buf)
	if err != nil {
		return nil, newErr(ErrCodeConfigInvalid)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("x-api-key", c.adminAPIKey)
	if trimmedOp := strings.TrimSpace(opID); trimmedOp != "" {
		req.Header.Set("Idempotency-Key", trimmedOp)
	}
	return c.readJSONResponse(endpointID, req, true, maxRespBytes, 0, false, nil)
}

func (c *Client) readJSONResponse(endpointID string, req *http.Request, redactResponseLog bool, maxBytes int64, maxRawBytes int64, rawJSON bool, project func(io.Reader) (json.RawMessage, error)) (json.RawMessage, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, c.mapTransportError(endpointID, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxLogErrorBytes))
		code := mapUpstreamError(resp.StatusCode, snippet)
		if redactResponseLog {
			c.logger.Warn("sitecall upstream http error",
				"endpoint_id", endpointID,
				"status", resp.StatusCode,
				"error_code", code,
			)
		} else {
			c.logger.Warn("sitecall upstream http error",
				"endpoint_id", endpointID,
				"status", resp.StatusCode,
				"error_code", code,
				"body_snippet", strings.TrimSpace(string(snippet)),
			)
		}
		return nil, newErr(code)
	}
	if maxBytes <= 0 || maxBytes > fleetproto.MaxPayloadBytes {
		maxBytes = fleetproto.MaxPayloadBytes
	}
	var trimmed []byte
	if project != nil {
		rawCap := maxRawBytes
		if rawCap <= 0 {
			rawCap = maxBytes
		}
		cr := &countingReader{r: resp.Body, limit: rawCap}
		projected, pErr := project(cr)
		if cr.overflow {
			c.logger.Warn("sitecall raw response exceeded limit", "endpoint_id", endpointID, "max_raw_bytes", rawCap)
			return nil, newErr(ErrCodeResponseTooLarge)
		}
		if pErr != nil {
			c.logger.Warn("sitecall response projection failed", "endpoint_id", endpointID, "error", pErr)
			return nil, newErr(ErrCodeInvalidResponse)
		}
		trimmed = bytes.TrimSpace(projected)
		if int64(len(trimmed)) > maxBytes {
			c.logger.Warn("sitecall projected response exceeded limit", "endpoint_id", endpointID, "max_bytes", maxBytes)
			return nil, newErr(ErrCodeResponseTooLarge)
		}
	} else {
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			c.logger.Warn("sitecall read response failed", "endpoint_id", endpointID, "error", err)
			return nil, newErr(ErrCodeUnavailable)
		}
		if int64(len(data)) > maxBytes {
			c.logger.Warn("sitecall response exceeded limit", "endpoint_id", endpointID, "max_bytes", maxBytes)
			return nil, newErr(ErrCodeResponseTooLarge)
		}
		trimmed = bytes.TrimSpace(data)
	}
	if len(trimmed) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid(trimmed) {
		c.logger.Warn("sitecall non-json response", "endpoint_id", endpointID, "status", resp.StatusCode)
		return nil, newErr(ErrCodeInvalidResponse)
	}
	if !rawJSON {
		if errCode := detectEnvelopeError(trimmed); errCode != "" {
			if redactResponseLog {
				c.logger.Warn("sitecall upstream envelope error", "endpoint_id", endpointID, "error_code", errCode)
			} else {
				c.logger.Warn("sitecall upstream envelope error", "endpoint_id", endpointID, "error_code", errCode, "body_snippet", truncateLog(string(trimmed), maxLogErrorBytes))
			}
			return nil, newErr(errCode)
		}
	}
	return json.RawMessage(trimmed), nil
}

func (c *Client) mapTransportError(endpointID string, err error) error {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || (errors.As(err, &netErr) && netErr.Timeout()) {
		c.logger.Warn("sitecall upstream timeout", "endpoint_id", endpointID, "error", err)
		return newErr(ErrCodeTimeout)
	}
	c.logger.Warn("sitecall upstream transport error", "endpoint_id", endpointID, "error", err)
	return newErr(ErrCodeUnavailable)
}

func decodeParams(raw json.RawMessage) (fleetproto.SiteCallParams, error) {
	var params fleetproto.SiteCallParams
	if len(raw) == 0 {
		return params, newErr(ErrCodeInvalidParams)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&params); err != nil {
		return params, newErr(ErrCodeInvalidParams)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return params, newErr(ErrCodeInvalidParams)
	}
	if err := params.Validate(); err != nil {
		return params, newErr(ErrCodeInvalidParams)
	}
	return params, nil
}

// detectEnvelopeError rejects Sub2API responses that return HTTP 200 with a
// non-zero integer code and absent/null data field.
func detectEnvelopeError(body []byte) string {
	if len(body) == 0 || body[0] != '{' {
		return ""
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil || env.Code == nil || *env.Code == 0 {
		return ""
	}
	d := bytes.TrimSpace(env.Data)
	if len(d) == 0 || bytes.Equal(d, []byte("null")) {
		return ErrCodeUpstreamErr
	}
	return ""
}

func truncateLog(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

type countingReader struct {
	r        io.Reader
	limit    int64
	read     int64
	overflow bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.overflow {
		return 0, errors.New("response too large")
	}
	remaining := c.limit - c.read
	if int64(len(p)) > remaining+1 {
		p = p[:remaining+1]
	}
	n, err := c.r.Read(p)
	c.read += int64(n)
	if c.read > c.limit {
		c.overflow = true
		return n, errors.New("response too large")
	}
	return n, err
}
