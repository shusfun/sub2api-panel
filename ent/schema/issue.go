// 变更类型: 扩展字段
// 权威来源: issues 表按幂等操作号 op 保存每次发码预扣、批次类型与实收、邀请附带余额状态、上游码 ID 与退回结算状态
// 查询方式: 按 op 唯一幂等查询、按 (site_id, code_id) 匹配激活上报、按 bonus_status 检索待处理或失败的邀请余额、按 actor 与主键分页查询发码历史 → Unique(op)、Index(site_id, code_id)、Index(bonus_status)
// 保留期限: 永久（发码对账与预扣结算账本）
// 旧数据: 新增字段均有安全默认值（batch_type=""、unit_received_micros=0、face_value_micros=0、bonus_micros=0、bonus_status=""），site_id 与 bonus_* 可空
// 关联决策: docs/decisions/0017-余额来源账本与按激活记账.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Issue struct{ ent.Schema }

func (Issue) Fields() []ent.Field {
	return []ent.Field{
		field.String("op").Unique(),
		field.Int64("actor").Positive(),
		field.Int64("site_id").Optional().Nillable().Positive(),
		field.String("kind"),
		field.Int64("amount").NonNegative(),
		field.Int64("face_value_micros").Default(0).NonNegative(),
		field.String("batch_type").Default(""),
		field.Int64("unit_received_micros").Default(0).NonNegative(),
		field.Int64("bonus_micros").Default(0).NonNegative(),
		field.String("bonus_status").Default(""),
		field.Int64("bonus_used_by").Optional().Nillable().Positive(),
		field.Int64("bonus_used_at").Optional().Nillable(),
		field.String("bonus_op_id").Default(""),
		field.String("bonus_error").Default(""),
		field.Int64("bonus_credited_at").Optional().Nillable(),
		field.Int64("grant_epoch").NonNegative(),
		field.String("state"),
		field.Int64("code_id").Optional().Nillable().Positive(),
		field.Int64("created").Positive(),
		field.String("trace"),
		field.Bool("refunded").Default(false),
	}
}

func (Issue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "code_id"),
		index.Fields("bonus_status"),
	}
}
