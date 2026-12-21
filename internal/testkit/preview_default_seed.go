package testkit

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/server/observe"
	"sub2api-panel/internal/server/system"
)

func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }

func defaultPreviewCatalog() *previewCatalog {
	return &previewCatalog{
		Users: []previewCatalogEntry{
			{Email: "admin@example.test", Status: "active"},
			{Email: "user@example.test", Status: "active"},
			{Email: "other@example.test", Status: "active"},
			{Email: "sample03@example.test", Status: "active"},
		},
		Groups: []previewCatalogEntry{
			{Name: "Example", Platform: "openai", Type: "standard", Status: "active", Rate: floatPtr(1.0)},
			{Name: "Anthropic 编码直连池", Platform: "anthropic", Type: "standard", Status: "active", Rate: floatPtr(0.25)},
			{Name: "Gemini 轻量弹性组", Platform: "gemini", Type: "standard", Status: "active", Rate: floatPtr(0.12)},
			{Name: "DeepSeek 专属私密组", Platform: "deepseek", Type: "standard", Status: "active", Rate: floatPtr(0.20), Private: true},
			{Name: "Pro-Composite", Platform: "composite", Type: "subscription", Status: "active", Rate: floatPtr(0.80)},
		},
		Accounts: []previewCatalogEntry{
			{Name: "Demo upstream", Platform: "openai", Type: "oauth", Status: "active", Rate: floatPtr(1.0), Priority: int64Ptr(10), Notes: "主力 OAuth 号池（未接账本）"},
			{Name: "Anthropic 折扣池 01", Platform: "anthropic", Type: "apikey", Status: "active", Rate: floatPtr(0.06), Priority: int64Ptr(20), Notes: "0.06x 低倍率直连（已接账本）"},
			{Name: "Gemini 限流观测池", Platform: "gemini", Type: "apikey", Status: "active", Rate: floatPtr(0.049), Priority: int64Ptr(30), RateLimited: true, Notes: "0.049x 渠道（触发 429 限流中）"},
			{Name: "DeepSeek 异常备援池", Platform: "deepseek", Type: "apikey", Status: "error", Rate: floatPtr(1.0), Priority: int64Ptr(40), ErrorMessage: "upstream 401 unauthorized: api_key expired", Notes: "1.0x 备援（异常态 + 低余额告警）"},
		},
		Keys: []previewCatalogEntry{
			{Status: "active"},
			{Status: "active"},
		},
		Codes: []previewCatalogEntry{
			{Type: "balance", Status: "unused", Value: floatPtr(25)},
			{Type: "balance", Status: "used", Value: floatPtr(20)},
			{Type: "subscription", Status: "unused", Value: floatPtr(30)},
			{Type: "balance", Status: "expired", Value: floatPtr(10)},
		},
		Announcements: []previewCatalogEntry{
			{Name: "多节点号池与账本对账上线通知", Type: "silent", Status: "active", Notes: "已接入账本流水对比与巡检降智识别能力。"},
			{Name: "Pro-Composite 复合路由配额调整", Type: "silent", Status: "active", Notes: "复合分组现已支持多模型智能回退与实时监控。"},
			{Name: "历史维护公告归档", Type: "silent", Status: "archived", Notes: "上周网关平滑升级已完成，全部通道恢复正常。"},
		},
		Subscriptions: []previewCatalogEntry{
			{Status: "active"},
			{Status: "active"},
			{Status: "expired"},
		},
	}
}

