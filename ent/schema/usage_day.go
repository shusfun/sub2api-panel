// 变更类型: 新事实
// 权威来源: usage_days 表保存由 usage_hours / usage_key_hours 按中心配置时区本地日期滚动聚合的日汇总（account/key 双维度）
// 查询方式: 按 (site_id, day, dimension, ref_id, model) 唯一幂等 upsert，按 (site_id, day) 查询历史趋势与利润报表
// 保留期限: 永久（小时汇总 95 天清理后仍保留日级对账与经营报表依据）
// 旧数据: RC 阶段新增表，由小时汇总幂等滚动生成
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UsageDay struct{ ent.Schema }

func (UsageDay) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.String("day").NotEmpty(),
		field.Enum("dimension").Values("account", "key"),
		field.Int64("ref_id").NonNegative().Default(0),
		field.String("model").Default(""),
		field.Int64("requests").NonNegative().Default(0),
		field.Int64("input_tokens").NonNegative().Default(0),
		field.Int64("output_tokens").NonNegative().Default(0),
		field.Int64("cache_read_tokens").NonNegative().Default(0),
		field.Int64("cache_write_tokens").NonNegative().Default(0),
		field.Int64("std_micros").Default(0),
		field.Int64("actual_micros").Default(0),
		field.Int64("account_cost_micros").Default(0),
		field.Int64("updated_at").Positive(),
	}
}

func (UsageDay) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "day", "dimension", "ref_id", "model").Unique(),
		index.Fields("site_id", "day"),
	}
}
