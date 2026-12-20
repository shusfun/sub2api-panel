package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/system"
)

func (f *fixture) servePreviewProxy(w http.ResponseWriter, r *http.Request, path string) bool {
	const base = "/admin/proxies"
	if path != base && !strings.HasPrefix(path, base+"/") {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if f.previewProxies == nil {
		f.previewProxies = []map[string]any{sampleProxyWire(3, "Tokyo-Edge")}
	}
	if path == base {
		switch r.Method {
		case http.MethodGet:
			writePreviewPage(w, r, f.previewProxies)
			return true
		case http.MethodPost:
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			row := sampleProxyWire(int64(len(f.previewProxies))+7, fmt.Sprint(input["name"]))
			for _, key := range []string{"protocol", "host", "port", "username", "password", "fallback_mode", "backup_proxy_id"} {
				row[key] = input[key]
			}
			f.previewProxies = append(f.previewProxies, row)
			officialSuccess(w, row)
			return true
		}
	}
	rest := strings.TrimPrefix(path, base+"/")
	idText, action, _ := strings.Cut(rest, "/")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil {
		return false
	}
	idx := slices.IndexFunc(f.previewProxies, func(row map[string]any) bool { return row["id"] == id })
	if idx < 0 {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	switch {
	case action == "" && r.Method == http.MethodGet:
		officialSuccess(w, f.previewProxies[idx])
	case action == "" && r.Method == http.MethodPut:
		var input map[string]any
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		mergePreviewRow(f.previewProxies[idx], input)
		officialSuccess(w, f.previewProxies[idx])
	case action == "" && r.Method == http.MethodDelete:
		f.previewProxies = slices.Delete(f.previewProxies, idx, idx+1)
		officialSuccess(w, struct{}{})
	case action == "test" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"success": true, "message": "ok", "latency_ms": 38})
	case action == "quality-check" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"proxy_id": id, "score": 96, "grade": "A", "summary": "原生住宅 IP", "passed_count": 5, "warn_count": 0, "failed_count": 0})
	case action == "accounts" && r.Method == http.MethodGet:
		officialSuccess(w, []any{map[string]any{"id": 5, "name": "Demo upstream", "platform": "openai", "type": "oauth"}})
	case action == "stats" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{"total_accounts": 2, "active_accounts": 2, "total_requests": 1240, "success_rate": 99.4, "average_latency": 42})
	default:
		return false
	}
	return true
}

func (f *fixture) ensurePreviewBackups() {
	if f.previewBackupS3 == nil {
		f.previewBackupS3 = &mockBackupStorage{Endpoint: "https://s3.example.test", Region: "us-east-1", Bucket: "sub2api-backups", AccessKeyID: "AKIAEXAMPLE", Prefix: "panel/", ForcePathStyle: true}
	}
	if f.previewBackupSched == nil {
		f.previewBackupSched = &mockBackupSchedule{Enabled: true, Cron: "0 3 * * *", RetainDays: 14, Retain: 10}
	}
	if f.previewImageStore == nil {
		f.previewImageStore = &mockImageStorageState{
			Config: mockImageStorageConfig{
				Enabled: true, ReuseBackupS3: false, Bucket: "images", Prefix: "gen/",
				PresignExpiry: 24, MaxDownloadBytes: 1048576, Endpoint: "https://s3.example.test",
				Region: "us-east-1", AccessKeyID: "AKIAEXAMPLE", ForcePathStyle: true,
			},
			SecretConfigured: true,
		}
	}
}