func (f *fixture) applyDefaultPreviewSeed(seedUsage bool) {
	f.previewMu.Lock()
	defer f.previewMu.Unlock()

	f.preview = defaultPreviewCatalog()
	f.previewCustomCatalog = false
	f.previewUserGroups[2] = []int64{11}
	f.previewUserGroups[4] = []int64{11}
	f.previewBindings = map[int64]int64{1001: 8, 1002: 9, 1003: 8, 1004: 9, 1005: 10, 1006: 12}

	now := time.Now()
	f.previewNoticeRead = map[int64]map[int64]time.Time{1: {2: now.Add(-2 * time.Hour)}}
	f.previewNotices = nil
	for i, entry := range f.preview.Announcements {
		f.previewContentID++
		f.previewNotices = append(f.previewNotices, map[string]any{
			"id": f.previewContentID, "title": entry.Name, "status": entry.Status,
			"content": entry.Notes, "notify_mode": "silent", "targeting": struct{}{},
			"created_at": now.Add(-time.Duration(i+1) * 24 * time.Hour),
		})
	}
	f.previewContentID++
	promo1ID := f.previewContentID
	f.previewContentID++
	promo2ID := f.previewContentID
	f.previewPromos = []map[string]any{
		{"id": promo1ID, "code": "WELCOME2026", "bonus_amount": 5.0, "max_uses": 100, "used_count": 1, "status": "active", "notes": "新客首充体验金", "created_at": now.Add(-72 * time.Hour)},
		{"id": promo2ID, "code": "SPRING50", "bonus_amount": 15.0, "max_uses": 20, "used_count": 0, "status": "disabled", "notes": "停用示例活动码", "created_at": now.Add(-120 * time.Hour)},
	}

	paidAt := now.Add(-4 * time.Hour)
	f.previewOrders = 103
	f.previewPayment[2] = mockPaymentOrder{ID: 101, Amount: 19.9, BonusAmount: 2.0, Paid: 17.9, Currency: "CNY", Method: "alipay", Type: "subscription", Status: "PAID", CreatedAt: now.Add(-5 * time.Hour), ExpiresAt: now.Add(-4*time.Hour - 45*time.Minute), PaidAt: &paidAt}
	f.previewPayment[3] = mockPaymentOrder{ID: 102, Amount: 50.0, Paid: 50.0, Currency: "CNY", Method: "wxpay", Type: "balance", Status: "PENDING", CreatedAt: now.Add(-10 * time.Minute), ExpiresAt: now.Add(20 * time.Minute)}
	f.previewPayment[4] = mockPaymentOrder{ID: 103, Amount: 30.0, Paid: 30.0, Currency: "CNY", Method: "alipay", Type: "balance", Status: "FAILED", CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-105 * time.Minute)}

	f.previewBackupSeq = 2
	f.previewBackups = []system.BackupRow{
		{ID: "a1b20002", Status: "completed", File: "sub2api-backup-daily-02.tar.gz.enc", Size: 52428800, Started: now.Add(-12 * time.Hour).UTC().Format(time.RFC3339), Expires: now.AddDate(0, 0, 14).UTC().Format(time.RFC3339), Progress: "100%"},
		{ID: "a1b20001", Status: "completed", File: "sub2api-backup-daily-01.tar.gz.enc", Size: 48234496, Started: now.Add(-36 * time.Hour).UTC().Format(time.RFC3339), Expires: now.AddDate(0, 0, 13).UTC().Format(time.RFC3339), Progress: "100%"},
	}

	lat1, lat2 := 310, 420
	acc5, acc6 := int64(5), int64(6)
	f.previewRuleID = 2
	f.previewRules = map[int64]mockChannelRule{
		1: {ID: 1, Name: "OpenAI 主力可用性探针", Provider: "openai", GroupName: "Example", PrimaryModel: "gpt-5.4", Status: "healthy", Latency: &lat1, Uptime: 99.8, APIMode: "responses", Endpoint: "https://api.openai.com/v1", Key: "***", Models: []string{"gpt-5.2"}, Enabled: true, Interval: 60, Jitter: 5, Check: "probe", Account: &acc5},
		2: {ID: 2, Name: "Anthropic 折扣池巡检", Provider: "anthropic", GroupName: "Anthropic 编码直连池", PrimaryModel: "claude-sonnet-4-6", Status: "healthy", Latency: &lat2, Uptime: 99.4, APIMode: "messages", Endpoint: "https://api.anthropic.com/v1", Key: "***", Models: []string{"claude-opus-4-6"}, Enabled: true, Interval: 120, Jitter: 10, Check: "quota_probe", Account: &acc6},
	}

	u3, u2 := int64(3), int64(2)
	f.previewRiskLogs = []system.RiskLogRow{
		{ID: 1, UserID: &u3, Email: "other@example.test", RequestID: "req-risk-001", Model: "gpt-5.4", Group: "Example", Action: "ban", Flagged: true, Category: "abuse", Score: 0.92, Banned: true, UserState: "disabled", Created: now.Add(-25 * time.Minute)},
		{ID: 2, UserID: &u2, Email: "user@example.test", RequestID: "req-risk-002", Model: "claude-sonnet-4-6", Group: "Anthropic 编码直连池", Action: "allow", Flagged: false, Category: "", Score: 0.04, Banned: false, UserState: "active", Created: now.Add(-90 * time.Minute)},
	}

	f.previewRoutes = f.previewUsageRoutes()
	if seedUsage {
		f.seedDefaultPreviewUsage()
	}
}

