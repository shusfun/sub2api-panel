package billing

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const paymentDashboardPendingWait = 3 * time.Second

// PaymentDailyStatView is a daily credited-amount series row served from center payment_days.
type PaymentDailyStatView struct {
	Date               string `json:"date"`
	AmountMicros       int64  `json:"amount_micros"`
	BonusAmountMicros  int64  `json:"bonus_amount_micros"`
	PayAmountMicros    int64  `json:"pay_amount_micros"`
	RefundAmountMicros int64  `json:"refund_amount_micros"`
	Count              int64  `json:"count"`
}

// PaymentMethodStatView aggregates daily credited/bonus/paid totals by payment method.
type PaymentMethodStatView struct {
	Type              string `json:"type"`
	AmountMicros      int64  `json:"amount_micros"`
	BonusAmountMicros int64  `json:"bonus_amount_micros"`
	PayAmountMicros   int64  `json:"pay_amount_micros"`
	Count             int64  `json:"count"`
}

// PaymentTopUserStatView ranks top users by credited order amount across the selected scope.
type PaymentTopUserStatView struct {
	SiteKey      string `json:"site_key"`
	UserID       int64  `json:"user_id"`
	Email        string `json:"email"`
	AmountMicros int64  `json:"amount_micros"`
	Count        int64  `json:"count"`
}

// PaymentDashboardView is the allowlisted response for GET /api/admin/payment/dashboard.
// Monetary fields are nil when no center payment_days rows exist for the selected scope/window.
type PaymentDashboardView struct {
	TodayAmountMicros  *int64                   `json:"today_amount_micros"`
	TotalAmountMicros  *int64                   `json:"total_amount_micros"`
	BonusAmountMicros  *int64                   `json:"bonus_amount_micros"`
	PayAmountMicros    *int64                   `json:"pay_amount_micros"`
	RefundAmountMicros *int64                   `json:"refund_amount_micros"`
	AvgAmountMicros    *int64                   `json:"avg_amount_micros"`
	TodayCount         int64                    `json:"today_count"`
	TotalCount         int64                    `json:"total_count"`
	PendingOrders      *int                     `json:"pending_orders"`
	DailySeries        []PaymentDailyStatView   `json:"daily_series"`
	PaymentMethods     []PaymentMethodStatView  `json:"payment_methods"`
	TopUsers           []PaymentTopUserStatView `json:"top_users"`
}

