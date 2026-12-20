package pool

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type AccountModelDriftView struct {
	UpstreamCount   int      `json:"upstream_count"`
	MappedCount     int      `json:"mapped_count"`
	MatchedCount    int      `json:"matched_count"`
	MissingUpstream []string `json:"missing_upstream"`
	NewUpstream     []string `json:"new_upstream"`
	CheckedAt       string   `json:"checked_at"`
}

func (h *handler) adminAccountModelsDrift(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	params := idPathParams(id)
	account, err := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", params, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if account.ID != id {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	upstreamModels, err := siteQueryAs[[]sitecall.PoolModelOption](h, r.Context(), siteID, "pool.account.models", params, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	upstreamIDs := make([]string, 0, len(upstreamModels))
	for _, m := range upstreamModels {
		if trimmed := strings.TrimSpace(m.ID); trimmed != "" {
			upstreamIDs = append(upstreamIDs, trimmed)
		}
	}
	view := computeAccountModelDrift(upstreamIDs, account.ModelMapping, account.Extra.ModelAllowlist, time.Now().UTC())
	return platform.Send(w, http.StatusOK, view, nil)
}

func computeAccountModelDrift(upstreamIDs []string, modelMapping map[string]string, allowlist []string, now time.Time) AccountModelDriftView {
	upstreamSet := make(map[string]bool, len(upstreamIDs))
	for _, id := range upstreamIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			upstreamSet[trimmed] = true
		}
	}
	configuredSet := make(map[string]bool)
	trimmedMapping := make(map[string]string, len(modelMapping))
	for from, to := range modelMapping {
		f := strings.TrimSpace(from)
		t := strings.TrimSpace(to)
		if f != "" && t != "" {
			trimmedMapping[f] = t
		}
		if t != "" {
			configuredSet[t] = true
		} else if f != "" {
			configuredSet[f] = true
		}
	}
	for _, allowed := range allowlist {
		m := strings.TrimSpace(allowed)
		if m == "" {
			continue
		}
		if target, mapped := trimmedMapping[m]; mapped && target != "" {
			configuredSet[target] = true
		} else {
			configuredSet[m] = true
		}
	}
	missing := make([]string, 0)
	matched := 0
	for target := range configuredSet {
		if upstreamSet[target] {
			matched++
		} else {
			missing = append(missing, target)
		}
	}
	newModels := make([]string, 0)
	for id := range upstreamSet {
		if !configuredSet[id] {
			newModels = append(newModels, id)
		}
	}
	slices.Sort(missing)
	slices.Sort(newModels)
	return AccountModelDriftView{
		UpstreamCount:   len(upstreamSet),
		MappedCount:     len(configuredSet),
		MatchedCount:    matched,
		MissingUpstream: missing,
		NewUpstream:     newModels,
		CheckedAt:       now.UTC().Format(time.RFC3339),
	}
}
