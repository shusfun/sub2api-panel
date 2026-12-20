// 变更类型: 新事实
// 权威来源: batch_job_items 表保存批量任务逐站差异、幂等 op_id、Gate 指令引用、执行状态、错误与耗时
// 查询方式: 按 op_id 与 (job_id, site_id) 唯一查询，按 (status, updated_at)、command_id 与 (site_key, status) 跟踪与补发
// 保留期限: 永久（随批量任务长期保留供幂等与审计核对）
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type BatchJobItem struct{ ent.Schema }

func (BatchJobItem) Fields() []ent.Field {
	return []ent.Field{
		field.String("job_id").NotEmpty(),
		field.String("op_id").Unique().NotEmpty(),
		field.Int64("site_id").Positive(),
		field.String("site_key").NotEmpty(),
		field.String("site_name").Default(""),
		field.String("device_id").Default(""),
		field.String("command_id").Default(""),
		field.JSON("changes", json.RawMessage{}).Optional(),
		field.String("skip_reason").Default(""),
		field.Enum("status").Values("planned", "skipped", "queued", "running", "succeeded", "failed", "waiting_gate").Default("planned"),
		field.String("error").Default(""),
		field.Int("attempts").Default(0).NonNegative(),
		field.Int64("duration_ms").Optional().Nillable(),
		field.Int64("started_at").Default(0),
		field.Int64("finished_at").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (BatchJobItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("job_id", "site_id").Unique(),
		index.Fields("status", "updated_at"),
		index.Fields("command_id"),
		index.Fields("site_key", "status"),
	}
}
