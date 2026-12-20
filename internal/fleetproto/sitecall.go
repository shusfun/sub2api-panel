package fleetproto

import (
	"encoding/json"
	"errors"
	"strings"
)

const (
	// MaxSiteCallEndpointIDLen bounds stable allowlisted endpoint identifiers.
	MaxSiteCallEndpointIDLen = 80
	// MaxSiteCallPathParams bounds the number of path parameters per call.
	MaxSiteCallPathParams = 16
	// MaxSiteCallQueryParams bounds the number of query parameters per call.
	MaxSiteCallQueryParams = 64
	// MaxSiteCallParamLen bounds individual parameter keys and values.
	MaxSiteCallParamLen = 256
)

// SiteCallParams is the wire payload for CommandSiteQuery ("site.query") and
// CommandSiteMutate ("site.mutate"). Arbitrary URLs or raw paths are forbidden;
// Gate resolves EndpointID strictly against its compiled allowlist registry.
type SiteCallParams struct {
	EndpointID string            `json:"endpoint_id"`
	PathParams map[string]string `json:"path_params,omitempty"`
	Query      map[string]string `json:"query,omitempty"`
	Body       json.RawMessage   `json:"body,omitempty"`
}

// ValidateSiteCallEndpointID checks that id is a safe, stable allowlist key
// (lowercase ASCII letters, digits, dots, underscores, hyphens; no paths or traversal).
func ValidateSiteCallEndpointID(id string) error {
	if len(id) == 0 || len(id) > MaxSiteCallEndpointIDLen {
		return errors.New("invalid endpoint_id length")
	}
	if strings.Contains(id, "..") {
		return errors.New("invalid endpoint_id sequence")
	}
	first := id[0]
	if !((first >= 'a' && first <= 'z') || (first >= '0' && first <= '9')) {
		return errors.New("endpoint_id must start with lowercase alphanumeric")
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
		if !ok {
			return errors.New("endpoint_id contains disallowed character")
		}
	}
	last := id[len(id)-1]
	if last == '.' {
		return errors.New("endpoint_id must not end with dot")
	}
	return nil
}

// Validate checks structural bounds for SiteCallParams before signing or dispatch.
func (p SiteCallParams) Validate() error {
	if err := ValidateSiteCallEndpointID(p.EndpointID); err != nil {
		return err
	}
	if len(p.PathParams) > MaxSiteCallPathParams {
		return errors.New("too many path_params")
	}
	for k, v := range p.PathParams {
		if k == "" || len(k) > MaxSiteCallParamLen || len(v) > MaxSiteCallParamLen {
			return errors.New("invalid path_param length")
		}
	}
	if len(p.Query) > MaxSiteCallQueryParams {
		return errors.New("too many query params")
	}
	for k, v := range p.Query {
		if len(k) > MaxSiteCallParamLen || len(v) > MaxSiteCallParamLen {
			return errors.New("invalid query param length")
		}
	}
	if len(p.Body) > MaxPayloadBytes {
		return errors.New("sitecall body exceeds size limit")
	}
	if len(p.Body) > 0 && !json.Valid(p.Body) {
		return errors.New("sitecall body is not valid json")
	}
	return nil
}
