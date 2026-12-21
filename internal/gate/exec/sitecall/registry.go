package sitecall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"sub2api-panel/internal/fleetproto"
)

// DefaultMaxResponseBytes bounds official response bodies when an endpoint does
// not specify its own limit. Always capped at fleetproto.MaxPayloadBytes.
const DefaultMaxResponseBytes int64 = 1 << 20

// ParamRule constrains the allowed character set for a single path parameter.
type ParamRule string

const (
	// ParamDigits allows ASCII digits only (1..32 chars), ideal for numeric IDs.
	ParamDigits ParamRule = "digits"
	// ParamSlug allows ASCII alphanumeric plus '-' and '_' (1..64 chars), starting alphanumeric.
	ParamSlug ParamRule = "slug"
	// ParamLocale allows BCP-47-like tags such as "en", "zh", "zh-CN".
	ParamLocale ParamRule = "locale"
)

var (
	reDigits = regexp.MustCompile(`^[0-9]{1,32}$`)
	reSlug   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
	reLocale = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
)

// Endpoint defines one allowlisted official Sub2API API target.
type Endpoint struct {
	ID               string
	Kind             fleetproto.CommandKind
	Method           string
	PathTemplate     string
	PathParams       map[string]ParamRule
	AllowedQuery     []string
	AllowedBody      []string
	MaxResponseBytes int64
	// MaxRawResponseBytes bounds the raw upstream response stream when
	// ProjectResponse is set; MaxResponseBytes then bounds the projected JSON.
	MaxRawResponseBytes int64
	// ProjectResponse streams the upstream response body and returns only the
	// allowlisted JSON fields needed by center, avoiding buffering huge unused
	// fields such as base64 site_logo blobs.
	ProjectResponse func(body io.Reader) (json.RawMessage, error)
	// NoAuth disables attaching the local admin API key header. Defaults to false
	// (fail-closed authenticated) so new admin endpoints cannot accidentally omit auth.
	NoAuth bool
	// SendIdempotencyKey forwards the command's op_id as the Idempotency-Key HTTP header.
	SendIdempotencyKey bool
	// RedactResponseLog omits raw upstream response snippets from local Gate logs
	// (required for endpoints that may return tokens or credentials).
	RedactResponseLog bool
	// RawJSON disables the official {code,data} envelope check on responses and
	// permits an arbitrary JSON object body on write endpoints whose schema is
	// plugin-defined (used exclusively for /api/v1/admin/plugins/:id/config).
	RawJSON bool
	// LocalExec runs a multi-step local Sub2API flow strictly inside Gate (for example,
	// OAuth code/cookie exchange followed immediately by account create/apply) so
	// upstream tokens never leave the host.
	LocalExec func(c *Client, ctx context.Context, opID string, body []byte) (json.RawMessage, error)
	// TransformBody validates and converts an allowlisted panel request body into
	// the exact upstream Sub2API format right before calling the local endpoint.
	TransformBody func(body []byte) ([]byte, error)
}

type compiledEndpoint struct {
	ep           Endpoint
	segments     []pathSegment
	allowedQuery map[string]struct{}
	allowedBody  map[string]struct{}
}

type pathSegment struct {
	literal   string
	paramName string
	rule      ParamRule
}

// Registry stores allowlisted Endpoint definitions keyed by stable endpoint_id.
type Registry struct {
	mu        sync.RWMutex
	endpoints map[string]compiledEndpoint
}

var defaultRegistry = NewRegistry()

// NewRegistry returns an empty isolated Registry (useful for unit tests).
func NewRegistry() *Registry {
	return &Registry{endpoints: make(map[string]compiledEndpoint)}
}

// DefaultRegistry returns the process-wide allowlist populated by allow_*.go files.
func DefaultRegistry() *Registry {
	return defaultRegistry
}

// MustRegister registers ep on the default registry, panicking if ep is invalid
// or duplicated. Intended for package init() functions in allow_<domain>.go files.
func MustRegister(ep Endpoint) {
	defaultRegistry.MustRegister(ep)
}

