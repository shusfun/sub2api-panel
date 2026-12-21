// 变更类型: 新事实
// 权威来源: balance_source_ledger 表是余额码激活、管理员调余额、优惠码赠送与邀请附带余额的唯一只追加来源账本
// 查询方式: 按 event_key 幂等去重、按 (site_id, occurred_at) 统计周期收入与让利、按 (site_id, ref_table, ref_id) 关联官方对象、按 (entry_type, occurred_at) 分类汇总 → Unique(event_key)、Index(site_id, occurred_at)、Index(site_id, ref_table, ref_id)、Index(entry_type, occurred_at)
// 保留期限: 永久（只追加财务账本，更正靠冲销条目）
// 旧数据: 新增表，历史未登记余额变动在 Gate 采集激活时按 unregistered=true 入账
// 关联决策: docs/decisions/0017-余额来源账本与按激活记账.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type BalanceSourceLedger struct{ ent.Schema }

func (BalanceSourceLedger) Fields() []ent.Field {
	return []ent.Field{
		field.String("event_key").Unique(),
		field.Int64("site_id").Positive(),
		field.String("source_kind"),
		field.String("entry_type"),
		field.String("ref_table").Default(""),
		field.Int64("ref_id").Optional().Nillable().Positive(),
		field.String("op_id").Default(""),
		field.Int64("actor_id").Optional().Nillable().Positive(),
		field.Int64("target_user_id").Optional().Nillable().Positive(),
		field.Int64("face_value_micros"),
		field.Int64("received_micros"),
		field.Int64("concession_micros"),
		field.Bool("unregistered").Default(false),
		field.String("notes").Default(""),
		field.Int64("occurred_at").Positive(),
		field.Int64("created_at").Positive(),
	}
}

func (BalanceSourceLedger) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "occurred_at"),
		index.Fields("site_id", "ref_table", "ref_id"),
		index.Fields("entry_type", "occurred_at"),
	}
}
