// 变更类型: 新事实
// 权威来源: suppliers 表保存中控台维护的上游供应商主数据（按 host 主机名跨站归并中转与官号月费信息）
// 查询方式: 按 host 唯一查询与 upsert
// 保留期限: 永久（随供应商维护更新）
// 旧数据: RC 阶段新增表，官号月费与账单日可空表示未知或未配置
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

type Supplier struct{ ent.Schema }

func (Supplier) Fields() []ent.Field {
	return []ent.Field{
		field.String("host").Unique().NotEmpty(),
		field.String("display_name").Default(""),
		field.Enum("kind").Values("relay", "official"),
		field.Int64("monthly_fee_micros").Optional().Nillable(),
		field.Int("billing_day").Optional().Nillable().Min(1).Max(31),
		field.String("note").Default(""),
		field.Int64("updated_at").Positive(),
	}
}
