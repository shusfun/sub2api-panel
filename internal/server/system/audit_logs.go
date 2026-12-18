package system

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type AuditEntry struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	ActorID   *int64    `json:"actor_user_id,omitempty"`
	Email     string    `json:"actor_email"`
	Role      string    `json:"actor_role"`
	Auth      string    `json:"auth_method"`
	Action    string    `json:"action"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	RequestID string    `json:"request_id"`
	IP        string    `json:"client_ip"`
	Status    int       `json:"status_code"`
	Latency   int64     `json:"latency_ms"`
}

func projectAuditEntry(row AuditEntry) (AuditEntry, error) {
	row.Path, _, _ = strings.Cut(row.Path, "?")
	return row, platform.RequiredID(row.ID)
}

func isReadonlyAuditNoise(action string) bool {
	act := strings.TrimSpace(strings.ToLower(action))
	return strings.HasSuffix(act, ".read") || act == "today_stats.batch.create"
}

func (h *handler) auditLogList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	page, query, err := platform.ListQuery(r, "q", "actor_email", "action", "method", "success", "start_time", "end_time")
	if err != nil {
		return err
	}
	rawExclude := strings.TrimSpace(r.URL.Query().Get("exclude_readonly"))
	if rawExclude != "" && rawExclude != "true" && rawExclude != "false" {
		return platform.Fail(400, "invalid_input")
	}
	w.Header().Set("Cache-Control", "no-store")
	if rawExclude != "true" {
		rows, err := core.QueryPage(r.Context(), h.s.Upstream, a.Tokens.Access, "/admin/audit-logs", page, query, projectAuditEntry)
		return platform.Send(w, http.StatusOK, rows, err)
	}
	rows, err := h.auditLogListFiltered(r, a.Tokens.Access, page, query)
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) auditLogListFiltered(r *http.Request, token string, page int, query url.Values) (platform.PageResult[AuditEntry], error) {
	const batch = 100
	const maxScanPages = 25
	offset := (page - 1) * platform.PageSize
	need := offset + platform.PageSize + 1
	scanQuery := make(url.Values, len(query)+2)
	for k, v := range query {
		scanQuery[k] = append([]string(nil), v...)
	}
	scanQuery.Set("page_size", strconv.Itoa(batch))

	filtered := make([]AuditEntry, 0, min(need, batch))
	exhausted := false
	for cursor := 1; cursor <= maxScanPages; cursor++ {
		scanQuery.Set("page", strconv.Itoa(cursor))
		raw, err := platform.Upstream[platform.WirePage[AuditEntry]](r.Context(), h.s.Upstream, http.MethodGet, "/admin/audit-logs?"+scanQuery.Encode(), token, "", "", nil)
		if err != nil {
			return platform.PageResult[AuditEntry]{}, err
		}
		if raw.Total != nil && *raw.Total < 0 {
			return platform.PageResult[AuditEntry]{}, platform.Fail(502, "invalid_upstream")
		}
		pages := -1
		if raw.Pages != nil {
			pages = *raw.Pages
		} else if raw.Total != nil {
			pages = int((*raw.Total + batch - 1) / batch)
		}
		if pages < 0 || len(raw.Items) > batch {
			return platform.PageResult[AuditEntry]{}, platform.Fail(502, "invalid_upstream")
		}
		for _, item := range raw.Items {
			if isReadonlyAuditNoise(item.Action) {
				continue
			}
			projected, pErr := projectAuditEntry(item)
			if pErr != nil {
				return platform.PageResult[AuditEntry]{}, pErr
			}
			filtered = append(filtered, projected)
		}
		if cursor >= pages || len(raw.Items) == 0 {
			exhausted = true
			break
		}
		if len(filtered) >= need {
			break
		}
	}
	start := min(offset, len(filtered))
	end := min(start+platform.PageSize, len(filtered))
	items := filtered[start:end]
	if exhausted {
		total := int64(len(filtered))
		totalPages := (len(filtered) + platform.PageSize - 1) / platform.PageSize
		return platform.PageResult[AuditEntry]{Items: items, More: end < len(filtered), Pages: totalPages, Total: &total}, nil
	}
	more := len(filtered) > end
	pages := page
	if more {
		pages = page + 1
	}
	return platform.PageResult[AuditEntry]{Items: items, More: more, Pages: pages}, nil
}

func (h *handler) auditLogDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := platform.Upstream[AuditEntry](r.Context(), h.s.Upstream, http.MethodGet, fmt.Sprintf("/admin/audit-logs/%d", id), a.Tokens.Access, "", "", nil)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	row, err = projectAuditEntry(row)
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) auditLogClear(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	input, err := platform.DecodeBody[struct {
		TOTP string `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	if !platform.OTPPattern.MatchString(input.TOTP) {
		return platform.FailField("totp", "请输入 6 位数字验证码")
	}
	result, err := platform.Upstream[struct {
		Deleted int64 `json:"deleted"`
	}](r.Context(), h.s.Upstream, http.MethodPost, "/admin/audit-logs/clear", a.Tokens.Access, "", "", struct {
		Code string `json:"totp_code"`
	}{input.TOTP})
	return platform.Send(w, http.StatusOK, result, err)
}