func (f *fixture) servePreviewBackup(w http.ResponseWriter, r *http.Request, path string) bool {
	if path != backupPath && !strings.HasPrefix(path, backupPath+"/") {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	f.ensurePreviewBackups()
	rest := strings.TrimPrefix(path, backupPath)
	switch {
	case rest == "" && r.Method == http.MethodGet:
		items := f.previewBackups
		if items == nil {
			items = []system.BackupRow{}
		}
		officialSuccess(w, map[string]any{"items": items})
	case rest == "" && r.Method == http.MethodPost:
		var in struct {
			ExpireDays *int `json:"expire_days"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		f.previewBackupSeq++
		now := time.Now().UTC()
		expDays := 14
		if in.ExpireDays != nil && *in.ExpireDays > 0 {
			expDays = *in.ExpireDays
		}
		row := system.BackupRow{
			ID: fmt.Sprintf("%08x", 0xa1b20000+f.previewBackupSeq), Status: "completed",
			File: fmt.Sprintf("sub2api-backup-%s.tar.gz.enc", now.Format("20060102-150405")),
			Size: 48 * 1024 * 1024, Started: now.Format(time.RFC3339),
			Expires: now.AddDate(0, 0, expDays).Format(time.RFC3339), Progress: "100%",
		}
		f.previewBackups = append([]system.BackupRow{row}, f.previewBackups...)
		officialSuccess(w, row)
	case rest == "/s3-config" && r.Method == http.MethodGet:
		officialSuccess(w, f.previewBackupS3)
	case rest == "/s3-config" && r.Method == http.MethodPut:
		var next mockBackupStorage
		if json.NewDecoder(r.Body).Decode(&next) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		f.previewBackupS3 = &next
		officialSuccess(w, f.previewBackupS3)
	case rest == "/s3-config/test" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]bool{"ok": true})
	case rest == "/schedule" && r.Method == http.MethodGet:
		officialSuccess(w, f.previewBackupSched)
	case rest == "/schedule" && r.Method == http.MethodPut:
		var next mockBackupSchedule
		if json.NewDecoder(r.Body).Decode(&next) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		f.previewBackupSched = &next
		officialSuccess(w, f.previewBackupSched)
	case rest == "/image-storage" && r.Method == http.MethodGet:
		officialSuccess(w, f.previewImageStore)
	case rest == "/image-storage" && r.Method == http.MethodPut:
		var in struct {
			mockImageStorageConfig
			Secret string `json:"secret_access_key"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		f.previewImageStore.Config = in.mockImageStorageConfig
		if strings.TrimSpace(in.Secret) != "" {
			f.previewImageStore.SecretConfigured = true
		}
		officialSuccess(w, f.previewImageStore.Config)
	case rest == "/image-storage/test" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"ok": true, "message": "ok"})
	default:
		id, action, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
		idx := slices.IndexFunc(f.previewBackups, func(row system.BackupRow) bool { return row.ID == id })
		if idx < 0 {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		switch {
		case action == "" && r.Method == http.MethodDelete:
			f.previewBackups = slices.Delete(f.previewBackups, idx, idx+1)
			officialSuccess(w, struct{}{})
		case action == "download-url" && r.Method == http.MethodGet:
			officialSuccess(w, map[string]any{"url": "https://s3.example.test/backups/" + id + ".tar.gz.enc"})
		case action == "restore" && r.Method == http.MethodPost:
			f.previewBackups[idx].RestoreStatus = "completed"
			officialSuccess(w, f.previewBackups[idx])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
	return true
}

func (f *fixture) servePreviewAdminPayment(w http.ResponseWriter, r *http.Request, path string) bool {
	if path != adminOrderPath && !strings.HasPrefix(path, adminOrderPath+"/") {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if path == adminOrderPath && r.Method == http.MethodGet {
		q := r.URL.Query()
		rows := make([]mockAdminPaymentOrder, 0, len(f.previewPayment))
		for user, order := range f.previewPayment {
			row := f.previewAdminOrder(user, order)
			if q.Get("status") != "" && q.Get("status") != row.Status ||
				q.Get("order_type") != "" && q.Get("order_type") != row.Type ||
				q.Get("payment_type") != "" && q.Get("payment_type") != row.Method ||
				q.Get("keyword") != "" && !strings.Contains(fmt.Sprint(row.ID)+row.UserEmail, q.Get("keyword")) {
				continue
			}
			rows = append(rows, row)
		}
		slices.SortFunc(rows, func(a, b mockAdminPaymentOrder) int { return b.CreatedAt.Compare(a.CreatedAt) })
		officialSuccess(w, map[string]any{"items": rows, "total": len(rows), "pages": 1})
		return true
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(path, adminOrderPath+"/"), "/")
	for user, order := range f.previewPayment {
		if id != strconv.FormatInt(order.ID, 10) {
			continue
		}
		switch {
		case r.Method == http.MethodGet && action == "":
			officialSuccess(w, map[string]any{"order": f.previewAdminOrder(user, order)})
		case r.Method == http.MethodPost && action == "cancel" && order.Status == "PENDING":
			order.Status = "CANCELLED"
			f.previewPayment[user] = order
			officialSuccess(w, struct{}{})
		case r.Method == http.MethodPost && action == "retry" && (order.Status == "PENDING" || order.Status == "FAILED" || order.Status == "EXPIRED"):
			now := time.Now()
			order.Status = "PAID"
			order.PaidAt = &now
			f.previewPayment[user] = order
			officialSuccess(w, struct{}{})
		case r.Method == http.MethodPost && action == "refund" && order.Status == "PAID":
			var in struct {
				Amount float64 `json:"amount"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Amount <= 0 || in.Amount > order.Amount {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			order.Status = "REFUNDED"
			f.previewPayment[user] = order
			if f.previewOrderRefunds == nil {
				f.previewOrderRefunds = map[int64]float64{}
			}
			f.previewOrderRefunds[order.ID] += in.Amount
			officialSuccess(w, map[string]any{"success": true, "require_force": false, "balance_deducted": in.Amount, "subscription_days_deducted": 0})
		case r.Method == http.MethodPost && action == "refund/query":
			officialSuccess(w, map[string]any{"success": order.Status == "REFUNDED", "require_force": false, "balance_deducted": f.previewOrderRefunds[order.ID], "subscription_days_deducted": 0})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
		return true
	}
	w.WriteHeader(http.StatusNotFound)
	return true
}

func (f *fixture) previewAdminOrder(user int64, order mockPaymentOrder) mockAdminPaymentOrder {
	return mockAdminPaymentOrder{mockPaymentOrder: order, UserID: user, UserEmail: f.previewUserEmail(user), RefundAmount: f.previewOrderRefunds[order.ID]}
}

func (f *fixture) servePreviewChannelRule(w http.ResponseWriter, r *http.Request, path string) bool {
	if path != monitorRulesPath && !strings.HasPrefix(path, monitorRulesPath+"/") {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if f.previewRules == nil {
		f.previewRules = make(map[int64]mockChannelRule)
	}
	if path == monitorRulesPath && r.Method == http.MethodGet {
		rows := make([]mockChannelRule, 0, len(f.previewRules))
		for _, row := range f.previewRules {
			rows = append(rows, row)
		}
		slices.SortFunc(rows, func(a, b mockChannelRule) int { return int(a.ID - b.ID) })
		officialSuccess(w, map[string]any{"items": rows, "total": len(rows), "pages": 1})
		return true
	}
	var id int64
	if path == monitorRulesPath && r.Method == http.MethodPost {
		f.previewRuleID++
		id = f.previewRuleID
	} else {
		id, _ = strconv.ParseInt(strings.TrimPrefix(path, monitorRulesPath+"/"), 10, 64)
		if _, ok := f.previewRules[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
	}
	row := f.previewRules[id]
	switch r.Method {
	case http.MethodPost, http.MethodPut:
		var input mockChannelRuleInput
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		row.ID, row.Name, row.Provider, row.GroupName = id, input.Name, input.Provider, input.Group
		row.Enabled, row.Interval, row.Jitter, row.Check = input.Enabled, input.Interval, input.Jitter, input.Check
		row.APIMode, row.Account, row.Models = input.APIMode, input.Account, input.Models
		if input.Endpoint != nil {
			row.Endpoint = *input.Endpoint
		}
		if input.Model != nil {
			row.PrimaryModel = *input.Model
		}
		if input.Key != "" {
			row.Key = "***"
		}
		f.previewRules[id] = row
	case http.MethodDelete:
		delete(f.previewRules, id)
	}
	officialSuccess(w, row)
	return true
}

func (f *fixture) servePreviewOfficialPlugin(w http.ResponseWriter, r *http.Request, path string) bool {
	const base = "/admin/plugins"
	if path != base && !strings.HasPrefix(path, base+"/") {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if path == base && r.Method == http.MethodGet {
		rows := []system.OfficialPlugin{}
		if f.previewOfficial != nil {
			rows = append(rows, *f.previewOfficial)
		}
		officialSuccess(w, rows)
		return true
	}
	if path == base+"/upload" && r.Method == http.MethodPost {
		file, _, err := r.FormFile("plugin")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		_ = file.Close()
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		row := &system.OfficialPlugin{NamedItem: platform.NamedItem{ID: 1, Name: "预览插件"}, Description: "本地预览夹具", Version: "1.0.0", State: "disabled"}
		row.Compatibility.Status = "compatible"
		f.previewOfficial = row
		f.previewPluginConf = map[string]json.RawMessage{}
		officialSuccess(w, row)
		return true
	}
	if f.previewOfficial == nil {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	row := f.previewOfficial
	switch path {
	case base + "/1/config":
		if r.Method == http.MethodPut && json.NewDecoder(r.Body).Decode(&f.previewPluginConf) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		platform.WriteJSON(w, http.StatusOK, f.previewPluginConf)
	case base + "/1/enable":
		row.State, row.Healthy = "enabled", true
		officialSuccess(w, row)
	case base + "/1/disable":
		row.State, row.Healthy = "disabled", false
		officialSuccess(w, row)
	case base + "/1/test":
		officialSuccess(w, map[string]any{"success": row.Healthy, "latency_ms": 20})
	case base + "/1":
		if r.Method == http.MethodDelete {
			f.previewOfficial = nil
		}
		officialSuccess(w, struct{}{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	return true
}

func (f *fixture) servePreviewRisk(w http.ResponseWriter, r *http.Request, path string) bool {
	if !strings.HasPrefix(path, "/admin/risk-control/") {
		return false
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if strings.HasPrefix(path, "/admin/risk-control/users/") && strings.HasSuffix(path, "/unban") && r.Method == http.MethodPost {
		uidText := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/risk-control/users/"), "/unban")
		uid, err := strconv.ParseInt(uidText, 10, 64)
		if err != nil || uid < 1 {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		for i := range f.previewRiskLogs {
			if f.previewRiskLogs[i].UserID != nil && *f.previewRiskLogs[i].UserID == uid {
				f.previewRiskLogs[i].UserState = "active"
				f.previewRiskLogs[i].Banned = false
			}
		}
		officialSuccess(w, struct{}{})
		return true
	}
	if path == "/admin/risk-control/logs" && r.Method == http.MethodGet {
		q := r.URL.Query()
		search := strings.ToLower(strings.TrimSpace(q.Get("search")))
		resultFilter := q.Get("result")
		out := make([]system.RiskLogRow, 0, len(f.previewRiskLogs))
		for _, row := range f.previewRiskLogs {
			if search != "" && !strings.Contains(strings.ToLower(row.Email+row.RequestID+row.Model), search) {
				continue
			}
			if resultFilter == "flagged" && !row.Flagged || resultFilter == "clean" && row.Flagged {
				continue
			}
			out = append(out, row)
		}
		officialSuccess(w, map[string]any{"items": out, "total": len(out), "pages": 1})
		return true
	}
	if path != "/admin/risk-control/config" {
		return false
	}
	if f.previewRisk == nil {
		f.previewRisk = &system.RiskConfigView{Enabled: true, Engine: "openai", Mode: "observe", Model: "omni-moderation-latest", SampleRate: 100,
			AllGroups: true, AutoBan: true, BanThreshold: 5, KeysConfigured: true, BaseURL: "https://example.test/v1", Timeout: 5000, BlockStatus: 403, HitRetention: 30, OtherRetention: 7}
	}
	if r.Method == http.MethodPut && json.NewDecoder(r.Body).Decode(f.previewRisk) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	officialSuccess(w, f.previewRisk)
	return true
}

func (f *fixture) servePreviewUserKeyOperation(w http.ResponseWriter, r *http.Request, path string) bool {
	keyPath, keyOp := strings.CutPrefix(path, "/admin/api-keys/")
	userPath, userOp := strings.CutPrefix(path, "/admin/users/")
	if keyOp && r.Method == http.MethodPut {
		id, err := strconv.ParseInt(keyPath, 10, 64)
		var input struct {
			Group int64 `json:"group_id"`
		}
		if err != nil || json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		f.previewMu.Lock()
		defer f.previewMu.Unlock()
		for user, keys := range f.previewKeys {
			for _, key := range keys {
				if key["id"] != id {
					continue
				}
				index, found := previewEntryIndex(input.Group, previewGroupBase, f.preview.Groups)
				if input.Group != 0 && (!found || f.preview.Groups[index].Status != "active") {
					w.WriteHeader(http.StatusBadRequest)
					return true
				}
				auto := found && f.preview.Groups[index].Private && !slices.Contains(f.previewUserGroups[user], input.Group)
				if auto {
					f.previewUserGroups[user] = append(f.previewUserGroups[user], input.Group)
				}
				if f.previewBindings == nil {
					f.previewBindings = make(map[int64]int64)
				}
				f.previewBindings[id] = input.Group
				officialSuccess(w, map[string]bool{"auto_granted_group_access": auto})
				return true
			}
		}
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if !userOp || r.Method != http.MethodPost || !strings.HasSuffix(userPath, "/replace-group") {
		return false
	}
	user, err := strconv.ParseInt(strings.TrimSuffix(userPath, "/replace-group"), 10, 64)
	var input struct {
		Old int64 `json:"old_group_id"`
		New int64 `json:"new_group_id"`
	}
	if err != nil || json.NewDecoder(r.Body).Decode(&input) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	oldIndex := slices.Index(f.previewUserGroups[user], input.Old)
	newIndex, found := previewEntryIndex(input.New, previewGroupBase, f.preview.Groups)
	if oldIndex < 0 || !found || !f.preview.Groups[newIndex].Private || f.preview.Groups[newIndex].Status != "active" {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	groups := f.previewUserGroups[user]
	f.previewUserGroups[user] = slices.Delete(groups, oldIndex, oldIndex+1)
	if !slices.Contains(f.previewUserGroups[user], input.New) {
		f.previewUserGroups[user] = append(f.previewUserGroups[user], input.New)
	}
	migrated := 0
	for _, key := range f.previewKeys[user] {
		id := key["id"].(int64)
		if f.previewBindings[id] == input.Old {
			f.previewBindings[id] = input.New
			migrated++
		}
	}
	officialSuccess(w, map[string]int{"migrated_keys": migrated})
	return true
}
