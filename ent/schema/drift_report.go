// 变更类型: 新事实
// 权威来源: drift_reports 表保存 Gate 定期 site.config_check 上报的配置模板偏差项
// 查询方式: 按 (site_id, field) 唯一幂等更新，按 (site_key, status) 与 (status, detected_at) 查询偏差
// 保留期限: 仅保留每站每字段最新偏差状态，恢复一致时置为 resolved 避免重复写入
// 旧数据: RC 阶段新增表，无旧数据
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type DriftReport struct{ ent.Schema }

func (DriftReport) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.String("site_key").NotEmpty(),
		field.Int64("template_id").Default(0).NonNegative(),
		field.String("field").NotEmpty(),
		field.JSON("template_value", json.RawMessage{}).Optional(),
		field.JSON("actual_value", json.RawMessage{}).Optional(),
		field.Enum("status").Values("open", "resolved").Default("open"),
		field.Int64("detected_at").Positive(),
		field.Int64("resolved_at").Default(0),
	}
}

func (DriftReport) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "field").Unique(),
		index.Fields("site_key", "status"),
		index.Fields("status", "detected_at"),
	}
}
