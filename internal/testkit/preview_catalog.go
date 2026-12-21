package testkit

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
)

type previewCatalogEntry struct {
	Name         string   `json:"name,omitempty"`
	Email        string   `json:"email,omitempty"`
	Platform     string   `json:"platform,omitempty"`
	Type         string   `json:"type,omitempty"`
	Status       string   `json:"status"`
	Notes        string   `json:"notes,omitempty"`
	Rate         *float64 `json:"rate,omitempty"`
	Priority     *int64   `json:"priority,omitempty"`
	Value        *float64 `json:"value,omitempty"`
	Private      bool     `json:"is_exclusive,omitempty"`
	RateLimited  bool     `json:"rate_limited,omitempty"`
	ErrorMessage string   `json:"error_message,omitempty"`
}

func previewEntryName(entry previewCatalogEntry, kind string, index int) string {
	if strings.TrimSpace(entry.Name) != "" {
		return strings.TrimSpace(entry.Name)
	}
	return previewCatalogName(entry.Platform, kind, index)
}

const previewGroupBase = 8
const previewAccountBase = 5

func previewEntryIndex(id int64, base int64, list []previewCatalogEntry) (int, bool) {
	index := id - base
	return int(index), index >= 0 && index < int64(len(list))
}

type previewCatalog struct {
	Users         []previewCatalogEntry `json:"users,omitempty"`
	Keys          []previewCatalogEntry `json:"keys"`
	Groups        []previewCatalogEntry `json:"groups"`
	Accounts      []previewCatalogEntry `json:"accounts"`
	Codes         []previewCatalogEntry `json:"codes"`
	Announcements []previewCatalogEntry `json:"announcements"`
	Subscriptions []previewCatalogEntry `json:"subscriptions"`
}

type previewUsageRoute struct {
	group   platform.NamedItem
	account platform.NamedItem
}

func (c *previewCatalog) ensurePlatform(platformName string, account bool) {
	list, kind := &c.Groups, "standard"
	if account {
		list, kind = &c.Accounts, "apikey"
	}
	for _, entry := range *list {
		if entry.Platform == platformName && entry.Status == "active" {
			return
		}
	}
	*list = append(*list, previewCatalogEntry{Platform: platformName, Type: kind, Status: "active"})
}

func (f *fixture) previewUsageRoutes() map[string]previewUsageRoute {
	routes := make(map[string]previewUsageRoute)
	for _, provider := range previewModelCatalog {
		var route previewUsageRoute
		for i, entry := range f.preview.Groups {
			if entry.Platform == provider.platform && entry.Status == "active" {
				route.group = platform.NamedItem{ID: int64(previewGroupBase + i), Name: previewEntryName(entry, "分组", i)}
				break
			}
		}
		for i, entry := range f.preview.Accounts {
			if entry.Platform == provider.platform && entry.Status == "active" {
				route.account = platform.NamedItem{ID: int64(previewAccountBase + i), Name: previewEntryName(entry, "上游账号", i)}
				break
			}
		}
		for _, model := range provider.models {
			routes[model.ID] = route
		}
	}
	return routes
}

func (f *fixture) loadPreviewCatalog(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	const limit = 1 << 20
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return fmt.Errorf("invalid preview catalog size")
	}
	decoder := json.NewDecoder(io.LimitReader(file, limit+1))
	decoder.DisallowUnknownFields()
	var catalog previewCatalog
	if decoder.Decode(&catalog) != nil || decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid preview catalog")
	}
	for _, list := range [][]previewCatalogEntry{catalog.Keys, catalog.Groups, catalog.Accounts, catalog.Codes, catalog.Announcements, catalog.Subscriptions} {
		if len(list) > 1000 {
			return fmt.Errorf("preview catalog entry limit exceeded")
		}
		for _, entry := range list {
			if !previewValue(entry.Platform, "", "openai", "anthropic", "gemini", "grok", "deepseek", "antigravity", "openrouter", "composite") ||
				!previewValue(entry.Type, "", "standard", "subscription", "oauth", "apikey", "setup-token", "upstream", "balance", "concurrency", "invitation") ||
				!previewValue(entry.Status, "active", "inactive", "error", "suspended", "expired", "used", "unused", "draft", "revoked") ||
				entry.Rate != nil && *entry.Rate < 0 || entry.Priority != nil && *entry.Priority < 0 ||
				entry.Value != nil && *entry.Value < 0 {
				return fmt.Errorf("invalid preview catalog entry")
			}
		}
	}
	for _, provider := range previewModelCatalog {
		catalog.ensurePlatform(provider.platform, false)
		catalog.ensurePlatform(provider.platform, true)
	}
	catalog.ensurePlatform("composite", false)
	f.preview = &catalog
	f.previewCustomCatalog = true
	f.previewRoutes = f.previewUsageRoutes()
	for i, key := range f.previewKeys[1] {
		if i < len(catalog.Keys) {
			key["status"] = catalog.Keys[i].Status
		}
	}
	return nil
}

