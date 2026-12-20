package system

import (
	"net/http"
	"net/url"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type adminComplianceView = sitecall.ComplianceView

func (h *handler) adminCompliance(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	var (
		status adminComplianceView
		err    error
	)
	if r.Method == http.MethodPost {
		siteID, sErr := h.resolveSiteWrite(r, a)
		if sErr != nil {
			return sErr
		}
		input, dErr := platform.DecodeBody[struct {
			Phrase string `json:"phrase"`
		}](r)
		if dErr != nil {
			return dErr
		}
		input.Phrase = strings.TrimSpace(input.Phrase)
		if input.Phrase == "" || len(input.Phrase) > 1000 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body := map[string]string{"phrase": input.Phrase, "language": "zh"}
		status, err = siteMutateAs[adminComplianceView](h.s, r.Context(), siteID, "system.compliance.accept", nil, nil, body, "")
	} else {
		siteID, sErr := h.resolveSiteRead(r, a)
		if sErr != nil {
			return sErr
		}
		status, err = siteQueryAs[adminComplianceView](h.s, r.Context(), siteID, "system.compliance.get", nil, nil)
	}
	if err != nil {
		return err
	}
	if status.Required {
		document, pErr := url.Parse(status.Document)
		if pErr != nil || document.Scheme != "https" || document.User != nil || document.Host != "github.com" ||
			!strings.HasPrefix(document.Path, "/Wei-Shaw/sub2api/blob/") || status.Version == "" || status.Phrase == "" {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
	}
	platform.WriteJSON(w, http.StatusOK, status)
	return nil
}