func (f *fixture) seedDefaultPreviewUsage() {
	zone, _ := coreLocation()
	now := time.Now().In(zone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)

	f.previewKeys = map[int64][]map[string]any{
		1: {
			{"id": int64(1001), "user_id": int64(1), "name": "管理端自用 Key", "status": "active", "key": "sk-preview-only-000000001001", "group_id": int64(8), "quota": 100.0, "quota_used": 14.2, "last_used_ip": "203.0.113.57"},
			{"id": int64(1002), "user_id": int64(1), "name": "巡检压测 Key", "status": "active", "key": "sk-preview-only-000000001002", "group_id": int64(9), "quota": 50.0, "quota_used": 4.8, "last_used_ip": "2001:db8:1:2:3:4:5:6"},
		},
		2: {
			{"id": int64(1003), "user_id": int64(2), "name": "Demo 客户端", "status": "active", "key": "sk-preview-only-000000001003", "group_id": int64(8), "quota": 80.0, "quota_used": 21.6, "last_used_ip": "203.0.113.57"},
			{"id": int64(1004), "user_id": int64(2), "name": "Claude Code 专线", "status": "active", "key": "sk-preview-only-000000001004", "group_id": int64(9), "quota": 120.0, "quota_used": 32.4, "last_used_ip": "2001:db8:1:2:3:4:5:6"},
		},
		3: {
			{"id": int64(1005), "user_id": int64(3), "name": "外部调用 Key", "status": "active", "key": "sk-preview-only-000000001005", "group_id": int64(10), "quota": 40.0, "quota_used": 7.5},
		},
		4: {
			{"id": int64(1006), "user_id": int64(4), "name": "企业接入 Key", "status": "active", "key": "sk-preview-only-000000001006", "group_id": int64(12), "quota": 200.0, "quota_used": 45.1},
		},
	}

	samples := []struct {
		user, key   int64
		model       string
		daysAgo     int
		hourOffset  int
		in, out     int64
		read, write int64
		cost        float64
	}{
		{1, 1001, "gpt-5.4", 0, 9, 4200, 680, 1800, 240, 0.34},
		{1, 1002, "claude-sonnet-4-6", 0, 10, 5100, 820, 2400, 310, 0.41},
		{1, 1001, "gemini-2.5-pro", 1, 14, 3800, 540, 1200, 180, 0.22},
		{2, 1003, "gpt-5.2", 0, 8, 6400, 910, 2900, 420, 0.52},
		{2, 1004, "claude-opus-4-6", 0, 11, 7200, 1150, 3400, 510, 0.89},
		{2, 1004, "claude-sonnet-4-6", 1, 16, 4800, 760, 2100, 290, 0.38},
		{2, 1003, "gpt-5.4-mini", 2, 11, 3200, 480, 900, 120, 0.14},
		{3, 1005, "gemini-2.5-flash", 0, 12, 5600, 640, 1500, 200, 0.18},
		{3, 1005, "gemini-2.5-pro", 2, 15, 4100, 590, 1400, 160, 0.26},
		{4, 1006, "deepseek-v4-pro", 0, 13, 8900, 1320, 4200, 600, 0.46},
		{4, 1006, "deepseek-flash", 3, 10, 6200, 780, 2000, 240, 0.19},
		{4, 1006, "gpt-5.4", 4, 17, 5400, 840, 2200, 300, 0.44},
		{2, 1003, "gpt-5.2", 5, 9, 4900, 720, 1800, 210, 0.36},
		{1, 1001, "gpt-5.4", 6, 11, 3900, 610, 1500, 190, 0.31},
	}

	rows := make([]fixtureUsageRow, 0, len(samples))
	for i, s := range samples {
		ts := today.AddDate(0, 0, -s.daysAgo).Add(time.Duration(s.hourOffset) * time.Hour)
		if s.daysAgo == 0 {
			ts = now.Add(-time.Duration((i%4)+1) * 18 * time.Minute)
			if ts.Before(today) {
				ts = today.Add(time.Duration(i+1) * time.Minute)
			}
		}
		rows = append(rows, fixtureUsageRow{
			id: int64(2000 - i), user: s.user, key: s.key, model: s.model, created: ts,
			UsageTokens: observe.UsageTokens{Input: s.in, Output: s.out, CacheRead: s.read, CacheWrite: s.write},
			cost:        s.cost,
		})
	}
	slices.SortFunc(rows, func(a, b fixtureUsageRow) int { return b.created.Compare(a.created) })
	f.usageRows = rows
	f.panel.UsageHub.Build = f.buildPreviewUsageSnapshot
	f.panel.UsageSampleVersion = previewSampleVersion
}