func previewValue(value string, allowed ...string) bool {
	for _, option := range allowed {
		if value == option {
			return true
		}
	}
	return false
}

func (f *fixture) servePreview(w http.ResponseWriter, r *http.Request, path, role string, user int64) bool {
	if f.preview != nil && f.servePreviewDefaultRoutes(w, r, path, role, user) {
		return true
	}
	if f.preview != nil && role == "admin" {
		if f.servePreviewProxy(w, r, path) || f.servePreviewUpstreamRules(w, r, path) || f.servePreviewBackup(w, r, path) || f.servePreviewDataManagement(w, r, path) || f.servePreviewAdminPayment(w, r, path) ||
			f.servePreviewChannelRule(w, r, path) || f.servePreviewRisk(w, r, path) {
			return true
		}
	}
	if f.preview != nil && f.servePreviewContent(w, r, path, role, user) {
		return true
	}
	if role == "admin" && f.previewKeys != nil && f.servePreviewUsers(w, r, path) {
		return true
	}
	if role == "admin" && f.preview != nil && f.servePreviewModels(w, r, path) {
		return true
	}
	if role == "admin" && f.preview != nil && f.servePreviewAccountTelemetry(w, r, path) {
		return true
	}
	if role == "admin" && f.preview != nil && f.servePreviewEditable(w, r, path) {
		return true
	}
	if r.Method != http.MethodGet {
		if role == "admin" && path == "/admin/subscriptions/assign" {
			f.previewSubscribed.Store(true)
		}
		return false
	}
	if f.preview != nil {
		switch path {
		case "/groups/available":
			f.previewMu.Lock()
			allowed := slices.Clone(f.previewUserGroups[user])
			f.previewMu.Unlock()
			available := make([]map[string]any, 0, len(f.preview.Groups))
			for _, group := range f.previewGroups() {
				if group["status"] == "active" && (group["is_exclusive"] != true || slices.Contains(allowed, group["id"].(int64))) {
					available = append(available, group)
				}
			}
			officialSuccess(w, available)
			return true
		case "/subscriptions":
			officialSuccess(w, []any{})
			return true
		}
	}
	if role != "admin" {
		return false
	}
	if f.preview == nil {
		return false
	}
	switch path {
	case "/admin/dashboard/stats":
		officialSuccess(w, f.previewDashboard())
	case "/admin/dashboard/users-ranking":
		officialSuccess(w, map[string]any{"ranking": f.previewRanking(r)})
	case "/admin/groups/all":
		officialSuccess(w, f.previewGroups())
	case "/admin/groups/live-capability":
		officialSuccess(w, map[string]any{"supported": true})
	case "/admin/groups":
		writePreviewPage(w, r, f.previewGroups())
	case "/admin/accounts":
		writePreviewPage(w, r, f.previewAccountsForSite(f.previewSiteKey(r)))
	case "/admin/redeem-codes":
		writePreviewPage(w, r, f.previewCodes())
	case "/admin/redeem-codes/stats":
		officialSuccess(w, map[string]int{"total_codes": 0, "active_codes": 0, "used_codes": 0, "expired_codes": 0})
	case "/admin/subscriptions":
		if f.previewSubscribed.Load() && len(f.preview.Subscriptions) == 0 {
			return false
		}
		writePreviewPage(w, r, f.previewSubscriptions())
	default:
		return f.servePreviewCatalogDetail(w, r, path)
	}
	return true
}

