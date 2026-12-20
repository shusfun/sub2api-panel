package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
)

func (m *standaloneOfficialMock) serveUserKeysListLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	items := make([]map[string]any, 0)
	for _, k := range m.keys {
		if k.userID != userID {
			continue
		}
		if statusFilter != "" && k.status != statusFilter {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(k.name), search) {
			continue
		}
		items = append(items, standaloneKeyJSON(k))
	}
	officialSuccess(w, map[string]any{
		"items":     items,
		"total":     len(items),
		"page":      1,
		"page_size": 20,
		"pages":     1,
	})
}

func (m *standaloneOfficialMock) serveUserKeyCreateLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	var in struct {
		Name        string   `json:"name"`
		GroupID     int64    `json:"group_id"`
		CustomKey   string   `json:"custom_key"`
		IPWhitelist []string `json:"ip_whitelist"`
		IPBlacklist []string `json:"ip_blacklist"`
		Quota       float64  `json:"quota"`
		ExpiresDays int      `json:"expires_in_days"`
		Rate5h      float64  `json:"rate_limit_5h"`
		Rate1d      float64  `json:"rate_limit_1d"`
		Rate7d      float64  `json:"rate_limit_7d"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
		return
	}
	id := m.nextKeyID
	m.nextKeyID++
	if in.GroupID <= 0 {
		in.GroupID = 8
	}
	rawKey := strings.TrimSpace(in.CustomKey)
	if rawKey == "" {
		rawKey = fmt.Sprintf("sk-preview-%d-%s", id, platform.RandomHex(6))
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	var exp *string
	if in.ExpiresDays > 0 {
		v := time.Now().UTC().AddDate(0, 0, in.ExpiresDays).Format(time.RFC3339)
		exp = &v
	}
	k := &standaloneMockKey{
		id:          id,
		userID:      userID,
		key:         rawKey,
		name:        strings.TrimSpace(in.Name),
		groupID:     in.GroupID,
		status:      "active",
		ipWhitelist: nonNilStrings(in.IPWhitelist),
		ipBlacklist: nonNilStrings(in.IPBlacklist),
		quota:       in.Quota,
		rate5h:      in.Rate5h,
		rate1d:      in.Rate1d,
		rate7d:      in.Rate7d,
		expiresAt:   exp,
		createdAt:   nowStr,
		updatedAt:   nowStr,
	}
	m.keys[id] = k
	officialSuccess(w, standaloneKeyJSON(k))
}

func (m *standaloneOfficialMock) serveUserKeyByIDLocked(w http.ResponseWriter, r *http.Request, userID int64, rawID string) {
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid key id")
		return
	}
	k := m.keys[id]
	if k == nil || k.userID != userID {
		officialFail(w, http.StatusNotFound, "NOT_FOUND", "key not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		officialSuccess(w, standaloneKeyJSON(k))
	case http.MethodPut:
		var in struct {
			Name        *string  `json:"name"`
			GroupID     *int64   `json:"group_id"`
			Status      *string  `json:"status"`
			IPWhitelist []string `json:"ip_whitelist"`
			IPBlacklist []string `json:"ip_blacklist"`
			Quota       *float64 `json:"quota"`
			ExpiresAt   *string  `json:"expires_at"`
			ResetQuota  bool     `json:"reset_quota"`
			Rate5h      *float64 `json:"rate_limit_5h"`
			Rate1d      *float64 `json:"rate_limit_1d"`
			Rate7d      *float64 `json:"rate_limit_7d"`
			ResetRate   bool     `json:"reset_rate_limit_usage"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		if in.Name != nil {
			k.name = strings.TrimSpace(*in.Name)
		}
		if in.GroupID != nil && *in.GroupID > 0 {
			k.groupID = *in.GroupID
		}
		if in.Status != nil && (*in.Status == "active" || *in.Status == "inactive") {
			k.status = *in.Status
		}
		if in.IPWhitelist != nil {
			k.ipWhitelist = nonNilStrings(in.IPWhitelist)
		}
		if in.IPBlacklist != nil {
			k.ipBlacklist = nonNilStrings(in.IPBlacklist)
		}
		if in.Quota != nil {
			k.quota = *in.Quota
		}
		if in.ExpiresAt != nil {
			k.expiresAt = in.ExpiresAt
		}
		if in.ResetQuota {
			k.quotaUsed = 0
		}
		if in.Rate5h != nil {
			k.rate5h = *in.Rate5h
		}
		if in.Rate1d != nil {
			k.rate1d = *in.Rate1d
		}
		if in.Rate7d != nil {
			k.rate7d = *in.Rate7d
		}
		if in.ResetRate {
			k.usage5h, k.usage1d, k.usage7d = 0, 0, 0
		}
		k.updatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, standaloneKeyJSON(k))
	case http.MethodDelete:
		delete(m.keys, id)
		officialSuccess(w, map[string]any{"message": "密钥已删除"})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func parseUsageDateBound(raw string, endOfDay bool) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, true
	}
	if d, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			return d.UTC().Add(24*time.Hour - time.Nanosecond), true
		}
		return d.UTC(), true
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts.UTC(), true
	}
	return time.Time{}, false
}