func coreLocation() (*time.Location, error) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600), nil
	}
	return loc, nil
}

func (f *fixture) servePreviewDefaultRoutes(w http.ResponseWriter, r *http.Request, path, role string, _ int64) bool {
	if path == "/channel-monitors" && r.Method == http.MethodGet {
		f.previewMu.Lock()
		items := make([]mockChannelRule, 0, len(f.previewRules))
		for _, rule := range f.previewRules {
			items = append(items, rule)
		}
		f.previewMu.Unlock()
		slices.SortFunc(items, func(a, b mockChannelRule) int { return int(a.ID - b.ID) })
		officialSuccess(w, map[string]any{"items": items})
		return true
	}
	if path == "/channel-monitor-v2/matrix" && r.Method == http.MethodGet {
		groups := f.previewGroups()
		items := make([]map[string]any, 0, len(groups))
		for i, g := range groups {
			overall, score := "healthy", 98.0
			if i == 2 {
				overall, score = "degraded", 82.0
			}
			items = append(items, map[string]any{
				"platform": g["platform"], "group_id": g["id"], "group_name": g["name"],
				"health": map[string]any{"overall": overall, "score": score},
			})
		}
		officialSuccess(w, map[string]any{"items": items})
		return true
	}
	if role != "admin" {
		return false
	}
	switch {
	case (path == "/admin/ops/concurrency" || path == "/admin/ops/account-availability") && r.Method == http.MethodGet:
		return f.servePreviewOpsAvailability(w, r, path)
	case path == "/admin/groups/sort-order" && r.Method == http.MethodPut:
		officialSuccess(w, struct{}{})
		return true
	case path == "/admin/groups" && r.Method == http.MethodPost:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		name, _ := in["name"].(string)
		plat, _ := in["platform"].(string)
		subType, _ := in["subscription_type"].(string)
		if subType == "" {
			subType = "standard"
		}
		f.previewMu.Lock()
		f.preview.Groups = append(f.preview.Groups, previewCatalogEntry{Name: name, Platform: plat, Type: subType, Status: "active"})
		id := int64(previewGroupBase + len(f.preview.Groups) - 1)
		f.previewRoutes = f.previewUsageRoutes()
		f.previewMu.Unlock()
		officialSuccess(w, sampleGroupWire(id, name, plat, subType))
		return true
	case strings.HasPrefix(path, "/admin/groups/") && r.Method == http.MethodDelete:
		id, err := strconv.ParseInt(strings.TrimPrefix(path, "/admin/groups/"), 10, 64)
		if err != nil {
			return false
		}
		idx, ok := previewEntryIndex(id, previewGroupBase, f.preview.Groups)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		f.previewMu.Lock()
		f.preview.Groups[idx].Status = "inactive"
		f.previewMu.Unlock()
		officialSuccess(w, struct{}{})
		return true
	case strings.HasPrefix(path, "/admin/groups/") && strings.HasSuffix(path, "/duplicate") && r.Method == http.MethodPost:
		idText := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/groups/"), "/duplicate")
		id, err := strconv.ParseInt(idText, 10, 64)
		idx, ok := previewEntryIndex(id, previewGroupBase, f.preview.Groups)
		if err != nil || !ok {
			return false
		}
		src := f.preview.Groups[idx]
		copyName := previewEntryName(src, "分组", idx) + "-Copy"
		f.previewMu.Lock()
		f.preview.Groups = append(f.preview.Groups, previewCatalogEntry{Name: copyName, Platform: src.Platform, Type: src.Type, Status: src.Status, Rate: src.Rate, Private: src.Private})
		newID := int64(previewGroupBase + len(f.preview.Groups) - 1)
		f.previewMu.Unlock()
		officialSuccess(w, sampleGroupWire(newID, copyName, src.Platform, src.Type))
		return true
	case strings.HasPrefix(path, "/admin/accounts/"):
		return f.servePreviewAccountAction(w, r, path)
	}
	return false
}