func (f *fixture) servePreviewCatalogDetail(w http.ResponseWriter, r *http.Request, path string) bool {
	parent, idText, ok := strings.Cut(strings.TrimPrefix(path, "/admin/"), "/")
	id, err := strconv.ParseInt(idText, 10, 64)
	if !ok || err != nil || id < 1 {
		return false
	}
	var rows []map[string]any
	switch parent {
	case "groups":
		rows = f.previewGroups()
	case "accounts":
		rows = f.previewAccountsForSite(f.previewSiteKey(r))
	default:
		return false
	}
	for _, row := range rows {
		if row["id"] == id {
			officialSuccess(w, row)
			return true
		}
	}
	w.WriteHeader(http.StatusNotFound)
	return true
}

func (f *fixture) previewSiteKey(r *http.Request) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Header.Get("X-Preview-Site-Key"))
}

func (f *fixture) servePreviewUsers(w http.ResponseWriter, r *http.Request, path string) bool {
	if f.preview != nil && f.servePreviewUserKeyOperation(w, r, path) {
		return true
	}
	siteKey := strings.TrimSpace(r.Header.Get("X-Preview-Site-Key"))
	if path == "/admin/users" && r.Method == http.MethodGet {
		rows := make([]map[string]any, 0, len(f.previewKeys))
		for id := int64(1); id <= maxPreviewUser; id++ {
			if len(f.previewKeys[id]) > 0 {
				rows = append(rows, f.previewUserForSite(siteKey, id))
			}
		}
		writePreviewPage(w, r, rows)
		return true
	}
	if !strings.HasPrefix(path, "/admin/users/") {
		return false
	}
	first, section, _ := strings.Cut(strings.TrimPrefix(path, "/admin/users/"), "/")
	id, err := strconv.ParseInt(first, 10, 64)
	if err != nil || section != "" && section != "api-keys" || r.Method != http.MethodGet && (r.Method != http.MethodPut || section != "") {
		return false
	}
	if len(f.previewKeys[id]) == 0 {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if section == "api-keys" {
		writePreviewPage(w, r, f.keys(id))
	} else {
		if r.Method == http.MethodPut {
			var change struct {
				Groups *[]int64 `json:"allowed_groups"`
			}
			if json.NewDecoder(r.Body).Decode(&change) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			if change.Groups != nil {
				f.previewMu.Lock()
				f.previewUserGroups[id] = *change.Groups
				f.previewMu.Unlock()
			}
		}
		officialSuccess(w, f.previewUserForSite(siteKey, id))
	}
	return true
}

func (f *fixture) previewUserEmail(id int64) string {
	if f.preview != nil && id >= 1 && int(id-1) < len(f.preview.Users) {
		if email := strings.TrimSpace(f.preview.Users[id-1].Email); email != "" {
			return email
		}
	}
	return previewEmail(id)
}

func (f *fixture) previewUser(id int64) map[string]any {
	role := "user"
	if id == 1 {
		role = "admin"
	}
	email := f.previewUserEmail(id)
	name, _, _ := strings.Cut(email, "@")
	f.previewMu.Lock()
	groups := f.previewUserGroups[id]
	f.previewMu.Unlock()
	return map[string]any{
		"id": id, "email": email, "username": name, "role": role, "status": "active", "balance": f.userBalanceDecimal(id), "concurrency": 5, "allowed_groups": groups,
		"created_at": "2026-11-01T08:00:00Z",
	}
}

func (f *fixture) previewUserForSite(siteKey string, id int64) map[string]any {
	row := f.previewUser(id)
	row["balance"] = f.userBalanceDecimalForSite(siteKey, id)
	if spec, ok := lookupPreviewFleetUser(siteKey, id); ok {
		row["email"] = spec.email
		row["username"] = spec.username
		row["concurrency"] = spec.concurrency
	}
	return row
}

// previewSubscriptions 按目录状态生成官方格式的订阅行：用户轮流取预览用户，分组轮流取订阅类分组。
func (f *fixture) previewSubscriptions() []map[string]any {
	var groups []int
	for i, group := range f.preview.Groups {
		if group.Type == "subscription" {
			groups = append(groups, i)
		}
	}
	if len(groups) == 0 && len(f.preview.Groups) > 0 {
		groups = []int{0}
	}
	rows := make([]map[string]any, 0, len(f.preview.Subscriptions))
	if len(groups) == 0 {
		return rows
	}
	for i, entry := range f.preview.Subscriptions {
		user := int64(i%maxPreviewUser) + 1
		index := groups[i%len(groups)]
		group := f.preview.Groups[index]
		groupID := int64(previewGroupBase + index)
		expires := "2027-01-15T00:00:00Z"
		if entry.Status == "expired" {
			expires = "2026-11-10T00:00:00Z"
		}
		rows = append(rows, map[string]any{
			"id": int64(201 + i), "user_id": user, "group_id": groupID, "status": entry.Status,
			"expires_at": expires, "created_at": "2026-10-15T08:00:00Z",
			"daily_usage_usd": float64(i%5) * 0.8, "weekly_usage_usd": float64(i%5) * 4.2, "monthly_usage_usd": float64(i%5) * 15.5,
			"user":  map[string]any{"id": user, "email": f.previewUserEmail(user)},
			"group": map[string]any{"id": groupID, "name": previewEntryName(group, "分组", index), "platform": group.Platform},
		})
	}
	return rows
}

func writePreviewPage(w http.ResponseWriter, r *http.Request, rows []map[string]any) {
	q := r.URL.Query()
	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	filtered := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		owner, _ := row["user"].(map[string]any)
		group, _ := row["group"].(map[string]any)
		rowPlatform := row["platform"]
		if rowPlatform == nil && group != nil {
			rowPlatform = group["platform"]
		}
		name := strings.ToLower(fmt.Sprint(row["name"], row["email"], row["title"], row["code"], owner["email"]))
		if !strings.Contains(name, search) ||
			q.Get("user_id") != "" && q.Get("user_id") != fmt.Sprint(row["user_id"]) ||
			q.Get("group_id") != "" && q.Get("group_id") != fmt.Sprint(row["group_id"]) ||
			q.Get("status") != "" && q.Get("status") != row["status"] ||
			q.Get("role") != "" && q.Get("role") != row["role"] ||
			q.Get("type") != "" && q.Get("type") != row["type"] ||
			q.Get("platform") != "" && q.Get("platform") != rowPlatform {
			continue
		}
		filtered = append(filtered, row)
	}
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("page_size"))
	page, size = max(page, 1), min(max(size, 1), 1000)
	pages := (len(filtered) + size - 1) / size
	start := min(page-1, pages) * size
	start = min(start, len(filtered))
	end := min(start+size, len(filtered))
	officialSuccess(w, map[string]any{"items": filtered[start:end], "total": len(filtered), "pages": pages, "page": page, "page_size": size})
}

