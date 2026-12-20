// 变更类型: 新事实
// 权威来源: site_account_groups 表保存各站点 Gate 上报的上游账号与分组关联及分组内优先级快照
// 查询方式: 按 (site_id, account_id, group_id) 唯一 upsert，按 (site_id, updated_at) 筛选变更
// 保留期限: 永久（仅保存当前快照）
// 旧数据: RC 阶段新增表，站点 Gate 首次同步前为空
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SiteAccountGroup struct{ ent.Schema }

func (SiteAccountGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("account_id").Positive(),
		field.Int64("group_id").Positive(),
		field.Int("priority").Default(0),
		field.Int64("updated_at").Positive(),
	}
}

func (SiteAccountGroup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "account_id", "group_id").Unique(),
		index.Fields("site_id", "updated_at"),
	}
}
