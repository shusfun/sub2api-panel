// 变更类型: 新事实
// 权威来源: audit_events 表为只追加的中控台操作审计账本，记录操作者、动作、对象 (site_id, target_type, target_key)、结果、请求 ID 与时间
// 查询方式: 按 created_at 倒序分页，支持按 site_id、operator_id、action 与 request_id 筛选索引
// 保留期限: 永久（只追加账本，严禁删除或修改历史记录）
// 旧数据: RC 阶段新增表，替代仅记录发码配额的局部审计
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type AuditEvent struct{ ent.Schema }

func (AuditEvent) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("operator_id").NonNegative().Default(0),
		field.String("operator_email").Default(""),
		field.String("role_code").Default(""),
		field.String("action").NotEmpty(),
		field.Int64("site_id").NonNegative().Default(0),
		field.String("target_type").Default(""),
		field.String("target_key").Default(""),
		field.Enum("result").Values("success", "denied", "error"),
		field.Int("status_code").Default(0),
		field.String("request_id").Default(""),
		field.String("ip").Default(""),
		field.String("method").Default(""),
		field.String("path").Default(""),
		field.String("reason").Default(""),
		field.Int64("created_at").Positive(),
	}
}

func (AuditEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("created_at"),
		index.Fields("site_id", "created_at"),
		index.Fields("operator_id", "created_at"),
		index.Fields("action", "created_at"),
		index.Fields("request_id"),
	}
}
