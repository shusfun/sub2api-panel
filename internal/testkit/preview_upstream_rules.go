package testkit

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (f *fixture) servePreviewUpstreamRules(w http.ResponseWriter, r *http.Request, path string) bool {
	const (
		passthroughBase = "/admin/error-passthrough-rules"
		tlsBase         = "/admin/tls-fingerprint-profiles"
	)
	isPassthrough := path == passthroughBase || strings.HasPrefix(path, passthroughBase+"/")
	isTLS := path == tlsBase || strings.HasPrefix(path, tlsBase+"/")
	if !isPassthrough && !isTLS {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if isPassthrough {
		if f.previewPassthroughRules == nil {
			f.previewPassthroughSeq = 3
			f.previewPassthroughRules = []map[string]any{{
				"id": int64(3), "name": "rate limit", "enabled": true, "priority": 1, "error_codes": []int{429}, "keywords": []string{"quota"},
				"match_mode": "any", "platforms": []string{"openai"}, "passthrough_code": true, "response_code": nil, "passthrough_body": false,
				"custom_message": nil, "skip_monitoring": false, "description": nil, "updated_at": "2026-11-21T10:00:00Z",
			}}
		}
		if path == passthroughBase {
			switch r.Method {
			case http.MethodGet:
				officialSuccess(w, f.previewPassthroughRules)
				return true
			case http.MethodPost:
				var input map[string]any
				if json.NewDecoder(r.Body).Decode(&input) != nil {
					w.WriteHeader(http.StatusBadRequest)
					return true
				}
				f.previewPassthroughSeq++
				row := map[string]any{
					"id": f.previewPassthroughSeq, "name": "", "enabled": true, "priority": 0,
					"error_codes": []int{}, "keywords": []string{}, "match_mode": "any", "platforms": []string{},
					"passthrough_code": true, "response_code": nil, "passthrough_body": false,
					"custom_message": nil, "skip_monitoring": false, "description": nil,
					"updated_at": time.Now().UTC().Format(time.RFC3339),
				}
				mergePreviewRow(row, input)
				f.previewPassthroughRules = append(f.previewPassthroughRules, row)
				officialSuccess(w, row)
				return true
			}
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(path, passthroughBase+"/"), 10, 64)
		if err != nil {
			return false
		}
		idx := slices.IndexFunc(f.previewPassthroughRules, func(row map[string]any) bool { return row["id"] == id })
		if idx < 0 {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		switch r.Method {
		case http.MethodGet:
			officialSuccess(w, f.previewPassthroughRules[idx])
		case http.MethodPut:
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			mergePreviewRow(f.previewPassthroughRules[idx], input)
			f.previewPassthroughRules[idx]["updated_at"] = time.Now().UTC().Format(time.RFC3339)
			officialSuccess(w, f.previewPassthroughRules[idx])
		case http.MethodDelete:
			f.previewPassthroughRules = slices.Delete(f.previewPassthroughRules, idx, idx+1)
			officialSuccess(w, struct{}{})
		default:
			return false
		}
		return true
	}

	if f.previewTLSProfiles == nil {
		f.previewTLSSeq = 4
		f.previewTLSProfiles = []map[string]any{{
			"id": int64(4), "name": "chrome", "description": nil, "enable_grease": true, "cipher_suites": []int{4865}, "curves": []int{29},
			"point_formats": []int{0}, "signature_algorithms": []int{1027}, "alpn_protocols": []string{"h2"}, "supported_versions": []int{772},
			"key_share_groups": []int{29}, "psk_modes": []int{1}, "extensions": []int{0}, "updated_at": "2026-11-21T10:00:00Z",
		}}
	}
	if path == tlsBase {
		switch r.Method {
		case http.MethodGet:
			officialSuccess(w, f.previewTLSProfiles)
			return true
		case http.MethodPost:
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			f.previewTLSSeq++
			row := map[string]any{
				"id": f.previewTLSSeq, "name": "", "description": nil, "enable_grease": true,
				"cipher_suites": []int{}, "curves": []int{}, "point_formats": []int{},
				"signature_algorithms": []int{}, "alpn_protocols": []string{}, "supported_versions": []int{},
				"key_share_groups": []int{}, "psk_modes": []int{}, "extensions": []int{},
				"updated_at": time.Now().UTC().Format(time.RFC3339),
			}
			mergePreviewRow(row, input)
			f.previewTLSProfiles = append(f.previewTLSProfiles, row)
			officialSuccess(w, row)
			return true
		}
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(path, tlsBase+"/"), 10, 64)
	if err != nil {
		return false
	}
	idx := slices.IndexFunc(f.previewTLSProfiles, func(row map[string]any) bool { return row["id"] == id })
	if idx < 0 {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	switch r.Method {
	case http.MethodGet:
		officialSuccess(w, f.previewTLSProfiles[idx])
	case http.MethodPut:
		var input map[string]any
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		mergePreviewRow(f.previewTLSProfiles[idx], input)
		f.previewTLSProfiles[idx]["updated_at"] = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, f.previewTLSProfiles[idx])
	case http.MethodDelete:
		f.previewTLSProfiles = slices.Delete(f.previewTLSProfiles, idx, idx+1)
		officialSuccess(w, struct{}{})
	default:
		return false
	}
	return true
}
