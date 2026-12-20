package patrolplugin

import "sub2api-panel/internal/pluginrt"

const (
	PatrolPluginID = "patrol-adaptive"
)

func init() {
	pluginrt.Register(pluginrt.Manifest{
		ID:          PatrolPluginID,
		Name:        "流量门控智能渠道巡检",
		Description: "按滑动窗口内真实活跃用户数自适应唤醒分组巡检，闲时零 Token 消耗。",
		Category:    "observability",
		DefaultOn:   true,
		Settings: []pluginrt.Setting{
			{Key: "retention_days", Title: "巡检记录保留天数", Description: "到期自动按时间索引清理历史记录。", Kind: "int", Default: 30, Min: 1, Max: 180},
		},
		Apply: func(c *pluginrt.Ctx) error {
			c.Note("活跃门控调度已就绪")
			return nil
		},
	})
}
