package system

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"sub2api-panel/ent/siteuser"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type announcementSummary = sitecall.AnnouncementSummaryView
type announcementTargeting = sitecall.AnnouncementTargetingView
type announcementDetail = sitecall.AnnouncementDetailView
type announcementReadStatus = sitecall.AnnouncementReadStatusView
type promoListRow = sitecall.PromoListRowView
type promoUsage = sitecall.PromoUsageRowView

type announcementInput struct {
	Title      string                `json:"title"`
	Content    string                `json:"content"`
	Status     string                `json:"status"`
	NotifyMode string                `json:"notify_mode"`
	Targeting  announcementTargeting `json:"targeting"`
	StartsAt   int64                 `json:"starts_at"`
	EndsAt     int64                 `json:"ends_at"`
}

type promoInput struct {
	Code              *string `json:"code,omitempty"`
	BonusAmountMicros *int64  `json:"bonus_amount_micros,omitempty"`
	MaxUses           *int    `json:"max_uses,omitempty"`
	Status            string  `json:"status,omitempty"`
	ExpiresAt         *int64  `json:"expires_at,omitempty"`
	Notes             *string `json:"notes,omitempty"`
}

func MaskRedeemCode(raw string) string {
	runes := []rune(strings.TrimSpace(raw))
	if len(runes) > 8 {
		return "••••••••" + string(runes[len(runes)-4:])
	}
	return "••••••••"
}

func (h *handler) siteContentRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/announcements", false, h.adminAnnouncements)
	h.s.Route(mux, "POST /api/admin/announcements", false, h.changeAnnouncement)
	h.s.Route(mux, "GET /api/admin/announcements/{id}", false, h.changeAnnouncement)
	h.s.Route(mux, "PUT /api/admin/announcements/{id}", false, h.changeAnnouncement)
	h.s.Route(mux, "DELETE /api/admin/announcements/{id}", false, h.changeAnnouncement)
	h.s.Route(mux, "GET /api/admin/announcements/{id}/read-status", false, h.announcementReadStatuses)
	h.s.Route(mux, "GET /api/admin/promo-codes", false, h.adminPromoCodes)
	h.s.Route(mux, "POST /api/admin/promo-codes", false, h.changePromoCode)
	h.s.Route(mux, "PUT /api/admin/promo-codes/{id}", false, h.changePromoCode)
	h.s.Route(mux, "DELETE /api/admin/promo-codes/{id}", false, h.changePromoCode)
	h.s.Route(mux, "GET /api/admin/promo-codes/{id}/usages", false, h.promoUsageRows)
}

func toPageResult[T any](p sitecall.OfficialPageView[T], page int, validate func(T) (T, error)) (platform.PageResult[T], error) {
	items := make([]T, 0, len(p.Items))
	for _, raw := range p.Items {
		item, err := validate(raw)
		if err != nil {
			return platform.PageResult[T]{}, err
		}
		items = append(items, item)
	}
	pages := 0
	if p.Pages != nil {
		pages = *p.Pages
	} else if p.Total != nil && platform.PageSize > 0 {
		pages = int((*p.Total + int64(platform.PageSize) - 1) / int64(platform.PageSize))
	}
	more := page < pages
	return platform.PageResult[T]{Items: items, More: more, Pages: pages, Total: p.Total}, nil
}

