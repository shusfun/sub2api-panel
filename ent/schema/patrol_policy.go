// 变更类型: 扩展事实（按站点隔离 + 加密存储巡检密钥，延续 ADR 0002 流量门控模型）
// 权威来源: patrol_policies 表保存各站点独立的智能巡检计划（支持同一站点同一渠道或上游账号配置多条不同模型/引擎计划）
// 查询方式: 按主键 id 唯一操作、按 (site_id, enabled, next_check_at) 与 (enabled, next_check_at) 调度、按 (site_id, target_type, group_id/account_id) 归属查询、按 (site_id, public_visible) 筛选公开看板
// 保留期限: 永久（随管理员删除巡检计划）
// 旧数据: RC 阶段迁移时删除没有站点的旧策略，并清空旧明文巡检密钥（不猜测性回填，要求重新创建/填写）
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PatrolPolicy struct{ ent.Schema }

func (PatrolPolicy) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.String("name").Default(""),
		field.String("target_type").Default("group"), // group | account
		field.Int64("group_id").NonNegative().Default(0),
		field.String("group_name").Default(""),
		field.Int64("account_id").NonNegative().Default(0),
		field.String("account_name").Default(""),
		field.String("platform").Default(""),
		field.Float("rate_multiplier").Default(1),
		field.Bool("enabled").Default(true),
		field.Bool("public_visible").Default(true),
		field.Bool("active_only").Default(true),
		field.String("engine").Default("lmfpd"), // lmfpd | gpt-relay-inspector | template | custom
		field.Int64("template_id").Optional().Nillable(),
		field.String("model").Default(""),
		field.String("protocol").Default("responses"), // responses | chat_completions | messages
		field.String("effort").Default(""),
		field.String("inspector_preset").Default("fast"),
		field.String("patrol_api_key_enc").Default("").Sensitive(),
		field.Int("window_minutes").Default(15).Positive(),
		field.Int("min_active_users").Default(3).NonNegative(),
		field.Int("min_window_requests").Default(15).NonNegative(),
		field.Int("peak_active_users").Default(15).NonNegative(),
		field.Int("interval_minutes").Default(30).Positive(),
		field.Int("peak_interval_minutes").Default(15).Positive(),
		field.Int("recheck_minutes").Default(5).Positive(),
		field.Int64("daily_token_limit").Default(300000).NonNegative(),
		field.Int64("daily_budget_cents").Default(200).NonNegative(),
		field.Int64("next_check_at").Default(0),
		field.Int64("updated_at").Positive(),
	}
}

func (PatrolPolicy) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "enabled", "next_check_at"),
		index.Fields("enabled", "next_check_at"),
		index.Fields("site_id", "public_visible"),
		index.Fields("site_id", "target_type", "group_id"),
		index.Fields("site_id", "target_type", "account_id"),
	}
}
