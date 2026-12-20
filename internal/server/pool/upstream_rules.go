package pool

import (
	"net/http"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type passthroughInput struct {
	Name            string   `json:"name"`
	Enabled         bool     `json:"enabled"`
	Priority        int      `json:"priority"`
	ErrorCodes      []int    `json:"error_codes"`
	Keywords        []string `json:"keywords"`
	MatchMode       string   `json:"match_mode"`
	Platforms       []string `json:"platforms"`
	PassthroughCode bool     `json:"passthrough_code"`
	ResponseCode    *int     `json:"response_code"`
	PassthroughBody bool     `json:"passthrough_body"`
	CustomMessage   *string  `json:"custom_message"`
	SkipMonitoring  bool     `json:"skip_monitoring"`
	Description     *string  `json:"description"`
}

type tlsProfileInput struct {
	Name                string   `json:"name"`
	Description         *string  `json:"description"`
	EnableGREASE        bool     `json:"enable_grease"`
	CipherSuites        []uint16 `json:"cipher_suites"`
	Curves              []uint16 `json:"curves"`
	PointFormats        []uint16 `json:"point_formats"`
	SignatureAlgorithms []uint16 `json:"signature_algorithms"`
	ALPNProtocols       []string `json:"alpn_protocols"`
	SupportedVersions   []uint16 `json:"supported_versions"`
	KeyShareGroups      []uint16 `json:"key_share_groups"`
	PSKModes            []uint16 `json:"psk_modes"`
	Extensions          []uint16 `json:"extensions"`
}

func (h *handler) registerRuleRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/error-passthrough-rules", false, h.passthroughList)
	h.s.Route(mux, "GET /api/admin/error-passthrough-rules/{id}", false, h.passthroughOne)
	h.s.Route(mux, "POST /api/admin/error-passthrough-rules", false, h.passthroughSave)
	h.s.Route(mux, "PUT /api/admin/error-passthrough-rules/{id}", false, h.passthroughSave)
	h.s.Route(mux, "DELETE /api/admin/error-passthrough-rules/{id}", false, h.ruleDelete("pool.passthrough.delete"))
	h.s.Route(mux, "GET /api/admin/tls-fingerprint-profiles", false, h.tlsList)
	h.s.Route(mux, "GET /api/admin/tls-fingerprint-profiles/{id}", false, h.tlsOne)
	h.s.Route(mux, "POST /api/admin/tls-fingerprint-profiles", false, h.tlsSave)
	h.s.Route(mux, "PUT /api/admin/tls-fingerprint-profiles/{id}", false, h.tlsSave)
	h.s.Route(mux, "DELETE /api/admin/tls-fingerprint-profiles/{id}", false, h.ruleDelete("pool.tls_profile.delete"))
	h.s.Route(mux, "POST /api/admin/accounts/{id}/set-privacy", false, h.accountPrivacy)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/shadow", false, h.accountShadow)
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func projectRule(r sitecall.PoolPassthroughRuleView) (sitecall.PoolPassthroughRuleView, error) {
	r.ErrorCodes, r.Keywords, r.Platforms = nonNil(r.ErrorCodes), nonNil(r.Keywords), nonNil(r.Platforms)
	return r, platform.RequiredID(r.ID)
}

func projectTLS(p sitecall.PoolTLSProfileView) (sitecall.PoolTLSProfileView, error) {
	p.CipherSuites, p.Curves, p.PointFormats = nonNil(p.CipherSuites), nonNil(p.Curves), nonNil(p.PointFormats)
	p.SignatureAlgorithms, p.ALPNProtocols, p.SupportedVersions = nonNil(p.SignatureAlgorithms), nonNil(p.ALPNProtocols), nonNil(p.SupportedVersions)
	p.KeyShareGroups, p.PSKModes, p.Extensions = nonNil(p.KeyShareGroups), nonNil(p.PSKModes), nonNil(p.Extensions)
	return p, platform.RequiredID(p.ID)
}

func (h *handler) passthroughList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	rows, err := siteQueryAs[[]sitecall.PoolPassthroughRuleView](h, r.Context(), siteID, "pool.passthrough.list", nil, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	items, err := platform.ProjectList(rows, projectRule)
	return platform.Send(w, http.StatusOK, platform.PageResult[sitecall.PoolPassthroughRuleView]{Items: items, Pages: 1}, err)
}

func (h *handler) passthroughOne(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := siteQueryAs[sitecall.PoolPassthroughRuleView](h, r.Context(), siteID, "pool.passthrough.get", idPathParams(id), nil, poolReadTimeout)
	if err == nil {
		row, err = projectRule(row)
	}
	return platform.Send(w, http.StatusOK, row, err)
}

func validRuleInput(in passthroughInput) bool {
	if n := len(strings.TrimSpace(in.Name)); n == 0 || n > 100 {
		return false
	}
	if in.MatchMode != "any" && in.MatchMode != "all" || in.Priority < 0 || in.Priority > 100000 ||
		len(in.ErrorCodes) > 50 || len(in.Keywords) > 50 || len(in.Platforms) > 20 {
		return false
	}
	for _, code := range in.ErrorCodes {
		if code < 100 || code > 599 {
			return false
		}
	}
	for _, word := range in.Keywords {
		if strings.TrimSpace(word) == "" || len(word) > 200 {
			return false
		}
	}
	if in.ResponseCode != nil && (*in.ResponseCode < 100 || *in.ResponseCode > 599) {
		return false
	}
	if in.CustomMessage != nil && len(*in.CustomMessage) > 2000 || in.Description != nil && len(*in.Description) > 500 {
		return false
	}
	return len(in.ErrorCodes) > 0 || len(in.Keywords) > 0
}

func (h *handler) passthroughSave(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[passthroughInput](r)
	if err != nil {
		return err
	}
	input.ErrorCodes, input.Keywords, input.Platforms = nonNil(input.ErrorCodes), nonNil(input.Keywords), nonNil(input.Platforms)
	if !validRuleInput(input) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	endpointID, status := "pool.passthrough.create", http.StatusCreated
	var pathParams map[string]string
	if r.Method == http.MethodPut {
		id, pErr := platform.PathID(r, "id")
		if pErr != nil {
			return pErr
		}
		endpointID, status = "pool.passthrough.update", http.StatusOK
		pathParams = idPathParams(id)
	}
	row, err := siteMutateAs[sitecall.PoolPassthroughRuleView](h, r.Context(), siteID, endpointID, pathParams, nil, input, "", poolWriteTimeout)
	if err == nil {
		row, err = projectRule(row)
	}
	return platform.Send(w, status, row, err)
}

func (h *handler) ruleDelete(endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, endpointID, idPathParams(id), nil, nil, "", poolWriteTimeout)
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}

