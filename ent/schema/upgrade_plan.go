// 变更类型: 新事实
// 权威来源: upgrade_plans 表保存官方 Sub2API 版本升级计划、目标摘要、支持范围与推进状态
// 查询方式: 按 plan_id 唯一查询，按 (status, updated_at) 由带租约锁的编排器扫描推进
// 保留期限: 永久（升级发布与回滚审计事实）
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UpgradePlan struct{ ent.Schema }

func (UpgradePlan) Fields() []ent.Field {
	return []ent.Field{
		field.String("plan_id").Unique().NotEmpty(),
		field.String("repo").NotEmpty().Default("Wei-Shaw/sub2api"),
		field.String("version").NotEmpty(),
		field.String("asset_name").Default(""),
		field.String("asset_url").Default(""),
		field.String("asset_sha256").Default(""),
		field.String("min_supported").NotEmpty(),
		field.Enum("status").Values("planned", "running", "paused", "completed", "failed", "rolled_back").Default("planned"),
		field.String("pause_reason").Default(""),
		field.Int("current_wave").Default(0).NonNegative(),
		field.Int64("created_by").Default(0).NonNegative(),
		field.String("created_by_email").Default(""),
		field.Int64("started_at").Default(0),
		field.Int64("finished_at").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (UpgradePlan) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("status", "updated_at"),
		index.Fields("created_at"),
	}
}
