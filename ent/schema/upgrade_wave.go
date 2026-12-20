// 变更类型: 新事实
// 权威来源: upgrade_waves 表保存升级计划的灰度与分批状态、健康闸门结果及每站升级与回滚快照
// 查询方式: 按 (plan_id, wave_index) 唯一查询，按 (status, updated_at) 推进当前批次
// 保留期限: 永久（随升级计划长期保留）
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UpgradeWave struct{ ent.Schema }

func (UpgradeWave) Fields() []ent.Field {
	return []ent.Field{
		field.String("plan_id").NotEmpty(),
		field.Int("wave_index").NonNegative(),
		field.Bool("is_canary").Default(false),
		field.Enum("status").Values("pending", "running", "gate_waiting", "passed", "failed", "paused", "rolled_back").Default("pending"),
		field.Enum("health").Values("pending", "passed", "failed").Default("pending"),
		field.String("health_detail").Default(""),
		field.JSON("sites", json.RawMessage{}).Optional(),
		field.Int64("gate_started_at").Default(0),
		field.Int64("gate_deadline_at").Default(0),
		field.Int64("started_at").Default(0),
		field.Int64("finished_at").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (UpgradeWave) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plan_id", "wave_index").Unique(),
		index.Fields("status", "updated_at"),
	}
}
