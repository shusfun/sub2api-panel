package billing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) registerRedeemAndGrantRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/grant", false, issuerCall[platform.Grant](h.s, "GET", fixed("/internal/grant"), nil))
	h.s.Route(mux, "GET /api/issues", false, issuerCall[platform.PageResult[platform.IssueEvent]](h.s, "GET", issuePage, nil))
	h.s.Route(mux, "POST /api/issues", false, issuerCall[platform.IssueResult](h.s, "POST", fixed("/internal/issues"), readInput[platform.IssueInput]))
	h.s.Route(mux, "GET /api/admin/grants/{user}", true, issuerCall[platform.Grant](h.s, "GET", grantPath, nil))
	h.s.Route(mux, "PUT /api/admin/grants/{user}", true, issuerCall[struct{}](h.s, "PUT", grantPath, readInput[platform.GrantChange]))
	h.s.Route(mux, "DELETE /api/admin/grants/{user}", true, issuerCall[struct{}](h.s, "DELETE", grantPath, nil))
	h.s.Route(mux, "POST /api/admin/issues/{operation}/resolve", true, issuerCall[struct{}](h.s, "POST", resolvePath, readInput[platform.Reconciliation]))
}

func fixed(path string) func(*http.Request) (string, error) {
	return func(*http.Request) (string, error) { return path, nil }
}

func issuePage(r *http.Request) (string, error) {
	page, err := platform.RequestedPage(r)
	return fmt.Sprintf("/internal/issues?page=%d", page), err
}

func grantPath(r *http.Request) (string, error) {
	user, err := platform.PathID(r, "user")
	return fmt.Sprintf("/internal/grants/%d", user), err
}

func resolvePath(r *http.Request) (string, error) {
	id := r.PathValue("operation")
	if !platform.OperationPattern.MatchString(id) {
		return "", platform.Fail(400, "invalid_input")
	}
	return "/internal/issues/" + id + "/resolve", nil
}

func readInput[T any](r *http.Request) (any, error) { return platform.DecodeBody[T](r) }

func issuerCall[T any](s *core.Server, method string, path func(*http.Request) (string, error),
	input func(*http.Request) (any, error)) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		route, err := path(r)
		if err != nil {
			return err
		}
		var body any
		if input != nil {
			body, err = input(r)
			if err != nil {
				return err
			}
		}
		res, err := s.Issuer.Open(r.Context(), method, route, a.Tokens.Access, s.Secret, "", body)
		if err != nil {
			return platform.Fail(503, "issue_service_unavailable")
		}
		defer res.Body.Close()
		dec := json.NewDecoder(http.MaxBytesReader(w, res.Body, 128<<10))
		if res.StatusCode >= 400 {
			var out struct {
				Code string `json:"code"`
			}
			if dec.Decode(&out) != nil || !strings.Contains("|invalid_input|invalid_grant|invalid_upstream|sign_in_required|not_allowed|official_confirmation_required|not_found|grant_exhausted|duplicate_operation|issue_unknown|issue_rejected|operation_unavailable|code_mismatch|totp_required|operation_rejected|rate_limited|service_unavailable|", "|"+out.Code+"|") {
				return platform.Fail(502, "issuer_error")
			}
			return platform.Fail(res.StatusCode, out.Code)
		}
		var out T
		if dec.Decode(&out) != nil {
			return platform.Fail(502, "issuer_error")
		}
		platform.WriteJSON(w, res.StatusCode, out)
		return nil
	}
}
