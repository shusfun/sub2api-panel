// 变更类型: 新事实
// 权威来源: site_users 表保存各站点 Gate 增量上报的用户目录当前快照（不含密码哈希、TOTP 密钥与认证令牌）
// 查询方式: 按 (site_id, user_id) 唯一 upsert，按 (site_id, updated_at) 与 email 筛选跨站用户列表
// 保留期限: 永久（仅保存当前快照，软删由 deleted 字段标记）
// 旧数据: RC 阶段新增表，站点 Gate 首次同步前为空
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SiteUser struct{ ent.Schema }

func (SiteUser) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("user_id").Positive(),
		field.String("email").Default(""),
		field.String("username").Default(""),
		field.String("role").Default("user"),
		field.Int64("balance_micros").Default(0),
		field.String("status").Default(""),
		field.Int("concurrency").Default(0),
		field.Int64("site_updated_at").Default(0),
		field.Bool("deleted").Default(false),
		field.Int64("updated_at").Positive(),
	}
}

func (SiteUser) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "user_id").Unique(),
		index.Fields("site_id", "updated_at"),
		index.Fields("email"),
	}
}
