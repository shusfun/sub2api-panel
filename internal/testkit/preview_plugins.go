package testkit

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type previewPluginItem struct {
	ID              int64
	PluginKey       string
	Name            string
	Version         string
	Description     string
	Author          string
	BinarySHA256    string
	SignatureStatus string
	State           string
	LastError       string
	InstalledAt     string
	EnabledAt       *string
	UpdatedAt       string
	HasUI           bool
	RolloutPercent  int
	Healthy         bool
	RuntimeMessage  string
	Compatible      bool
	Tested          bool
	CompatStatus    string
	CompatMessage   string
	Config          map[string]any
}

var (
	previewPluginMu     sync.Mutex
	previewPluginsState map[string][]previewPluginItem
	previewPluginNextID int64 = 10
)

func seedPreviewPluginsLocked() []previewPluginItem {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC).Format(time.RFC3339)
	enabledAt := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	return []previewPluginItem{
		{
			ID:              1,
			PluginKey:       "openai.edge-transport",
			Name:            "OpenAI 边缘出站传输",
			Version:         "1.4.2",
			Description:     "通过自定义边缘代理链路转发 OpenAI OAuth 请求，内置熔断与头部注入。",
			Author:          "Sub2API Core",
			BinarySHA256:    "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce",
			SignatureStatus: "trusted",
			State:           "enabled",
			InstalledAt:     now,
			EnabledAt:       &enabledAt,
			UpdatedAt:       enabledAt,
			HasUI:           true,
			RolloutPercent:  80,
			Healthy:         true,
			RuntimeMessage:  "边缘通道就绪，平均握手 28ms",
			Compatible:      true,
			Tested:          true,
			CompatStatus:    "compatible",
			CompatMessage:   "已通过 Sub2API 0.2.30 兼容性测试",
			Config: map[string]any{
				"endpoint":   "https://edge-gateway.example.net/v1",
				"timeout_ms": 8000,
				"api_key":    "sk-edge-preview-secret-do-not-expose",
				"auth": map[string]any{
					"mode":          "bearer",
					"client_secret": "cs-preview-hidden-value",
				},
				"headers": []any{
					map[string]any{"name": "Authorization", "value": "Bearer tok-preview-secret"},
					map[string]any{"name": "X-Edge-Region", "value": "ap-east-1"},
				},
				"config_schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"endpoint":   map[string]any{"type": "string", "title": "边缘节点地址"},
						"timeout_ms": map[string]any{"type": "integer", "title": "超时（毫秒）"},
						"api_key":    map[string]any{"type": "string", "title": "边缘 API Key", "format": "password"},
					},
				},
			},
		},
		{
			ID:              2,
			PluginKey:       "openai.canary-header",
			Name:            "OpenAI 灰度请求头适配器",
			Version:         "0.9.0",
			Description:     "为灰度账号注入实验性请求头，当前尚未在当前版本完成全量验证。",
			Author:          "Community Labs",
			BinarySHA256:    "ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d",
			SignatureStatus: "unsigned",
			State:           "disabled",
			InstalledAt:     now,
			UpdatedAt:       now,
			HasUI:           false,
			RolloutPercent:  0,
			Healthy:         false,
			RuntimeMessage:  "插件未运行",
			Compatible:      true,
			Tested:          false,
			CompatStatus:    "untested",
			CompatMessage:   "未在当前 Sub2API 版本测试，启用需确认风险",
			Config: map[string]any{
				"enabled_header": "X-Canary-Route",
				"sample_rate":    10,
			},
		},
	}
}

func previewPluginsListLocked() []previewPluginItem {
	if previewPluginsState == nil {
		previewPluginsState = map[string][]previewPluginItem{}
	}
	if _, ok := previewPluginsState["default"]; !ok {
		previewPluginsState["default"] = seedPreviewPluginsLocked()
	}
	return previewPluginsState["default"]
}

func (p previewPluginItem) toOfficialJSON() map[string]any {
	uiEntry := ""
	if p.HasUI {
		uiEntry = "ui/index.html"
	}
	return map[string]any{
		"id":               p.ID,
		"plugin_key":       p.PluginKey,
		"name":             p.Name,
		"version":          p.Version,
		"description":      p.Description,
		"author":           p.Author,
		"binary_sha256":    p.BinarySHA256,
		"signature_status": p.SignatureStatus,
		"state":            p.State,
		"last_error":       p.LastError,
		"installed_by":     1,
		"installed_at":     p.InstalledAt,
		"enabled_at":       p.EnabledAt,
		"updated_at":       p.UpdatedAt,
		"manifest": map[string]any{
			"schema_version": 1,
			"id":             p.PluginKey,
			"name":           p.Name,
			"version":        p.Version,
			"description":    p.Description,
			"author":         p.Author,
			"requires": map[string]any{
				"sub2api":                     ">=0.2.22",
				"recommended_sub2api_version": "0.2.30",
				"tested_sub2api_versions":     []string{"0.2.22", "0.2.30"},
				"plugin_protocol":             1,
				"transport_api":               1,
				"ui_bridge":                   1,
			},
			"capabilities": []any{
				map[string]any{
					"id":           "openai.oauth.outbound_transport.v1",
					"platform":     "openai",
					"account_type": "oauth",
				},
			},
			"runtimes": map[string]any{"linux-amd64": map[string]any{"path": "bin/plugin"}},
			"files":    map[string]any{"bin/plugin": p.BinarySHA256},
			"ui":       map[string]any{"entrypoint": uiEntry},
		},
		"bindings": []any{
			map[string]any{
				"id":              p.ID*10 + 1,
				"plugin_id":       p.ID,
				"capability":      "openai.oauth.outbound_transport.v1",
				"platform":        "openai",
				"account_type":    "oauth",
				"enabled":         p.State == "enabled",
				"rollout_percent": p.RolloutPercent,
			},
		},
		"compatibility": map[string]any{
			"compatible":                  p.Compatible,
			"tested":                      p.Tested,
			"status":                      p.CompatStatus,
			"message":                     p.CompatMessage,
			"current_sub2api_version":     "0.2.30",
			"required_sub2api_version":    ">=0.2.22",
			"recommended_sub2api_version": "0.2.30",
			"plugin_protocol":             1,
			"transport_api":               1,
			"ui_bridge":                   1,
		},
		"runtime_healthy": p.Healthy,
		"runtime_message": p.RuntimeMessage,
	}
}

