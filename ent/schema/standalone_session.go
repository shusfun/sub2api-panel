// 变更类型: 新事实
// 权威来源: standalone_sessions 表持久化保存单站模式下官方站点账号（管理员与终端用户）的浏览器会话、身份摘要及 AES-256-GCM 密封后的官方访问/刷新令牌
// 查询方式: 按 token_hash 唯一查询会话，按 (official_user_id, revoked_at, expires_at) 查询当前用户活跃设备列表，按 expires_at 清理过期记录
// 保留期限: 撤销或过期后由创建会话时的有界清理删除超过 30 天的历史记录
// 旧数据: RC 阶段新增表，与多站 panel_sessions 分表，无历史数据迁移
// 关联决策: docs/decisions/0015-单站部署由面板整体接管官方面板.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type StandaloneSession struct{ ent.Schema }

func (StandaloneSession) Fields() []ent.Field {
	return []ent.Field{
		field.String("token_hash").Unique().NotEmpty(),
		field.Int64("official_user_id").Positive(),
		field.Enum("official_role").Values("admin", "user"),
		field.String("email").Default(""),
		field.String("username").Default(""),
		field.String("display_name").Default(""),
		field.String("csrf_token").NotEmpty(),
		field.String("creds_enc").NotEmpty(),
		field.Int64("access_expires_at").Default(0),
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

func (StandaloneSession) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("official_user_id", "revoked_at", "expires_at"),
		index.Fields("expires_at"),
	}
}
