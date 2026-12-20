// 变更类型: 新事实
// 权威来源: config_templates 表保存多站配置模板的期望配置白名单字段与乐观锁版本号
// 查询方式: 按 name 唯一查询，按 updated_at 倒序列表展示
// 保留期限: 永久（运维配置事实，变更经版本递增与审计记录）
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type ConfigTemplate struct{ ent.Schema }

func (ConfigTemplate) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").Unique().NotEmpty(),
		field.String("description").Default(""),
		field.Int("version").Default(1).Positive(),
		field.JSON("config", map[string]any{}).Optional(),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (ConfigTemplate) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("updated_at"),
	}
}
