// 变更类型: 新事实
// 权威来源: site_template_bindings 表记录每个站点当前绑定的配置模板与最近下发版本
// 查询方式: 按 site_key 唯一查询，按 template_id 统计绑定站点数
// 保留期限: 随站点长期保留，换绑时更新并记录审计
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SiteTemplateBinding struct{ ent.Schema }

func (SiteTemplateBinding) Fields() []ent.Field {
	return []ent.Field{
		field.String("site_key").Unique().NotEmpty(),
		field.Int64("template_id").Positive(),
		field.Int("applied_version").Default(0).NonNegative(),
		field.Int64("applied_at").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (SiteTemplateBinding) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("template_id"),
	}
}