func (h *handler) adminPaymentDashboard(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	days := 30
	if rawDays := strings.TrimSpace(r.URL.Query().Get("days")); rawDays != "" {
		d, pErr := strconv.Atoi(rawDays)
		if pErr != nil || d < 1 || d > 365 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		days = d
	}
	filterTag := strings.TrimSpace(r.URL.Query().Get("tag"))
	if len(filterTag) > 64 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}

	allSites, allowedIDs, err := h.resolveOptionalSites(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	ctx := r.Context()

	sq := db.Site.Query()
	if !allSites {
		sq = sq.Where(site.IDIn(toInts(allowedIDs)...))
	}
	siteRows, err := sq.All(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	siteIDs := make([]int64, 0, len(siteRows))
	siteKeyByID := make(map[int64]string, len(siteRows))
	for _, sr := range siteRows {
		if filterTag != "" && !slices.Contains(sr.Tags, filterTag) {
			continue
		}
		sid := int64(sr.ID)
		siteIDs = append(siteIDs, sid)
		siteKeyByID[sid] = sr.SiteKey
	}

	out := PaymentDashboardView{
		DailySeries:    []PaymentDailyStatView{},
		PaymentMethods: []PaymentMethodStatView{},
		TopUsers:       []PaymentTopUserStatView{},
	}

	// Fetch live pending order count only when scoped to a single site and Gate is reachable.
	if len(siteIDs) == 1 && h.s != nil && h.s.GateHub != nil {
		pCtx, cancel := context.WithTimeout(ctx, paymentDashboardPendingWait)
		pending, pErr := siteQueryAs[sitecall.PaymentDashboardPendingView](pCtx, h.s, siteIDs[0], "payment.dashboard", nil, nil)
		cancel()
		if pErr == nil {
			v := pending.PendingOrders
			out.PendingOrders = &v
		}
	}

	if len(siteIDs) == 0 {
		return platform.Send(w, http.StatusOK, out, nil)
	}

	var loc *time.Location
	if h.s != nil {
		loc = h.s.UsageZone()
	} else {
		loc, _ = core.LoadUsageLocation("")
	}
	now := time.Now().In(loc)
	today := now.Format("2006-01-02")
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1)).Format("2006-01-02")

	rows, err := db.PaymentDay.Query().
		Where(
			paymentday.SiteIDIn(siteIDs...),
			paymentday.DayGTE(startDay),
			paymentday.DayLTE(today),
		).
		All(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if len(rows) == 0 {
		return platform.Send(w, http.StatusOK, out, nil)
	}

	var totalAmt, totalBonus, totalPay, totalRefund, totalCount int64
	var todayAmt, todayCount int64
	dailyMap := make(map[string]*PaymentDailyStatView)
	methodMap := make(map[string]*PaymentMethodStatView)
	type userKey struct {
		siteID int64
		userID int64
	}
	userMap := make(map[userKey]*PaymentTopUserStatView)

	for _, row := range rows {
		totalAmt += row.AmountMicros
		totalBonus += row.BonusAmountMicros
		totalPay += row.PayAmountMicros
		totalRefund += row.RefundAmountMicros
		totalCount += row.OrderCount
		if row.Day == today {
			todayAmt += row.AmountMicros
			todayCount += row.OrderCount
		}
		ds, ok := dailyMap[row.Day]
		if !ok {
			ds = &PaymentDailyStatView{Date: row.Day}
			dailyMap[row.Day] = ds
		}
		ds.AmountMicros += row.AmountMicros
		ds.BonusAmountMicros += row.BonusAmountMicros
		ds.PayAmountMicros += row.PayAmountMicros
		ds.RefundAmountMicros += row.RefundAmountMicros
		ds.Count += row.OrderCount

		for _, m := range row.PaymentMethods {
			mType := strings.TrimSpace(strings.ToLower(m.Type))
			if mType == "" {
				mType = "unknown"
			}
			ms, ok := methodMap[mType]
			if !ok {
				ms = &PaymentMethodStatView{Type: mType}
				methodMap[mType] = ms
			}
			ms.AmountMicros += m.AmountMicros
			ms.BonusAmountMicros += m.BonusAmountMicros
			ms.PayAmountMicros += m.PayAmountMicros
			ms.Count += m.Count
		}

		for _, u := range row.TopUsers {
			if u.UserID <= 0 {
				continue
			}
			uk := userKey{siteID: row.SiteID, userID: u.UserID}
			us, ok := userMap[uk]
			if !ok {
				us = &PaymentTopUserStatView{
					SiteKey: siteKeyByID[row.SiteID],
					UserID:  u.UserID,
				}
				userMap[uk] = us
			}
			us.AmountMicros += u.AmountMicros
			us.Count += u.Count
		}
	}

	out.TodayAmountMicros = &todayAmt
	out.TotalAmountMicros = &totalAmt
	out.BonusAmountMicros = &totalBonus
	out.PayAmountMicros = &totalPay
	out.RefundAmountMicros = &totalRefund
	out.TodayCount = todayCount
	out.TotalCount = totalCount
	if totalCount > 0 {
		avg := totalAmt / totalCount
		out.AvgAmountMicros = &avg
	}

	for _, ds := range dailyMap {
		out.DailySeries = append(out.DailySeries, *ds)
	}
	sort.Slice(out.DailySeries, func(i, j int) bool {
		return out.DailySeries[i].Date < out.DailySeries[j].Date
	})

	for _, ms := range methodMap {
		out.PaymentMethods = append(out.PaymentMethods, *ms)
	}
	sort.Slice(out.PaymentMethods, func(i, j int) bool {
		if out.PaymentMethods[i].AmountMicros != out.PaymentMethods[j].AmountMicros {
			return out.PaymentMethods[i].AmountMicros > out.PaymentMethods[j].AmountMicros
		}
		return out.PaymentMethods[i].Type < out.PaymentMethods[j].Type
	})

	type rankedUser struct {
		key  userKey
		view PaymentTopUserStatView
	}
	ranked := make([]rankedUser, 0, len(userMap))
	for k, v := range userMap {
		ranked = append(ranked, rankedUser{key: k, view: *v})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].view.AmountMicros != ranked[j].view.AmountMicros {
			return ranked[i].view.AmountMicros > ranked[j].view.AmountMicros
		}
		if ranked[i].key.siteID != ranked[j].key.siteID {
			return ranked[i].key.siteID < ranked[j].key.siteID
		}
		return ranked[i].key.userID < ranked[j].key.userID
	})
	if len(ranked) > fleetproto.PaymentTopUsersLimit {
		ranked = ranked[:fleetproto.PaymentTopUsersLimit]
	}

	emailByKey := make(map[userKey]string, len(ranked))
	if len(ranked) > 0 {
		wantedUsers := make(map[int64][]int64)
		for _, r := range ranked {
			wantedUsers[r.key.siteID] = append(wantedUsers[r.key.siteID], r.key.userID)
		}
		for sid, uids := range wantedUsers {
			// catalog:history
			uRows, uErr := db.SiteUser.Query().
				Where(siteuser.SiteIDEQ(sid), siteuser.UserIDIn(uids...)).
				Select(siteuser.FieldUserID, siteuser.FieldEmail, siteuser.FieldUsername, siteuser.FieldDeleted).
				All(ctx)
			if uErr != nil && !ent.IsNotFound(uErr) {
				continue
			}
			for _, u := range uRows {
				label := strings.TrimSpace(u.Email)
				if u.Deleted {
					if label == "" {
						label = strings.TrimSpace(u.Username)
					}
					if label == "" {
						label = "未知用户（已删除）"
					} else {
						label += "（已删除）"
					}
				}
				emailByKey[userKey{siteID: sid, userID: u.UserID}] = label
			}
		}
	}
	for _, r := range ranked {
		v := r.view
		v.Email = emailByKey[r.key]
		out.TopUsers = append(out.TopUsers, v)
	}

	return platform.Send(w, http.StatusOK, out, nil)
}

func toInts(ids []int64) []int {
	out := make([]int, len(ids))
	for i, id := range ids {
		out[i] = int(id)
	}
	return out
}
