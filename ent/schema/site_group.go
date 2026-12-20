// 变更类型: 新事实
// 权威来源: site_groups 表保存各站点 Gate 增量上报的分组目录当前快照与售价倍率
// 查询方式: 按 (site_id, group_id) 唯一 upsert，按 (site_id, updated_at) 筛选分组列表
// 保留期限: 永久（仅保存当前快照）
// 旧数据: RC 阶段新增表，站点 Gate 首次同步前为空
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SiteGroup struct{ ent.Schema }

func (SiteGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("group_id").Positive(),
		field.String("name").Default(""),
		field.String("platform").Default(""),
		field.Int64("rate_micros").Default(1_000_000),
		field.String("status").Default(""),
		field.Bool("is_private").Default(false),
		field.Int64("updated_at").Positive(),
	}
}

func (SiteGroup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "group_id").Unique(),
		index.Fields("site_id", "updated_at"),
	}
}
