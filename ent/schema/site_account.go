// 变更类型: 新事实
// 权威来源: site_accounts 表保存各站点 Gate 增量上报的上游账号目录当前快照（不含密钥与原始 extra，仅存 upstream_host 主机名）
// 查询方式: 按 (site_id, account_id) 唯一 upsert，按 (site_id, updated_at) 与 upstream_host 筛选跨站账号
// 保留期限: 永久（仅保存当前快照）
// 旧数据: RC 阶段新增表，站点 Gate 首次同步前为空
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SiteAccount struct{ ent.Schema }

func (SiteAccount) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("account_id").Positive(),
		field.String("name").Default(""),
		field.String("platform").Default(""),
		field.String("account_type").Default(""),
		field.Bool("official").Default(false),
		field.String("status").Default(""),
		field.Bool("schedulable").Default(false),
		field.Int("priority").Default(0),
		field.Int("concurrency").Default(0),
		field.Int64("rate_micros").Default(1_000_000),
		field.Int64("upstream_rate_micros").Optional().Nillable(),
		field.Bool("rate_sync_enabled").Default(false),
		field.String("upstream_host").Optional().Nillable(),
		field.Int64("site_updated_at").Default(0),
		field.Int64("updated_at").Positive(),
	}
}

func (SiteAccount) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "account_id").Unique(),
		index.Fields("site_id", "updated_at"),
		index.Fields("upstream_host"),
	}
}
