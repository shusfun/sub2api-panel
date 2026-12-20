package pool

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func validCompositeRouteInput(in compositeRouteInput) bool {
	return strings.TrimSpace(in.PublicModel) != "" && len(in.PublicModel) <= 128 &&
		(in.MatchType == "exact" || in.MatchType == "prefix") &&
		in.TargetPlatform != "" && in.TargetPlatform != "composite" && len(in.TargetPlatform) <= 50 &&
		len(in.UpstreamModel) <= 128 && len(in.Notes) <= 255 &&
		(in.Endpoint == "any" || in.Endpoint == "messages" || in.Endpoint == "count_tokens" || in.Endpoint == "responses" || in.Endpoint == "chat_completions" || in.Endpoint == "embeddings" || in.Endpoint == "images" || in.Endpoint == "gemini")
}

func (h *handler) listCompositeRoutes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := siteQueryAs[[]sitecall.PoolCompositeRouteView](h, r.Context(), siteID, "pool.group.composite.list", idPathParams(id), nil, poolReadTimeout)
	if err == nil && rows == nil {
		rows = []sitecall.PoolCompositeRouteView{}
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) createCompositeRoute(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[compositeRouteInput](r)
	if err != nil || !validCompositeRouteInput(input) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	created, err := siteMutateAs[sitecall.PoolCompositeRouteView](h, r.Context(), siteID, "pool.group.composite.create", idPathParams(id), nil, input, "", poolWriteTimeout)
	return platform.Send(w, http.StatusCreated, created, err)
}

func (h *handler) updateCompositeRoute(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	routeID, err := platform.PathID(r, "route")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[compositeRouteInput](r)
	if err != nil || !validCompositeRouteInput(input) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	params := map[string]string{"id": strconv.FormatInt(id, 10), "route": strconv.FormatInt(routeID, 10)}
	updated, err := siteMutateAs[sitecall.PoolCompositeRouteView](h, r.Context(), siteID, "pool.group.composite.update", params, nil, input, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, updated, err)
}

func (h *handler) deleteCompositeRoute(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	routeID, err := platform.PathID(r, "route")
	if err != nil {
		return err
	}
	params := map[string]string{"id": strconv.FormatInt(id, 10), "route": strconv.FormatInt(routeID, 10)}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.group.composite.delete", params, nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) previewCompositeRoute(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Model    string `json:"model"`
		Endpoint string `json:"endpoint"`
	}](r)
	if err != nil || strings.TrimSpace(input.Model) == "" || len(input.Model) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Endpoint == "" {
		input.Endpoint = "any"
	}
	decision, err := siteMutateAs[sitecall.PoolCompositePreviewView](h, r.Context(), siteID, "pool.group.composite.preview", idPathParams(id), nil, input, "", poolReadTimeout)
	return platform.Send(w, http.StatusOK, decision, err)
}

func projectPoolChannel(ch sitecall.PoolChannelView) (sitecall.PoolChannelView, error) {
	if ch.ID < 1 || ch.Name == "" {
		return sitecall.PoolChannelView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if ch.GroupIDs == nil {
		ch.GroupIDs = []int64{}
	}
	if ch.ModelPricing == nil {
		ch.ModelPricing = []sitecall.PoolModelPricing{}
	}
	if ch.ModelMapping == nil {
		ch.ModelMapping = map[string]map[string]string{}
	}
	return ch, nil
}

func (h *handler) listChannels(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "search", "status", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	rows, err := siteQueryPage(h, r.Context(), siteID, "pool.channels.list", page, params, projectPoolChannel)
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) getChannel(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	ch, err := siteQueryAs[sitecall.PoolChannelView](h, r.Context(), siteID, "pool.channel.get", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolChannel(ch)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) createChannel(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[channelInput](r)
	if err != nil || strings.TrimSpace(input.Name) == "" || len(input.Name) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	ch, err := siteMutateAs[sitecall.PoolChannelView](h, r.Context(), siteID, "pool.channel.create", nil, nil, input, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolChannel(ch)
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) updateChannel(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[channelInput](r)
	if err != nil || input.Name != "" && (strings.TrimSpace(input.Name) == "" || len(input.Name) > 100) ||
		input.Status != "" && input.Status != "active" && input.Status != "disabled" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	ch, err := siteMutateAs[sitecall.PoolChannelView](h, r.Context(), siteID, "pool.channel.update", idPathParams(id), nil, input, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolChannel(ch)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) deleteChannel(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.channel.delete", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) getChannelModelDefaultPricing(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	if model == "" || len(model) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	res, err := siteQueryAs[sitecall.PoolChannelModelPricingView](h, r.Context(), siteID, "pool.channel.model_pricing", nil, url.Values{"model": {model}}, poolReadTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) syncChannelPricingModels(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	plat := strings.TrimSpace(r.URL.Query().Get("platform"))
	if plat == "" || len(plat) > 50 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	res, err := siteQueryAs[sitecall.PoolModelsListView](h, r.Context(), siteID, "pool.channel.sync_models", nil, url.Values{"platform": {plat}}, poolReadTimeout)
	if err == nil && res.Models == nil {
		res.Models = []string{}
	}
	return platform.Send(w, http.StatusOK, res, err)
}
