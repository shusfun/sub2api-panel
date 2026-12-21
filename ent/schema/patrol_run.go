// 变更类型: 新事实（按站点隔离，延续 ADR 0002 流量门控账本模型）
// 权威来源: patrol_runs 表为只追加的分站分组/账号巡检与低峰免检事实账本
// 查询方式: 按 (site_id, policy_id, created_at DESC) 与 (site_id, group_id, created_at DESC) 取最近 60 次历史柱状条，按 created_at 清理过期记录 → Index(site_id, policy_id, created_at), Index(site_id, group_id, created_at), Index(policy_id, created_at), Index(created_at)
// 保留期限: 默认 30 天后由后台巡检协程按 created_at 自动清理
// 旧数据: RC 阶段迁移时删除没有站点的旧记录（不做猜测性回填）
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PatrolRun struct{ ent.Schema }

func (PatrolRun) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int("policy_id").Optional().Nillable(),
		field.Int64("group_id").NonNegative().Default(0),
		field.String("group_name").Default(""),
		field.Int64("account_id").NonNegative().Default(0),
		field.String("account_name").Default(""),
		field.String("trigger").Default("scheduled"), // scheduled | peak | recheck | manual | idle_skip | budget_fuse | site_offline
		field.String("verdict").Default("unknown"),   // ok | degraded | failed | skipped_idle
		field.String("engine").Default(""),
		field.String("model").Default(""),
		field.String("effort").Default(""),
		field.Int("active_users").Default(0).NonNegative(),
		field.Int64("window_requests").Default(0).NonNegative(),
		field.Int64("duration_ms").Default(0).NonNegative(),
		field.Int64("ttft_ms").Default(0).NonNegative(),
		field.Int64("input_tokens").Default(0).NonNegative(),
		field.Int64("output_tokens").Default(0).NonNegative(),
		field.Int64("reasoning_tokens").Default(0).NonNegative(),
		field.Int64("cached_tokens").Default(0).NonNegative(),
		field.Int64("estimated_micros").Default(0).NonNegative(),
		field.Float("confidence").Optional().Nillable(),
		field.String("predicted_model").Default(""),
		field.String("summary").Default(""),
		field.String("reply_excerpt").Default(""),
		field.Time("created_at").Immutable(),
	}
}

func (PatrolRun) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "policy_id", "created_at"),
		index.Fields("site_id", "group_id", "created_at"),
		index.Fields("policy_id", "created_at"),
		index.Fields("created_at"),
	}
}
