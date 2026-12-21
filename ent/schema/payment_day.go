// 变更类型: 新事实
// 权威来源: payment_days 表保存由站点 Gate 从官方 payment_orders 按 (updated_at, id) 增量采集后上报的「站点 × 日」汇总（金额全部为 int64 微单位 1e-6，原始订单不离开站点）
// 查询方式: 按 (site_id, day) 唯一幂等 upsert，按 day 与 site_id 范围汇总支付看板
// 保留期限: 永久（财务对账日汇总）
// 旧数据: RC 阶段新增表，由 Gate 采集器首次同步后填充；缺失日期/站点返回空态或未知
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentMethodDayJSON stores a payment method's daily credited/bonus/paid totals in micros.
type PaymentMethodDayJSON struct {
	Type              string `json:"type"`
	AmountMicros      int64  `json:"amount_micros"`
	BonusAmountMicros int64  `json:"bonus_amount_micros"`
	PayAmountMicros   int64  `json:"pay_amount_micros"`
	Count             int64  `json:"count"`
}

// PaymentTopUserDayJSON stores one top user's daily credited total in micros (no raw email).
type PaymentTopUserDayJSON struct {
	UserID       int64 `json:"user_id"`
	AmountMicros int64 `json:"amount_micros"`
	Count        int64 `json:"count"`
}

// PaymentDay holds one site's daily payment order aggregate computed by Gate.
type PaymentDay struct{ ent.Schema }

func (PaymentDay) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.String("day").NotEmpty(),
		field.Int64("amount_micros").Default(0),
		field.Int64("bonus_amount_micros").Default(0),
		field.Int64("pay_amount_micros").Default(0),
		field.Int64("refund_amount_micros").Default(0),
		field.Int64("order_count").NonNegative().Default(0),
		field.JSON("payment_methods", []PaymentMethodDayJSON{}).Default([]PaymentMethodDayJSON{}),
		field.JSON("top_users", []PaymentTopUserDayJSON{}).Default([]PaymentTopUserDayJSON{}),
		field.Int64("updated_at").Positive(),
	}
}

func (PaymentDay) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "day").Unique(),
		index.Fields("day"),
	}
}