func (m *standaloneOfficialMock) serveUserUsageListLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	q := r.URL.Query()
	startRaw := strings.TrimSpace(q.Get("start_date"))
	endRaw := strings.TrimSpace(q.Get("end_date"))
	startTime, ok := parseUsageDateBound(startRaw, false)
	if !ok {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid start_date")
		return
	}
	endTime, ok := parseUsageDateBound(endRaw, true)
	if !ok {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid end_date")
		return
	}
	var apiKeyFilter int64
	if raw := strings.TrimSpace(q.Get("api_key_id")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid api_key_id")
			return
		}
		apiKeyFilter = v
	}
	var groupFilter int64
	if raw := strings.TrimSpace(q.Get("group_id")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid group_id")
			return
		}
		groupFilter = v
	}
	modelFilter := strings.ToLower(strings.TrimSpace(q.Get("model")))

	now := time.Now().UTC()
	var dur int64 = 620
	var ttft int64 = 190
	allItems := []map[string]any{
		{
			"id":                    5001,
			"api_key_id":            int64(101),
			"request_id":            "req-preview-5001",
			"model":                 "gpt-5.4",
			"inbound_endpoint":      "/v1/responses",
			"group_id":              int64(8),
			"input_tokens":          3200,
			"output_tokens":         680,
			"cache_creation_tokens": 0,
			"cache_read_tokens":     1600,
			"input_cost":            0.016,
			"output_cost":           0.010,
			"cache_read_cost":       0.002,
			"total_cost":            0.028,
			"actual_cost":           0.028,
			"rate_multiplier":       1.0,
			"billing_type":          0,
			"request_type":          1,
			"stream":                true,
			"duration_ms":           &dur,
			"first_token_ms":        &ttft,
			"billing_mode":          "token",
			"created_at":            now.Add(-20 * time.Minute).Format(time.RFC3339),
			"api_key":               map[string]any{"id": 101, "name": "默认开发密钥", "key": standalonePreviewSampleKey},
			"group":                 standaloneGroupSummary(8),
		},
		{
			"id":                    5002,
			"api_key_id":            int64(101),
			"request_id":            "req-preview-5002",
			"model":                 "claude-sonnet-4-6",
			"inbound_endpoint":      "/v1/messages",
			"group_id":              int64(9),
			"input_tokens":          4800,
			"output_tokens":         1200,
			"cache_creation_tokens": 1000,
			"cache_read_tokens":     2200,
			"input_cost":            0.014,
			"output_cost":           0.018,
			"cache_creation_cost":   0.003,
			"cache_read_cost":       0.001,
			"total_cost":            0.036,
			"actual_cost":           0.009,
			"rate_multiplier":       0.25,
			"billing_type":          1,
			"request_type":          1,
			"stream":                true,
			"duration_ms":           &dur,
			"first_token_ms":        &ttft,
			"billing_mode":          "token",
			"created_at":            now.Add(-2 * time.Hour).Format(time.RFC3339),
			"api_key":               map[string]any{"id": 101, "name": "默认开发密钥", "key": standalonePreviewSampleKey},
			"group":                 standaloneGroupSummary(9),
		},
	}
	if userID == standalonePreviewAdminID {
		allItems[0]["api_key_id"] = int64(102)
		allItems[0]["api_key"] = map[string]any{"id": 102, "name": "站长巡检密钥", "key": "sk-preview-admin-ops-0002"}
	}
	items := make([]map[string]any, 0, len(allItems))
	for _, it := range allItems {
		if apiKeyFilter > 0 && it["api_key_id"].(int64) != apiKeyFilter {
			continue
		}
		if groupFilter > 0 && it["group_id"].(int64) != groupFilter {
			continue
		}
		if modelFilter != "" && !strings.Contains(strings.ToLower(it["model"].(string)), modelFilter) {
			continue
		}
		if startRaw != "" || endRaw != "" {
			created, err := time.Parse(time.RFC3339, it["created_at"].(string))
			if err != nil {
				continue
			}
			if startRaw != "" && created.Before(startTime) {
				continue
			}
			if endRaw != "" && created.After(endTime) {
				continue
			}
		}
		items = append(items, it)
	}
	officialSuccess(w, map[string]any{
		"items":     items,
		"total":     len(items),
		"page":      1,
		"page_size": 20,
		"pages":     1,
	})
}