// MustRegister registers ep on r, panicking if ep is invalid or duplicated.
func (r *Registry) MustRegister(ep Endpoint) {
	if err := r.Register(ep); err != nil {
		panic(fmt.Sprintf("sitecall register %q: %v", ep.ID, err))
	}
}

// Register validates and adds ep to r. Duplicate IDs are rejected.
func (r *Registry) Register(ep Endpoint) error {
	compiled, err := compileEndpoint(ep)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.endpoints[ep.ID]; exists {
		return fmt.Errorf("duplicate endpoint_id %q", ep.ID)
	}
	r.endpoints[ep.ID] = compiled
	return nil
}

// Lookup returns the registered Endpoint definition for id, if present.
func (r *Registry) Lookup(id string) (Endpoint, bool) {
	r.mu.RLock()
	ce, ok := r.endpoints[id]
	r.mu.RUnlock()
	if !ok {
		return Endpoint{}, false
	}
	return ce.ep, true
}

// List returns a snapshot of all registered Endpoint definitions.
func (r *Registry) List() []Endpoint {
	r.mu.RLock()
	out := make([]Endpoint, 0, len(r.endpoints))
	for _, ce := range r.endpoints {
		ep := ce.ep
		if len(ep.AllowedQuery) > 0 {
			ep.AllowedQuery = append([]string(nil), ep.AllowedQuery...)
		}
		if len(ep.AllowedBody) > 0 {
			ep.AllowedBody = append([]string(nil), ep.AllowedBody...)
		}
		out = append(out, ep)
	}
	r.mu.RUnlock()
	return out
}

func (r *Registry) lookupCompiled(id string) (compiledEndpoint, bool) {
	r.mu.RLock()
	ce, ok := r.endpoints[id]
	r.mu.RUnlock()
	return ce, ok
}

func compileEndpoint(ep Endpoint) (compiledEndpoint, error) {
	if err := fleetproto.ValidateSiteCallEndpointID(ep.ID); err != nil {
		return compiledEndpoint{}, err
	}
	ep.Method = strings.ToUpper(strings.TrimSpace(ep.Method))
	switch ep.Kind {
	case fleetproto.CommandSiteQuery:
		if ep.Method != http.MethodGet && ep.Method != http.MethodHead {
			return compiledEndpoint{}, fmt.Errorf("site.query endpoint must use GET or HEAD, got %q", ep.Method)
		}
	case fleetproto.CommandSiteMutate:
		switch ep.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return compiledEndpoint{}, fmt.Errorf("site.mutate endpoint must use write method, got %q", ep.Method)
		}
	default:
		return compiledEndpoint{}, fmt.Errorf("unsupported sitecall command kind %q", ep.Kind)
	}
	if !strings.HasPrefix(ep.PathTemplate, "/") || strings.ContainsAny(ep.PathTemplate, "?#\\ \t\r\n") || strings.Contains(ep.PathTemplate, "..") {
		return compiledEndpoint{}, errors.New("invalid path template")
	}
	if ep.MaxResponseBytes <= 0 {
		ep.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if ep.MaxResponseBytes > fleetproto.MaxPayloadBytes {
		ep.MaxResponseBytes = fleetproto.MaxPayloadBytes
	}

	rawSegs := strings.Split(ep.PathTemplate[1:], "/")
	segs := make([]pathSegment, 0, len(rawSegs))
	seenParams := make(map[string]struct{}, len(ep.PathParams))
	for _, seg := range rawSegs {
		if strings.HasPrefix(seg, ":") {
			name := seg[1:]
			if name == "" {
				return compiledEndpoint{}, errors.New("empty path param name in template")
			}
			rule, ok := ep.PathParams[name]
			if !ok {
				return compiledEndpoint{}, fmt.Errorf("path param %q missing rule", name)
			}
			if !validParamRule(rule) {
				return compiledEndpoint{}, fmt.Errorf("unknown param rule %q for %q", rule, name)
			}
			seenParams[name] = struct{}{}
			segs = append(segs, pathSegment{paramName: name, rule: rule})
			continue
		}
		if strings.Contains(seg, ":") {
			return compiledEndpoint{}, fmt.Errorf("invalid path segment %q", seg)
		}
		segs = append(segs, pathSegment{literal: seg})
	}
	for name := range ep.PathParams {
		if _, ok := seenParams[name]; !ok {
			return compiledEndpoint{}, fmt.Errorf("unused path param rule %q", name)
		}
	}

	allowedQuery := make(map[string]struct{}, len(ep.AllowedQuery))
	for _, q := range ep.AllowedQuery {
		if q != "" {
			allowedQuery[q] = struct{}{}
		}
	}
	allowedBody := make(map[string]struct{}, len(ep.AllowedBody))
	for _, b := range ep.AllowedBody {
		if b != "" {
			allowedBody[b] = struct{}{}
		}
	}

	return compiledEndpoint{
		ep:           ep,
		segments:     segs,
		allowedQuery: allowedQuery,
		allowedBody:  allowedBody,
	}, nil
}

