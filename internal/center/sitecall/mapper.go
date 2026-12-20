// Package sitecall maps raw official Sub2API responses returned by Gate into
// strictly allowlisted panel View structs, preventing raw passthrough of official
// fields, secrets, or internal identifiers to HTTP handlers.
package sitecall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"sub2api-panel/internal/fleetproto"
)

var (
	// ErrNoMapper indicates no response mapper is registered for endpoint_id (fail-closed).
	ErrNoMapper = errors.New("sitecall: no response mapper registered for endpoint")
	// ErrInvalidPayload indicates the official response JSON cannot be decoded into the expected contract.
	ErrInvalidPayload = errors.New("sitecall: invalid official response payload")
	// ErrUpstreamEnvelope indicates the official response envelope reported a non-zero error code.
	ErrUpstreamEnvelope = errors.New("sitecall: official response reported an error")
)

// MapperFunc converts an official endpoint's raw JSON response into a whitelisted View value.
type MapperFunc func(raw json.RawMessage) (any, error)

// Registry holds endpoint_id -> MapperFunc mappings.
type Registry struct {
	mu      sync.RWMutex
	mappers map[string]MapperFunc
}

var defaultRegistry = NewRegistry()

// NewRegistry returns an empty isolated Registry for unit tests.
func NewRegistry() *Registry {
	return &Registry{mappers: make(map[string]MapperFunc)}
}

// DefaultRegistry returns the global response mapper registry.
func DefaultRegistry() *Registry {
	return defaultRegistry
}

// MustRegister registers fn for endpointID on the default registry.
func MustRegister(endpointID string, fn MapperFunc) {
	defaultRegistry.MustRegister(endpointID, fn)
}

// Map decodes raw through the mapper registered on the default registry.
func Map(endpointID string, raw json.RawMessage) (any, error) {
	return defaultRegistry.Map(endpointID, raw)
}

// MustRegister registers fn for endpointID on r, panicking on invalid or duplicate keys.
func (r *Registry) MustRegister(endpointID string, fn MapperFunc) {
	if err := r.Register(endpointID, fn); err != nil {
		panic(fmt.Sprintf("center sitecall register %q: %v", endpointID, err))
	}
}

// Register binds a response mapper to endpointID. Duplicate or invalid entries are rejected.
func (r *Registry) Register(endpointID string, fn MapperFunc) error {
	if err := fleetproto.ValidateSiteCallEndpointID(endpointID); err != nil {
		return err
	}
	if fn == nil {
		return errors.New("sitecall: mapper function is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.mappers[endpointID]; exists {
		return fmt.Errorf("sitecall: duplicate mapper for %q", endpointID)
	}
	r.mappers[endpointID] = fn
	return nil
}

// Map converts raw using the registered mapper for endpointID.
// Unregistered endpoints fail closed with ErrNoMapper.
func (r *Registry) Map(endpointID string, raw json.RawMessage) (any, error) {
	if err := fleetproto.ValidateSiteCallEndpointID(endpointID); err != nil {
		return nil, ErrNoMapper
	}
	r.mu.RLock()
	fn, ok := r.mappers[endpointID]
	r.mu.RUnlock()
	if !ok {
		return nil, ErrNoMapper
	}
	return fn(raw)
}

// MapAs maps raw using r and asserts the result has exact panel view type T.
func MapAs[T any](r *Registry, endpointID string, raw json.RawMessage) (T, error) {
	var zero T
	if r == nil {
		r = defaultRegistry
	}
	v, err := r.Map(endpointID, raw)
	if err != nil {
		return zero, err
	}
	typed, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("sitecall: mapper for %q returned unexpected type %T", endpointID, v)
	}
	return typed, nil
}

// DecodeOfficialData decodes the Sub2API standard {"code":0,"message":"...","data":{...}}
// envelope into T. Unknown fields inside data are silently discarded so unregistered
// official fields or secrets never leak into panel view structs.
func DecodeOfficialData[T any](raw json.RawMessage) (T, error) {
	var zero T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return zero, ErrInvalidPayload
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return zero, ErrInvalidPayload
	}
	if env.Code == nil {
		return zero, ErrInvalidPayload
	}
	if *env.Code != 0 {
		return zero, ErrUpstreamEnvelope
	}
	data := bytes.TrimSpace(env.Data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return zero, ErrInvalidPayload
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return zero, ErrInvalidPayload
	}
	return out, nil
}

// DecimalToMicros converts a JSON decimal number (e.g. "1.25", "0", "10.50")
// into exact int64 micro-units (1e-6) without float64 precision loss.
// Returns nil when n is empty.
func DecimalToMicros(n json.Number) (*int64, error) {
	s := strings.TrimSpace(n.String())
	if s == "" {
		return nil, nil
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if s == "" || strings.ContainsAny(s, "eE") {
		return nil, ErrInvalidPayload
	}
	wholeStr, fracStr, hasDot := strings.Cut(s, ".")
	if hasDot && strings.Contains(fracStr, ".") {
		return nil, ErrInvalidPayload
	}
	if wholeStr == "" {
		wholeStr = "0"
	}
	whole, err := strconv.ParseInt(wholeStr, 10, 64)
	if err != nil {
		return nil, ErrInvalidPayload
	}
	if len(fracStr) > 6 {
		fracStr = fracStr[:6]
	}
	for len(fracStr) < 6 {
		fracStr += "0"
	}
	frac, err := strconv.ParseInt(fracStr, 10, 64)
	if err != nil {
		return nil, ErrInvalidPayload
	}
	const scale int64 = 1_000_000
	if whole > (1<<62)/scale {
		return nil, ErrInvalidPayload
	}
	total := whole*scale + frac
	if neg {
		total = -total
	}
	return &total, nil
}
