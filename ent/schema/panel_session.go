// 变更类型: 新事实
// 权威来源: panel_sessions 表持久化保存中控台操作者浏览器登录会话、滑动过期与绝对过期时间及设备信息，不再保存上游令牌
// 查询方式: 按 token_hash 唯一查询会话，按 (operator_id, revoked_at, expires_at) 查询当前操作者活跃设备列表
// 保留期限: 撤销或过期后由后台或创建会话时清理超过 30 天的历史记录
// 旧数据: RC 阶段改为只绑定 operator_id，移除 user_id 与 creds_enc，升级后操作者重新登录
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PanelSession struct{ ent.Schema }

func (PanelSession) Fields() []ent.Field {
	return []ent.Field{
		field.String("token_hash").Unique().NotEmpty(),
		field.Int64("operator_id").Positive(),
		field.String("csrf_token").NotEmpty(),
		field.String("device_label").Default("Browser"),
		field.String("ip").Default(""),
		field.String("user_agent").Default(""),
		field.Bool("remember").Default(false),
		field.Int("ttl_seconds").Positive(),
		field.Int64("created_at").Positive(),
		field.Int64("last_seen_at").Positive(),
		field.Int64("expires_at").Positive(),
		field.Int64("absolute_expires_at").Positive(),
		field.Int64("revoked_at").Default(0),
	}
}

func (PanelSession) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_id", "revoked_at", "expires_at"),
		index.Fields("expires_at"),
	}
}