func validParamRule(rule ParamRule) bool {
	switch rule {
	case ParamDigits, ParamSlug, ParamLocale:
		return true
	default:
		return false
	}
}

func validatePathParamValue(val string, rule ParamRule) bool {
	if val == "" {
		return false
	}
	// Reject traversal, percent-encoding, separators, query/fragment, and whitespace
	// before applying the specific character-set rule.
	if strings.Contains(val, "..") || strings.ContainsAny(val, "%/\\?#&;= \t\r\n") {
		return false
	}
	for _, r := range val {
		if r > unicode.MaxASCII || unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	switch rule {
	case ParamDigits:
		return reDigits.MatchString(val)
	case ParamSlug:
		return reSlug.MatchString(val)
	case ParamLocale:
		return reLocale.MatchString(val)
	default:
		return false
	}
}

func (c compiledEndpoint) renderPath(params map[string]string) (string, error) {
	// Reject undeclared path parameter keys so callers cannot inject unexpected fields.
	for k := range params {
		if _, ok := c.ep.PathParams[k]; !ok {
			return "", newErr(ErrCodeInvalidPathParam)
		}
	}
	if len(c.segments) == 1 && c.segments[0].literal == "" && c.segments[0].paramName == "" {
		return "/", nil
	}
	var b strings.Builder
	for _, seg := range c.segments {
		b.WriteByte('/')
		if seg.paramName != "" {
			val, ok := params[seg.paramName]
			if !ok || !validatePathParamValue(val, seg.rule) {
				return "", newErr(ErrCodeInvalidPathParam)
			}
			b.WriteString(val)
		} else {
			b.WriteString(seg.literal)
		}
	}
	rendered := b.String()
	u, err := url.Parse(rendered)
	if err != nil || !strings.HasPrefix(rendered, "/") || strings.Contains(rendered, "..") || strings.Contains(rendered, "//") || u.RawQuery != "" || u.Fragment != "" {
		return "", newErr(ErrCodeInvalidPathParam)
	}
	return rendered, nil
}

func (c compiledEndpoint) filterQuery(raw map[string]string) string {
	if len(raw) == 0 || len(c.allowedQuery) == 0 {
		return ""
	}
	vals := url.Values{}
	for k, v := range raw {
		if _, ok := c.allowedQuery[k]; !ok {
			continue
		}
		if hasControlChar(k) || hasControlChar(v) {
			continue
		}
		vals.Set(k, v)
	}
	return vals.Encode()
}

func (c compiledEndpoint) filterBody(raw json.RawMessage) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if c.ep.Kind == fleetproto.CommandSiteQuery {
		return nil, newErr(ErrCodeInvalidBody)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	if c.ep.RawJSON {
		out, err := json.Marshal(obj)
		if err != nil {
			return nil, newErr(ErrCodeInvalidBody)
		}
		return out, nil
	}
	filtered := make(map[string]json.RawMessage, len(c.allowedBody))
	for k, v := range obj {
		if _, ok := c.allowedBody[k]; ok {
			filtered[k] = v
		}
	}
	if len(filtered) == 0 {
		return []byte("{}"), nil
	}
	out, err := json.Marshal(filtered)
	if err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	return out, nil
}

func hasControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