func (f *fixture) previewGroups() []map[string]any {
	rows := make([]map[string]any, 0, len(f.preview.Groups))
	for i, entry := range f.preview.Groups {
		id := int64(previewGroupBase + i)
		row := sampleGroupWire(id, previewEntryName(entry, "分组", i), entry.Platform, entry.Type)
		row["status"], row["description"], row["sort_order"] = entry.Status, "", i+1
		row["is_exclusive"] = entry.Private
		models := previewModelIDs(entry.Platform)
		row["model_allowlist"] = map[string]any{"enabled": len(models) > 0, "models": models[:min(1, len(models))]}
		count, active := 0, 0
		for _, account := range f.preview.Accounts {
			if account.Platform == entry.Platform {
				count++
				if account.Status == "active" {
					active++
				}
			}
		}
		row["account_count"], row["active_account_count"] = count, active
		if entry.Rate != nil {
			row["rate_multiplier"] = *entry.Rate
		}
		rows = append(rows, row)
	}
	return f.previewPatched("groups", rows)
}

func previewAccountKind(entry previewCatalogEntry, index int) string {
	if entry.Type != "" {
		return entry.Type
	}
	if index%3 == 1 && (entry.Platform == "openai" || entry.Platform == "anthropic") {
		return "oauth"
	}
	return "apikey"
}

