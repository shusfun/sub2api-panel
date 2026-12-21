// 变更类型: 新事实
// 权威来源: payment_hours 表保存由站点 Gate 从官方 payment_orders 按 (updated_at, id) 增量采集后上报的「站点 × UTC 整点」汇总（金额全部为 int64 微单位 1e-6，原始订单不离开站点）
// 查询方式: 按 (site_id, hour) 唯一幂等 upsert，按 (site_id, hour) 范围在中心配置时区下滚动聚合至 payment_days
// 保留期限: 永久（财务对账与跨时区重算依据）
// 旧数据: RC 阶段新增表，由 Gate 采集器首次同步后填充；缺失小时/站点返回空态
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentHour holds one site's UTC hourly payment order aggregate computed by Gate.
// Center rolls PaymentHour rows into PaymentDay using the center's configured timezone.
type PaymentHour struct{ ent.Schema }

func (PaymentHour) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("hour").Positive(),
		field.Int64("amount_micros").Default(0),
		field.Int64("bonus_amount_micros").Default(0),
		field.Int64("pay_amount_micros").Default(0),
		field.Int64("refund_amount_micros").Default(0),
		field.Int64("order_count").NonNegative().Default(0),
		field.JSON("payment_methods", []PaymentMethodDayJSON{}).Default([]PaymentMethodDayJSON{}),
		field.JSON("users", []PaymentTopUserDayJSON{}).Default([]PaymentTopUserDayJSON{}),
		field.Int64("updated_at").Positive(),
	}
}

func (PaymentHour) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "hour").Unique(),
		index.Fields("hour"),
	}
}