func (m *standaloneOfficialMock) serveUserUsageTrendLocked(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	gran := strings.TrimSpace(r.URL.Query().Get("granularity"))
	if gran == "" {
		gran = "day"
	}
	points := make([]map[string]any, 0, 7)
	for i := 6; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		reqs := int64(4 + i)
		inTok := reqs * 2400
		outTok := reqs * 720
		ccTok := reqs * 300
		crTok := reqs * 900
		cost := float64(reqs) * 0.14
		points = append(points, map[string]any{
			"date":                  day,
			"requests":              reqs,
			"input_tokens":          inTok,
			"output_tokens":         outTok,
			"cache_creation_tokens": ccTok,
			"cache_read_tokens":     crTok,
			"total_tokens":          inTok + outTok + ccTok + crTok,
			"cost":                  cost,
			"actual_cost":           cost * 0.85,
		})
	}
	officialSuccess(w, map[string]any{
		"trend":       points,
		"start_date":  now.AddDate(0, 0, -6).Format("2006-01-02"),
		"end_date":    now.Format("2006-01-02"),
		"granularity": gran,
	})
}

func (m *standaloneOfficialMock) serveUserRedeemLocked(w http.ResponseWriter, r *http.Request, u *standaloneMockUser) {
	var in struct {
		Code string `json:"code"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if code != standalonePreviewRedeemBalance {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid redeem code")
		return
	}
	if m.usedCodes[code] {
		officialFail(w, http.StatusConflict, "CONFLICT", "redeem code already used")
		return
	}
	m.usedCodes[code] = true
	u.balance += 10.0
	u.totalRecharged += 10.0
	nowStr := time.Now().UTC().Format(time.RFC3339)
	rec := standaloneMockRedeem{
		id:        m.nextRedeemID,
		userID:    u.id,
		code:      code,
		kind:      "balance",
		value:     10.0,
		status:    "used",
		usedAt:    &nowStr,
		createdAt: nowStr,
		notes:     "预览余额码兑换",
	}
	m.nextRedeemID++
	m.redeems = append([]standaloneMockRedeem{rec}, m.redeems...)
	officialSuccess(w, map[string]any{
		"id":         rec.id,
		"code":       rec.code,
		"type":       rec.kind,
		"value":      rec.value,
		"status":     rec.status,
		"used_at":    rec.usedAt,
		"created_at": rec.createdAt,
		"notes":      rec.notes,
	})
}

func (m *standaloneOfficialMock) serveUserRedeemHistoryLocked(w http.ResponseWriter, userID int64) {
	rows := make([]map[string]any, 0)
	for _, rec := range m.redeems {
		if rec.userID != userID {
			continue
		}
		rows = append(rows, map[string]any{
			"id":            rec.id,
			"code":          rec.code,
			"type":          rec.kind,
			"value":         rec.value,
			"status":        rec.status,
			"used_at":       rec.usedAt,
			"created_at":    rec.createdAt,
			"expires_at":    rec.expiresAt,
			"group_id":      rec.groupID,
			"validity_days": rec.validityDays,
			"notes":         rec.notes,
		})
	}
	officialSuccess(w, rows)
}

func (m *standaloneOfficialMock) serveUserAnnouncementsLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	unreadOnly := r.URL.Query().Get("unread_only") == "true"
	readMap := m.readByUser[userID]
	rows := make([]map[string]any, 0, len(m.announcements))
	for _, a := range m.announcements {
		var readAt *string
		if ts, ok := readMap[a.id]; ok {
			v := ts
			readAt = &v
		}
		if unreadOnly && readAt != nil {
			continue
		}
		rows = append(rows, map[string]any{
			"id":          a.id,
			"title":       a.title,
			"content":     a.content,
			"notify_mode": a.notifyMode,
			"read_at":     readAt,
			"created_at":  a.createdAt,
			"updated_at":  a.updatedAt,
		})
	}
	officialSuccess(w, rows)
}

func (m *standaloneOfficialMock) servePublicKeyUsage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if !ok || key == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if key == "preview-key-usage" {
		platform.WriteJSON(w, http.StatusOK, map[string]any{
			"mode":      "unrestricted",
			"isValid":   true,
			"status":    "active",
			"planName":  "钱包余额",
			"balance":   24.5,
			"remaining": -1,
			"usage": map[string]any{
				"today": map[string]any{"requests": 4, "input_tokens": 3200, "output_tokens": 640, "total_tokens": 3840, "actual_cost": 0.12},
				"total": map[string]any{"requests": 28, "input_tokens": 24000, "output_tokens": 5200, "total_tokens": 29200, "actual_cost": 1.48},
			},
			"daily_usage": []map[string]any{
				{"date": time.Now().UTC().Format("2006-01-02"), "requests": 4, "total_tokens": 3840, "actual_cost": 0.12},
			},
			"model_stats": []map[string]any{
				{"model": "gpt-5.4", "requests": 18, "total_tokens": 19200, "actual_cost": 0.96},
				{"model": "claude-sonnet-4-6", "requests": 10, "total_tokens": 10000, "actual_cost": 0.52},
			},
		})
		return
	}

	m.mu.Lock()
	var matched *standaloneMockKey
	for _, k := range m.keys {
		if k.key == key {
			matched = k
			break
		}
	}
	m.mu.Unlock()
	if matched == nil {
		platform.WriteJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": "invalid_api_key"}})
		return
	}
	rem := max(0.0, matched.quota-matched.quotaUsed)
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"mode":     "quota_limited",
		"isValid":  matched.status == "active",
		"status":   matched.status,
		"planName": "预览配额计划",
		"quota":    map[string]any{"limit": matched.quota, "used": matched.quotaUsed, "remaining": rem},
		"rate_limits": []map[string]any{
			{"window": "5h", "limit": matched.rate5h, "used": matched.usage5h, "remaining": max(0.0, matched.rate5h-matched.usage5h)},
			{"window": "1d", "limit": matched.rate1d, "used": matched.usage1d, "remaining": max(0.0, matched.rate1d-matched.usage1d)},
		},
		"usage": map[string]any{
			"today": map[string]any{"requests": 6, "input_tokens": 6400, "output_tokens": 1200, "total_tokens": 7600, "actual_cost": 0.34},
			"total": map[string]any{"requests": 42, "input_tokens": 48000, "output_tokens": 9600, "total_tokens": 57600, "actual_cost": matched.quotaUsed},
		},
		"daily_usage": []map[string]any{
			{"date": time.Now().UTC().Format("2006-01-02"), "requests": 6, "total_tokens": 7600, "actual_cost": 0.34},
		},
		"model_stats": []map[string]any{
			{"model": "gpt-5.4", "requests": 24, "total_tokens": 34000, "actual_cost": matched.quotaUsed * 0.6},
			{"model": "claude-sonnet-4-6", "requests": 18, "total_tokens": 23600, "actual_cost": matched.quotaUsed * 0.4},
		},
	})
}