func (f *fixture) previewAccountsForSite(siteKey string) []map[string]any {
	if f.previewCustomCatalog {
		return f.previewAccounts()
	}
	specs := previewFleetAccountsForSite(siteKey)
	if len(specs) == 0 {
		return f.previewAccounts()
	}
	rows := make([]map[string]any, 0, len(specs))
	for i, spec := range specs {
		groupIDs := []int64{}
		if spec.groupID > 0 {
			groupIDs = append(groupIDs, spec.groupID)
		}
		row := map[string]any{
			"id": spec.accountID, "name": spec.name, "platform": spec.platform, "type": spec.accountType,
			"status": spec.status, "schedulable": spec.schedulable, "concurrency": spec.concurrency,
			"priority": spec.priority, "rate_multiplier": float64(spec.rateMicros) / 1_000_000.0,
			"group_ids": groupIDs, "created_at": "2026-11-01T00:00:00Z", "updated_at": "2026-11-21T00:00:00Z",
		}
		if spec.status == "active" {
			row["last_used_at"] = time.Now().UTC().Add(-time.Duration(i*3+1) * time.Minute).Format(time.RFC3339)
		}
		if spec.accountType == "oauth" || spec.accountType == "setup-token" {
			five := float64((i*17 + 23) % 85)
			week := float64((i*29 + 31) % 90)
			reset5h := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
			reset7d := time.Now().UTC().Add(72 * time.Hour).Format(time.RFC3339)
			row["extra"] = map[string]any{
				"codex_5h_used_percent": five,
				"codex_5h_reset_at":     reset5h,
				"codex_7d_used_percent": week,
				"codex_7d_reset_at":     reset7d,
			}
		}
		rows = append(rows, row)
	}
	return f.previewPatchedForSite(siteKey, "accounts", rows)
}

func (f *fixture) lookupPreviewAccount(siteKey string, id int64) (map[string]any, int, bool) {
	rows := f.previewAccountsForSite(siteKey)
	for i, row := range rows {
		if row["id"] == id {
			return row, i, true
		}
	}
	return nil, -1, false
}

func (f *fixture) previewAccounts() []map[string]any {
	rows := make([]map[string]any, 0, len(f.preview.Accounts))
	for i, entry := range f.preview.Accounts {
		kind := previewAccountKind(entry, i)
		groupIDs := []int64{}
		for index, group := range f.preview.Groups {
			if group.Platform == entry.Platform {
				groupIDs = append(groupIDs, int64(previewGroupBase+index))
			}
		}
		row := map[string]any{
			"id": int64(previewAccountBase + i), "name": previewEntryName(entry, "上游账号", i), "platform": entry.Platform, "type": kind,
			"status": entry.Status, "schedulable": entry.Status == "active" && (i > 0 || f.scheduled.Load()), "concurrency": 5, "rate_multiplier": 1.0,
			"group_ids": groupIDs, "created_at": "2026-11-01T00:00:00Z", "updated_at": "2026-11-21T00:00:00Z",
		}
		if entry.Priority != nil {
			row["priority"] = *entry.Priority
		}
		if entry.Rate != nil {
			row["rate_multiplier"] = *entry.Rate
		}
		if entry.Notes != "" {
			row["notes"] = entry.Notes
		}
		if entry.Status == "active" {
			row["last_used_at"] = time.Now().UTC().Add(-time.Duration(i*3+1) * time.Minute).Format(time.RFC3339)
		}
		if entry.RateLimited {
			now := time.Now().UTC()
			row["rate_limited_at"] = now.Add(-2 * time.Minute).Format(time.RFC3339)
			row["rate_limit_reset_at"] = now.Add(18 * time.Minute).Format(time.RFC3339)
			row["last_error_code"] = "429"
			row["last_error_kind"] = "rate_limit"
		}
		if entry.Status == "error" {
			msg := entry.ErrorMessage
			if msg == "" {
				msg = "upstream 401 unauthorized: api_key expired"
			}
			row["error_message"] = msg
			row["last_error_code"] = "401"
			row["last_error_kind"] = "auth_failed"
		}
		if entry.Platform == "deepseek" && kind == "apikey" {
			row["extra"] = map[string]any{
				"deepseek_balance":           128.50,
				"deepseek_balance_currency":  "CNY",
				"deepseek_balance_available": true,
				"deepseek_balances": []map[string]any{
					{"currency": "CNY", "balance": 128.50},
					{"currency": "USD", "balance": 15.00},
				},
			}
		} else if kind == "oauth" || kind == "setup-token" {
			five := float64((i*17 + 23) % 85)
			week := float64((i*29 + 31) % 90)
			reset5h := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
			reset7d := time.Now().UTC().Add(72 * time.Hour).Format(time.RFC3339)
			row["extra"] = map[string]any{
				"codex_5h_used_percent": five,
				"codex_5h_reset_at":     reset5h,
				"codex_7d_used_percent": week,
				"codex_7d_reset_at":     reset7d,
			}
		}
		rows = append(rows, row)
	}
	return f.previewPatched("accounts", rows)
}
