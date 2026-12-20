// 变更类型: 规则配置
// 权威来源: operator_roles 表记录中控台固定四类角色（站长/运营/只读/发码员）的元数据与授权动作集
// 查询方式: 按 code 唯一查询角色定义
// 保留期限: 永久（随系统版本同步）
// 旧数据: RC 阶段新增表，仅允许 owner/operator/viewer/issuer 四个枚举角色
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type OperatorRole struct{ ent.Schema }

func (OperatorRole) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("code").Values("owner", "operator", "viewer", "issuer"),
		field.String("name").NotEmpty(),
		field.String("description").Default(""),
		field.Bool("all_sites").Default(false),
		field.JSON("actions", []string{}).Optional(),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (OperatorRole) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("code").Unique(),
	}
}
