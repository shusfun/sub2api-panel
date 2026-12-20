// 变更类型: 新事实
// 权威来源: site_api_keys 表保存各站点 Gate 增量上报的 API Key 目录当前快照（严禁保存任何明文字段，仅保留前缀与掩码）
// 查询方式: 按 (site_id, key_id) 唯一 upsert，按 (site_id, updated_at) 与 (site_id, user_id) 筛选 Key 列表
// 保留期限: 永久（仅保存当前快照）
// 旧数据: RC 阶段新增表，站点 Gate 首次同步前为空
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SiteAPIKey struct{ ent.Schema }

func (SiteAPIKey) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("key_id").Positive(),
		field.Int64("user_id").Positive(),
		field.String("name").Default(""),
		field.String("prefix").Default(""),
		field.String("mask").Default(""),
		field.Int64("group_id").Optional().Nillable(),
		field.String("status").Default(""),
		field.Int64("quota_micros").Default(0),
		field.Int64("quota_used_micros").Default(0),
		field.Int64("expires_at").Optional().Nillable(),
		field.Int64("updated_at").Positive(),
	}
}

func (SiteAPIKey) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "key_id").Unique(),
		index.Fields("site_id", "updated_at"),
		index.Fields("site_id", "user_id"),
	}
}
