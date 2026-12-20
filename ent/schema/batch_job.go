// 变更类型: 新事实
// 权威来源: batch_jobs 表保存中心跨站批量任务的计划参数、并发上限、状态与操作者
// 查询方式: 按 job_id 唯一查询，按 (status, created_at)、(operation, created_at) 筛选列表
// 保留期限: 永久（批量操作历史与审计回溯依据）
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type BatchJob struct{ ent.Schema }

func (BatchJob) Fields() []ent.Field {
	return []ent.Field{
		field.String("job_id").Unique().NotEmpty(),
		field.String("operation").NotEmpty(),
		field.JSON("params", json.RawMessage{}).Optional(),
		field.Int("concurrency").Default(4).Positive(),
		field.Enum("status").Values("planned", "queued", "running", "completed", "partial_failed", "failed").Default("planned"),
		field.Int64("created_by").Default(0).NonNegative(),
		field.String("created_by_email").Default(""),
		field.Int64("executed_at").Default(0),
		field.Int64("finished_at").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (BatchJob) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("status", "created_at"),
		index.Fields("operation", "created_at"),
		index.Fields("created_by", "created_at"),
	}
}