func (f *fixture) servePreviewOpsAvailability(w http.ResponseWriter, r *http.Request, path string) bool {
	accounts := f.previewAccountsForSite(f.previewSiteKey(r))
	groups := f.previewGroups()
	groupByPlat := make(map[string]map[string]any, len(groups))
	for _, g := range groups {
		plat, _ := g["platform"].(string)
		if _, exists := groupByPlat[plat]; !exists {
			groupByPlat[plat] = g
		}
	}

	platConc := map[string]any{}
	platAvail := map[string]any{}
	groupConc := map[string]any{}
	groupAvail := map[string]any{}
	accConc := map[string]any{}
	accAvail := map[string]any{}

	for i, acc := range accounts {
		id, _ := acc["id"].(int64)
		idKey := strconv.FormatInt(id, 10)
		name, _ := acc["name"].(string)
		plat, _ := acc["platform"].(string)
		status, _ := acc["status"].(string)
		isRateLimited := acc["rate_limited_at"] != nil
		hasError := status == "error"
		isAvail := status == "active" && !isRateLimited

		gID, gName := int64(previewGroupBase), "Example"
		if g, ok := groupByPlat[plat]; ok {
			gID, _ = g["id"].(int64)
			gName, _ = g["name"].(string)
		}
		inUse := int64(0)
		if isAvail {
			inUse = int64(2 - i%2)
		}
		accConc[idKey] = map[string]any{
			"account_id": id, "account_name": name, "platform": plat,
			"group_id": gID, "group_name": gName,
			"current_in_use": inUse, "max_capacity": 5, "load_percentage": float64(inUse * 20), "waiting_in_queue": 0,
		}
		accAvail[idKey] = map[string]any{
			"account_id": id, "account_name": name, "platform": plat,
			"group_id": gID, "group_name": gName, "status": status,
			"is_available": isAvail, "is_rate_limited": isRateLimited, "is_overloaded": false, "has_error": hasError,
		}
		updateAvailBucket(platAvail, plat, map[string]any{"platform": plat}, isAvail, isRateLimited, hasError)
		updateConcBucket(platConc, plat, map[string]any{"platform": plat}, inUse, 5)
		gKey := strconv.FormatInt(gID, 10)
		updateAvailBucket(groupAvail, gKey, map[string]any{"group_id": gID, "group_name": gName, "platform": plat}, isAvail, isRateLimited, hasError)
		updateConcBucket(groupConc, gKey, map[string]any{"group_id": gID, "group_name": gName, "platform": plat}, inUse, 5)
	}

	if path == "/admin/ops/concurrency" {
		officialSuccess(w, map[string]any{
			"enabled": true, "platform": platConc, "group": groupConc, "account": accConc,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		})
		return true
	}
	officialSuccess(w, map[string]any{"platform": platAvail, "group": groupAvail, "account": accAvail})
	return true
}