func (h *handler) adminAnnouncements(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "status", "search")
	if err != nil {
		return err
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	raw, err := siteQueryAs[sitecall.OfficialPageView[announcementSummary]](h.s, r.Context(), siteID, "system.announcements.list", nil, query)
	if err != nil {
		return err
	}
	rows, err := toPageResult(raw, page, func(row announcementSummary) (announcementSummary, error) {
		return row, platform.RequiredID(row.ID)
	})
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) changeAnnouncement(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		row, err := siteQueryAs[announcementDetail](h.s, r.Context(), siteID, "system.announcements.get", map[string]string{"id": strconv.FormatInt(id, 10)}, nil)
		if err != nil {
			return err
		}
		return platform.Send(w, http.StatusOK, row, platform.RequiredID(row.ID))
	}
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	var pathParams map[string]string
	if r.Method != http.MethodPost {
		id, pErr := platform.PathID(r, "id")
		if pErr != nil {
			return pErr
		}
		pathParams = map[string]string{"id": strconv.FormatInt(id, 10)}
	}
	var payload any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		input, dErr := platform.DecodeBody[announcementInput](r)
		if dErr != nil {
			return dErr
		}
		input.Title = strings.TrimSpace(input.Title)
		if input.Title == "" || strings.TrimSpace(input.Content) == "" || input.StartsAt < 0 || input.EndsAt < 0 ||
			(input.StartsAt > 0 && input.EndsAt > 0 && input.EndsAt <= input.StartsAt) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		payload = input
	}
	endpoint := "system.announcements.delete"
	switch r.Method {
	case http.MethodPost:
		endpoint = "system.announcements.create"
	case http.MethodPut:
		endpoint = "system.announcements.update"
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, endpoint, pathParams, nil, payload, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) announcementReadStatuses(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "search")
	if err != nil {
		return err
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	raw, err := siteQueryAs[sitecall.OfficialPageView[announcementReadStatus]](h.s, r.Context(), siteID, "system.announcements.read_status", map[string]string{"id": strconv.FormatInt(id, 10)}, query)
	if err != nil {
		return err
	}
	rows, err := toPageResult(raw, page, func(row announcementReadStatus) (announcementReadStatus, error) {
		return row, platform.RequiredID(row.UserID)
	})
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) adminPromoCodes(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "status", "search")
	if err != nil {
		return err
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	raw, err := siteQueryAs[sitecall.OfficialPageView[promoListRow]](h.s, r.Context(), siteID, "system.promo_codes.list", nil, query)
	if err != nil {
		return err
	}
	rows, err := toPageResult(raw, page, func(row promoListRow) (promoListRow, error) {
		row.Code = MaskRedeemCode(row.Code)
		return row, platform.RequiredID(row.ID)
	})
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) changePromoCode(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	var pathParams map[string]string
	if r.Method != http.MethodPost {
		id, pErr := platform.PathID(r, "id")
		if pErr != nil {
			return pErr
		}
		pathParams = map[string]string{"id": strconv.FormatInt(id, 10)}
	}
	var payload any
	if r.Method != http.MethodDelete {
		input, dErr := platform.DecodeBody[promoInput](r)
		if dErr != nil {
			return dErr
		}
		if (r.Method == http.MethodPost && (input.BonusAmountMicros == nil || *input.BonusAmountMicros <= 0 || input.Status != "")) ||
			(input.Code != nil && (strings.Contains(*input.Code, "••") || strings.Contains(*input.Code, "***"))) ||
			(input.BonusAmountMicros != nil && *input.BonusAmountMicros < 0) || (input.MaxUses != nil && *input.MaxUses < 0) ||
			(input.ExpiresAt != nil && *input.ExpiresAt < 0) || (input.Status != "" && input.Status != "active" && input.Status != "disabled") {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		payload = input
	}
	if r.Method == http.MethodPost {
		created, mErr := siteMutateAs[sitecall.PromoCreatedView](h.s, r.Context(), siteID, "system.promo_codes.create", nil, nil, payload, "")
		if mErr != nil {
			return mErr
		}
		if created.Code == "" || created.ID < 1 {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		w.Header().Set("Cache-Control", "no-store")
		return platform.Send(w, http.StatusOK, struct {
			Code string `json:"code"`
		}{created.Code}, nil)
	}
	endpoint := "system.promo_codes.delete"
	if r.Method == http.MethodPut {
		endpoint = "system.promo_codes.update"
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, endpoint, pathParams, nil, payload, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) promoUsageRows(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r)
	if err != nil {
		return err
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	raw, err := siteQueryAs[sitecall.OfficialPageView[promoUsage]](h.s, r.Context(), siteID, "system.promo_codes.usages", map[string]string{"id": strconv.FormatInt(id, 10)}, query)
	if err != nil {
		return err
	}
	rows, err := toPageResult(raw, page, func(row promoUsage) (promoUsage, error) {
		return row, platform.RequiredID(row.ID)
	})
	if err == nil && len(rows.Items) > 0 {
		var missing []int64
		for _, item := range rows.Items {
			if item.UserEmail == "" && item.UserID > 0 {
				missing = append(missing, item.UserID)
			}
		}
		if len(missing) > 0 {
			labels := h.resolveSiteUserLabels(r.Context(), siteID, missing)
			for i := range rows.Items {
				if rows.Items[i].UserEmail == "" {
					rows.Items[i].UserEmail = labels[rows.Items[i].UserID]
				}
			}
		}
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) resolveSiteUserLabels(ctx context.Context, siteID int64, userIDs []int64) map[int64]string {
	out := make(map[int64]string, len(userIDs))
	if h.s.Database == nil || siteID <= 0 || len(userIDs) == 0 {
		return out
	}
	// catalog:history
	rows, err := h.s.Database.SiteUser.Query().
		Where(siteuser.SiteIDEQ(siteID), siteuser.UserIDIn(userIDs...)).
		Select(siteuser.FieldUserID, siteuser.FieldEmail, siteuser.FieldUsername).
		All(ctx)
	if err != nil {
		return out
	}
	for _, u := range rows {
		label := strings.TrimSpace(u.Email)
		if label == "" {
			label = strings.TrimSpace(u.Username)
		}
		if label != "" {
			out[u.UserID] = label
		}
	}
	return out
}