func (h *handler) tlsList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	rows, err := siteQueryAs[[]sitecall.PoolTLSProfileView](h, r.Context(), siteID, "pool.tls_profiles.list", nil, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	items, err := platform.ProjectList(rows, projectTLS)
	return platform.Send(w, http.StatusOK, platform.PageResult[sitecall.PoolTLSProfileView]{Items: items, Pages: 1}, err)
}

func (h *handler) tlsOne(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := siteQueryAs[sitecall.PoolTLSProfileView](h, r.Context(), siteID, "pool.tls_profile.get", idPathParams(id), nil, poolReadTimeout)
	if err == nil {
		row, err = projectTLS(row)
	}
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) tlsSave(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[tlsProfileInput](r)
	if err != nil {
		return err
	}
	if n := len(strings.TrimSpace(input.Name)); n == 0 || n > 100 || input.Description != nil && len(*input.Description) > 500 ||
		len(input.CipherSuites) > 100 || len(input.Curves) > 50 || len(input.Extensions) > 100 || len(input.ALPNProtocols) > 10 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	input.CipherSuites, input.Curves, input.PointFormats = nonNil(input.CipherSuites), nonNil(input.Curves), nonNil(input.PointFormats)
	input.SignatureAlgorithms, input.ALPNProtocols, input.SupportedVersions = nonNil(input.SignatureAlgorithms), nonNil(input.ALPNProtocols), nonNil(input.SupportedVersions)
	input.KeyShareGroups, input.PSKModes, input.Extensions = nonNil(input.KeyShareGroups), nonNil(input.PSKModes), nonNil(input.Extensions)
	endpointID, status := "pool.tls_profile.create", http.StatusCreated
	var pathParams map[string]string
	if r.Method == http.MethodPut {
		id, pErr := platform.PathID(r, "id")
		if pErr != nil {
			return pErr
		}
		endpointID, status = "pool.tls_profile.update", http.StatusOK
		pathParams = idPathParams(id)
	}
	row, err := siteMutateAs[sitecall.PoolTLSProfileView](h, r.Context(), siteID, endpointID, pathParams, nil, input, "", poolWriteTimeout)
	if err == nil {
		row, err = projectTLS(row)
	}
	return platform.Send(w, status, row, err)
}

func (h *handler) accountPrivacy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	res, err := siteMutateAs[sitecall.PoolAccountPrivacyView](h, r.Context(), siteID, "pool.account.privacy", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) accountShadow(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Name        string  `json:"name"`
		Priority    int     `json:"priority"`
		Concurrency int     `json:"concurrency"`
		GroupIDs    []int64 `json:"group_ids"`
	}](r)
	if err != nil {
		return err
	}
	if len(input.Name) > 100 || input.Priority < 0 || input.Priority > 100000 || input.Concurrency < 0 || input.Concurrency > 100000 || len(input.GroupIDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, gid := range input.GroupIDs {
		if gid < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	input.GroupIDs = nonNil(input.GroupIDs)
	row, err := siteMutateAs[sitecall.PoolAccountShadowView](h, r.Context(), siteID, "pool.account.shadow", idPathParams(id), nil, input, "", poolWriteTimeout)
	if err == nil {
		err = platform.RequiredID(row.ID)
	}
	return platform.Send(w, http.StatusCreated, row, err)
}
