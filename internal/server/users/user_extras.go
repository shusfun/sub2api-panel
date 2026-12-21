package users

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const userAttributeTextLimit = 4000

var quotaPlatformName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type userAttributeOption = sitecall.UserAttributeOptionView
type userAttributeDefinition = sitecall.UserAttributeDefView
type userAttributeValue = sitecall.UserAttributeValueView

type userAttributeUpsertInput struct {
	Key         string                `json:"key"`
	Label       string                `json:"label"`
	Name        string                `json:"name,omitempty"`
	Type        string                `json:"type"`
	Description string                `json:"description,omitempty"`
	Required    bool                  `json:"required"`
	Enabled     *bool                 `json:"enabled,omitempty"`
	Options     []userAttributeOption `json:"options,omitempty"`
}

func validAttributeType(kind string) bool {
	return kind == "text" || kind == "number" || kind == "select" || kind == "boolean"
}

func (h *handler) userAttributeDefinitions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	result, err := siteQueryAs[[]userAttributeDefinition](r.Context(), h.s, siteID, "user_attrs.list", nil, url.Values{"enabled": {"true"}})
	if result == nil {
		result = []userAttributeDefinition{}
	}
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) allUserAttributeDefinitions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	result, err := siteQueryAs[[]userAttributeDefinition](r.Context(), h.s, siteID, "user_attrs.list", nil, nil)
	if result == nil {
		result = []userAttributeDefinition{}
	}
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) createUserAttributeDefinition(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[userAttributeUpsertInput](r)
	if err != nil || len(input.Key) == 0 || len(input.Key) > 64 || !validAttributeType(input.Type) ||
		(len(input.Label) == 0 && len(input.Name) == 0) || len(input.Label) > 120 || len(input.Name) > 120 || len(input.Description) > 500 || len(input.Options) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Name == "" {
		input.Name = input.Label
	}
	if input.Label == "" {
		input.Label = input.Name
	}
	result, err := siteMutateAs[userAttributeDefinition](r.Context(), h.s, siteID, "user_attrs.create", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "user_attr", input.Key, err)
	return platform.Send(w, http.StatusCreated, result, err)
}

func (h *handler) updateUserAttributeDefinition(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[userAttributeUpsertInput](r)
	if err != nil || len(input.Key) > 64 || (input.Type != "" && !validAttributeType(input.Type)) ||
		len(input.Label) > 120 || len(input.Name) > 120 || len(input.Description) > 500 || len(input.Options) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Name == "" && input.Label != "" {
		input.Name = input.Label
	}
	result, err := siteMutateAs[userAttributeDefinition](r.Context(), h.s, siteID, "user_attrs.update", idParam(id), nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "user_attr", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) deleteUserAttributeDefinition(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "user_attrs.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "user_attr", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) reorderUserAttributeDefinitions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs []int64 `json:"ids"`
	}](r)
	if err != nil || len(input.IDs) == 0 || len(input.IDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.IDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "user_attrs.reorder", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "user_attr", "reorder", err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) userAttributes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	action := platform.ActionUserRead
	if r.Method == http.MethodPut {
		action = platform.ActionUserWrite
	}
	siteID, err := h.authorizeSite(r, a, action)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	if r.Method == http.MethodPut {
		input, err := platform.DecodeBody[struct {
			Values map[int64]string `json:"values"`
		}](r)
		if err != nil || len(input.Values) == 0 || len(input.Values) > 100 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		for attrID, value := range input.Values {
			if attrID < 1 || len(value) > userAttributeTextLimit {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		result, err := siteMutateAs[[]userAttributeValue](r.Context(), h.s, siteID, "users.attrs.update", idParam(id), nil, input, "")
		if result == nil {
			result = []userAttributeValue{}
		}
		h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user_attrs", errTargetID(id), err)
		return platform.Send(w, http.StatusOK, result, err)
	}
	result, err := siteQueryAs[[]userAttributeValue](r.Context(), h.s, siteID, "users.attrs.get", idParam(id), nil)
	if result == nil {
		result = []userAttributeValue{}
	}
	return platform.Send(w, http.StatusOK, result, err)
}

type platformQuotaLimit struct {
	Platform      string `json:"platform"`
	DailyMicros   *int64 `json:"daily_limit_micros"`
	WeeklyMicros  *int64 `json:"weekly_limit_micros"`
	MonthlyMicros *int64 `json:"monthly_limit_micros"`
}

func (h *handler) userPlatformQuotas(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	action := platform.ActionUserRead
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		action = platform.ActionUserWrite
	}
	siteID, err := h.authorizeSite(r, a, action)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	var result sitecall.PlatformQuotasRespView
	switch r.Method {
	case http.MethodPut:
		input, err := platform.DecodeBody[struct {
			Quotas []platformQuotaLimit `json:"quotas"`
		}](r)
		if err != nil || input.Quotas == nil || len(input.Quotas) > 64 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		seen := make(map[string]bool, len(input.Quotas))
		for _, quota := range input.Quotas {
			if !quotaPlatformName.MatchString(quota.Platform) || seen[quota.Platform] {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			seen[quota.Platform] = true
			for _, lim := range []*int64{quota.DailyMicros, quota.WeeklyMicros, quota.MonthlyMicros} {
				if lim != nil && *lim < 0 {
					return platform.Fail(http.StatusBadRequest, "invalid_input")
				}
			}
		}
		result, err = siteMutateAs[sitecall.PlatformQuotasRespView](r.Context(), h.s, siteID, "users.quotas.update", idParam(id), nil, input, "")
		h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user_quotas", errTargetID(id), err)
		if err != nil {
			return err
		}
	case http.MethodPost:
		input, err := platform.DecodeBody[struct {
			Platform string `json:"platform"`
			Window   string `json:"window"`
		}](r)
		if err != nil || !quotaPlatformName.MatchString(input.Platform) || !slices.Contains([]string{"daily", "weekly", "monthly"}, input.Window) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		result, err = siteMutateAs[sitecall.PlatformQuotasRespView](r.Context(), h.s, siteID, "users.quotas.reset", idParam(id), nil, input, "")
		h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user_quotas", errTargetID(id), err)
		if err != nil {
			return err
		}
	default:
		result, err = siteQueryAs[sitecall.PlatformQuotasRespView](r.Context(), h.s, siteID, "users.quotas.get", idParam(id), nil)
		if err != nil {
			return err
		}
	}
	if result.Quotas == nil {
		result.Quotas = []sitecall.PlatformQuotaView{}
	}
	return platform.Send(w, http.StatusOK, result, nil)
}