func (f *fixture) servePreviewPlugins(w http.ResponseWriter, r *http.Request, path string) bool {
	if path != "/admin/plugins" && !strings.HasPrefix(path, "/admin/plugins/") {
		return false
	}
	previewPluginMu.Lock()
	defer previewPluginMu.Unlock()
	list := previewPluginsListLocked()

	if path == "/admin/plugins" && r.Method == http.MethodGet {
		out := make([]any, 0, len(list))
		for _, item := range list {
			out = append(out, item.toOfficialJSON())
		}
		officialSuccess(w, out)
		return true
	}
	if path == "/admin/plugins/upload" && r.Method == http.MethodPost {
		file, header, err := r.FormFile("plugin")
		if err != nil || header == nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "missing plugin file")
			return true
		}
		defer file.Close()
		_, _ = io.ReadAll(io.LimitReader(file, 4<<20))
		previewPluginNextID++
		now := time.Now().UTC().Format(time.RFC3339)
		name := strings.TrimSuffix(header.Filename, ".s2plugin")
		item := previewPluginItem{
			ID:              previewPluginNextID,
			PluginKey:       "custom." + strconv.FormatInt(previewPluginNextID, 10),
			Name:            name,
			Version:         "1.0.0",
			Description:     "通过预览面板上传的模拟插件包",
			Author:          "Operator Upload",
			BinarySHA256:    strings.Repeat("a", 64),
			SignatureStatus: "unsigned",
			State:           "disabled",
			InstalledAt:     now,
			UpdatedAt:       now,
			HasUI:           false,
			RolloutPercent:  0,
			Healthy:         false,
			RuntimeMessage:  "插件未运行",
			Compatible:      true,
			Tested:          false,
			CompatStatus:    "untested",
			CompatMessage:   "新上传插件尚未完成兼容性验证",
			Config:          map[string]any{"enabled": true},
		}
		previewPluginsState["default"] = append(list, item)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": item.toOfficialJSON()})
		return true
	}

	rest := strings.TrimPrefix(path, "/admin/plugins/")
	idStr, sub, _ := strings.Cut(rest, "/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid plugin id")
		return true
	}
	idx := -1
	for i := range list {
		if list[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		officialFail(w, http.StatusNotFound, "NOT_FOUND", "plugin not found")
		return true
	}
	item := &list[idx]

	switch {
	case sub == "" && r.Method == http.MethodGet:
		officialSuccess(w, item.toOfficialJSON())
	case sub == "" && r.Method == http.MethodDelete:
		previewPluginsState["default"] = append(list[:idx], list[idx+1:]...)
		officialSuccess(w, map[string]any{"message": "插件已卸载"})
	case sub == "enable" && r.Method == http.MethodPost:
		var in struct {
			AcceptUntested bool `json:"accept_untested"`
			RolloutPercent int  `json:"rollout_percent"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.RolloutPercent < 0 || in.RolloutPercent > 100 {
			in.RolloutPercent = 100
		}
		now := time.Now().UTC().Format(time.RFC3339)
		item.State = "enabled"
		item.EnabledAt = &now
		item.UpdatedAt = now
		item.RolloutPercent = in.RolloutPercent
		item.Healthy = true
		item.RuntimeMessage = "运行正常"
		officialSuccess(w, item.toOfficialJSON())
	case sub == "disable" && r.Method == http.MethodPost:
		item.State = "disabled"
		item.RolloutPercent = 0
		item.Healthy = false
		item.RuntimeMessage = "插件未运行"
		item.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, item.toOfficialJSON())
	case sub == "config" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(item.Config)
	case sub == "config" && r.Method == http.MethodPut:
		var next map[string]any
		if json.NewDecoder(r.Body).Decode(&next) != nil || next == nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid config")
			return true
		}
		item.Config = next
		item.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(item.Config)
	case sub == "test" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"success": true, "message": "连接测试通过，响应正常", "latency_ms": 28})
	case sub == "status" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{"healthy": item.Healthy, "message": item.RuntimeMessage})
	case sub == "ui-session" && r.Method == http.MethodPost:
		var b [16]byte
		_, _ = rand.Read(b[:])
		tok := hex.EncodeToString(b[:])
		officialSuccess(w, map[string]any{
			"url":               "/api/v1/plugin-ui/" + tok + "/index.html#bridge_token=" + tok,
			"bridge_token":      tok,
			"ui_bridge_version": 1,
			"expires_at":        time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339),
		})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	return true
}
