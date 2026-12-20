package pool

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/runtimesetting"
	"sub2api-panel/internal/platform"
)

const (
	accountLinkPrefix = "account_link/"
	accountLinkMaxLen = 512
)

// normalizeAccountLink 校验并规范化账号自定义跳转地址。
// 允许空串（清空）、以单个 "/" 开头的相对路径（如 /console），或 http/https 完整地址。
func normalizeAccountLink(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > accountLinkMaxLen || strings.ContainsAny(trimmed, "\r\n\t") {
		return "", platform.Fail(400, "invalid_input")
	}
	if strings.HasPrefix(trimmed, "/") {
		if strings.HasPrefix(trimmed, "//") || strings.Contains(trimmed, "\\") {
			return "", platform.Fail(400, "invalid_input")
		}
		return trimmed, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", platform.Fail(400, "invalid_input")
	}
	return trimmed, nil
}

func accountLinkKey(siteID, id int64) string {
	return accountLinkPrefix + strconv.FormatInt(siteID, 10) + "/" + strconv.FormatInt(id, 10)
}

func (h *handler) applyAccountLinks(ctx context.Context, siteID int64, items []AccountAdminView) {
	if h.s.Database == nil || len(items) == 0 || siteID <= 0 {
		return
	}
	keys := make([]string, 0, len(items))
	byKey := make(map[string][]int, len(items))
	for i := range items {
		k := accountLinkKey(siteID, items[i].ID)
		if _, seen := byKey[k]; !seen {
			keys = append(keys, k)
		}
		byKey[k] = append(byKey[k], i)
	}
	rows, err := h.s.Database.RuntimeSetting.Query().
		Where(runtimesetting.KeyIn(keys...)).
		All(ctx)
	if err != nil {
		return
	}
	for _, row := range rows {
		for _, idx := range byKey[row.Key] {
			items[idx].ConsoleURL = row.Value
		}
	}
}

func (h *handler) saveAccountLink(ctx context.Context, siteID, id int64, raw string) (string, error) {
	normalized, err := normalizeAccountLink(raw)
	if err != nil {
		return "", err
	}
	if h.s.Database == nil || siteID <= 0 {
		return normalized, nil
	}
	key := accountLinkKey(siteID, id)
	if normalized == "" {
		_, err = h.s.Database.RuntimeSetting.Delete().Where(runtimesetting.KeyEQ(key)).Exec(ctx)
		return "", err
	}
	existing, err := h.s.Database.RuntimeSetting.Query().Where(runtimesetting.KeyEQ(key)).Only(ctx)
	if err != nil {
		if !ent.IsNotFound(err) {
			return "", err
		}
		_, err = h.s.Database.RuntimeSetting.Create().
			SetKey(key).
			SetValue(normalized).
			SetUpdated(time.Now().Unix()).
			Save(ctx)
		return normalized, err
	}
	_, err = h.s.Database.RuntimeSetting.UpdateOne(existing).
		SetValue(normalized).
		SetUpdated(time.Now().Unix()).
		Save(ctx)
	return normalized, err
}

func (h *handler) deleteAccountLink(ctx context.Context, siteID, id int64) {
	if h.s.Database == nil || siteID <= 0 {
		return
	}
	_, _ = h.s.Database.RuntimeSetting.Delete().Where(runtimesetting.KeyEQ(accountLinkKey(siteID, id))).Exec(ctx)
}