func updateAvailBucket(dst map[string]any, key string, base map[string]any, avail, limited, errState bool) {
	b, ok := dst[key].(map[string]any)
	if !ok {
		b = base
		b["total_accounts"], b["available_count"], b["rate_limit_count"], b["error_count"] = int64(0), int64(0), int64(0), int64(0)
		dst[key] = b
	}
	b["total_accounts"] = b["total_accounts"].(int64) + 1
	if avail {
		b["available_count"] = b["available_count"].(int64) + 1
	}
	if limited {
		b["rate_limit_count"] = b["rate_limit_count"].(int64) + 1
	}
	if errState {
		b["error_count"] = b["error_count"].(int64) + 1
	}
}

func updateConcBucket(dst map[string]any, key string, base map[string]any, inUse, maxCap int64) {
	b, ok := dst[key].(map[string]any)
	if !ok {
		b = base
		b["current_in_use"], b["max_capacity"], b["load_percentage"], b["waiting_in_queue"] = int64(0), int64(0), float64(0), int64(0)
		dst[key] = b
	}
	nextInUse := b["current_in_use"].(int64) + inUse
	nextMax := b["max_capacity"].(int64) + maxCap
	b["current_in_use"], b["max_capacity"] = nextInUse, nextMax
	if nextMax > 0 {
		b["load_percentage"] = float64(nextInUse*100) / float64(nextMax)
	}
}

func (f *fixture) servePreviewAccountAction(w http.ResponseWriter, r *http.Request, path string) bool {
	rest := strings.TrimPrefix(path, "/admin/accounts/")
	idText, action, hasAction := strings.Cut(rest, "/")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil {
		return false
	}
	siteKey := f.previewSiteKey(r)
	_, idx, ok := f.lookupPreviewAccount(siteKey, id)
	if !ok {
		return false
	}
	isFleetSite := len(previewFleetAccountsForSite(siteKey)) > 0
	switch {
	case !hasAction && r.Method == http.MethodDelete:
		if !isFleetSite {
			f.previewMu.Lock()
			f.preview.Accounts[idx].Status = "inactive"
			f.previewMu.Unlock()
		}
		f.patchPreviewAccountForSite(siteKey, idText, map[string]any{"status": "inactive", "schedulable": false})
		officialSuccess(w, struct{}{})
		return true
	case action == "schedulable" && r.Method == http.MethodPut:
		var in struct {
			On bool `json:"schedulable"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		if !isFleetSite && idx == 0 {
			f.scheduled.Store(in.On)
		}
		f.patchPreviewAccountForSite(siteKey, idText, map[string]any{"schedulable": in.On})
		officialSuccess(w, struct{}{})
		return true
	case (action == "recover-state" || action == "clear-error" || action == "clear-rate-limit" || action == "reset-quota" || action == "refresh") && r.Method == http.MethodPost:
		if !isFleetSite {
			f.previewMu.Lock()
			if action == "recover-state" || action == "clear-error" {
				f.preview.Accounts[idx].Status = "active"
				f.preview.Accounts[idx].ErrorMessage = ""
			}
			if action == "recover-state" || action == "clear-rate-limit" {
				f.preview.Accounts[idx].RateLimited = false
			}
			f.previewMu.Unlock()
		}
		f.patchPreviewAccountForSite(siteKey, idText, map[string]any{"status": "active", "schedulable": true, "rate_limited_at": nil, "rate_limit_reset_at": nil, "error_message": nil, "last_error_code": "", "last_error_kind": ""})
		accounts := f.previewAccountsForSite(siteKey)
		officialSuccess(w, accounts[idx])
		return true
	}
	return false
}

func (f *fixture) patchPreviewAccountForSite(siteKey, idText string, body map[string]any) {
	f.previewWriteMu.Lock()
	defer f.previewWriteMu.Unlock()
	if f.previewWrites.patches == nil {
		f.previewWrites.patches = map[string]map[string]any{}
	}
	key := f.previewPatchKey(siteKey, "accounts", idText)
	if f.previewWrites.patches[key] == nil {
		f.previewWrites.patches[key] = map[string]any{}
	}
	mergePreviewRow(f.previewWrites.patches[key], body)
}
