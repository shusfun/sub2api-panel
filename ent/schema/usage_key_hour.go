// 变更类型: 新事实
// 权威来源: usage_key_hours 表保存站点 Gate 上报的按 UTC 整点、API Key 与模型聚合的用量与金额微单位汇总
// 查询方式: 按 (site_id, hour, key_id, model) 唯一幂等 upsert，按 (site_id, hour) 聚合 Key 用途收入与日汇总滚动，按 hour 分批清理
// 保留期限: 保留 95 天，超期由后台清理任务按 hour 分批删除
// 旧数据: RC 阶段新增表，不保存原始逐笔 usage_logs 或 Key 明文
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UsageKeyHour struct{ ent.Schema }

func (UsageKeyHour) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("hour").Positive(),
		field.Int64("key_id").NonNegative().Default(0),
		field.String("model").Default(""),
		field.Int64("requests").NonNegative().Default(0),
		field.Int64("input_tokens").NonNegative().Default(0),
		field.Int64("output_tokens").NonNegative().Default(0),
		field.Int64("cache_read_tokens").NonNegative().Default(0),
		field.Int64("cache_write_tokens").NonNegative().Default(0),
		field.Int64("std_micros").Default(0),
		field.Int64("actual_micros").Default(0),
		field.Int64("account_cost_micros").Default(0),
		field.Bool("sealed").Default(false),
		field.Int64("updated_at").Positive(),
	}
}

func (UsageKeyHour) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "hour", "key_id", "model").Unique(),
		index.Fields("site_id", "hour"),
		index.Fields("hour"),
	}
}
