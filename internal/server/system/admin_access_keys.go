package system

import (
	"net/http"
	"net/netip"
	"regexp"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

var scopedAdminKeyID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type adminAccessRule = sitecall.ScopedAccessRuleView
type adminAccessPolicy = sitecall.ScopedAccessPolicyView

type adminAccessKeyInput struct {
	Name              string            `json:"name"`
	Description       string            `json:"description"`
	Enabled           bool              `json:"enabled"`
	Expires           *time.Time        `json:"expires_at"`
	AllowedIPs        []string          `json:"allowed_ips"`
	Policy            adminAccessPolicy `json:"policy"`
	ConfirmFullAccess bool              `json:"confirm_full_access,omitempty"`
}

type scopedAdminKeyView = sitecall.ScopedAdminKeyView

func validKeyIPRules(rules *[]string) bool {
	if rules == nil {
		return true
	}
	if len(*rules) > 100 {
		return false
	}
	for _, rule := range *rules {
		if len(rule) > 64 {
			return false
		}
		if _, err := netip.ParsePrefix(rule); err != nil {
			if _, addressErr := netip.ParseAddr(rule); addressErr != nil {
				return false
			}
		}
	}
	return true
}

func (h *handler) scopedAdminKeys(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		result, err := siteQueryAs[sitecall.ScopedAdminKeysListView](h.s, r.Context(), siteID, "system.access_keys.list", nil, nil)
		if err == nil && result.Items == nil {
			result.Items = []scopedAdminKeyView{}
		}
		return platform.Send(w, http.StatusOK, result, err)
	}

	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		TOTP   string               `json:"totp"`
		Config *adminAccessKeyInput `json:"config,omitempty"`
	}](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if id != "" && !scopedAdminKeyID.MatchString(id) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	action := r.PathValue("action")
	if action != "" && !(r.Method == http.MethodPost && action == "rotate" || r.Method == http.MethodDelete && action == "record") {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	hasConfig := action == "" && r.Method != http.MethodDelete
	if hasConfig {
		if input.Config == nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		fields := map[string]string{}
		if len(input.Config.Name) < 1 || len(input.Config.Name) > 100 {
			fields["name"] = "名称需在 1 到 100 个字符之间"
		}
		if !validKeyIPRules(&input.Config.AllowedIPs) {
			fields["allowed_ips"] = "请填写合法的 IPv4 / IPv6 地址或 CIDR 网段"
		}
		if input.Config.Policy.FullAccess && !input.Config.ConfirmFullAccess {
			fields["full_access"] = "授予全部管理权限前需明确确认"
		}
		if len(fields) > 0 {
			return platform.FailFields(fields)
		}
	} else if input.Config != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}

	var pathParams map[string]string
	if id != "" {
		pathParams = map[string]string{"id": id}
	}
	switch {
	case r.Method == http.MethodPost && action == "rotate":
		result, mErr := siteMutateAs[sitecall.ScopedAdminKeyCreatedView](h.s, r.Context(), siteID, "system.access_keys.rotate", pathParams, nil, nil, "")
		if mErr == nil && (result.Key == "" || !scopedAdminKeyID.MatchString(result.Item.ID)) {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		w.Header().Set("Cache-Control", "no-store")
		return platform.Send(w, http.StatusOK, result, mErr)
	case r.Method == http.MethodPost:
		result, mErr := siteMutateAs[sitecall.ScopedAdminKeyCreatedView](h.s, r.Context(), siteID, "system.access_keys.create", nil, nil, input.Config, "")
		if mErr == nil && (result.Key == "" || !scopedAdminKeyID.MatchString(result.Item.ID)) {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		w.Header().Set("Cache-Control", "no-store")
		return platform.Send(w, http.StatusOK, result, mErr)
	case r.Method == http.MethodPut:
		result, mErr := siteMutateAs[scopedAdminKeyView](h.s, r.Context(), siteID, "system.access_keys.update", pathParams, nil, input.Config, "")
		if mErr == nil && result.ID != id {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		return platform.Send(w, http.StatusOK, result, mErr)
	case r.Method == http.MethodDelete && action == "record":
		_, mErr := siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.access_keys.delete_record", pathParams, nil, nil, "")
		return platform.Send(w, http.StatusOK, struct{}{}, mErr)
	default:
		_, mErr := siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.access_keys.delete", pathParams, nil, nil, "")
		return platform.Send(w, http.StatusOK, struct{}{}, mErr)
	}
}
