// 变更类型: 新事实
// 权威来源: operator_site_grants 表持久化保存操作者角色在各站点的访问范围授权（site_id=0 表示全部站点）
// 查询方式: 按 (operator_id, site_id, role_code) 唯一约束与索引查询授权，按 site_id 反查站点授权操作者
// 保留期限: 永久（撤权删除或记录至 audit_events）
// 旧数据: RC 阶段新增表；仅存 site_id int64，不与 Site 实体建外键边（Site 由并行任务新增）
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type OperatorSiteGrant struct{ ent.Schema }

func (OperatorSiteGrant) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("operator_id").Positive(),
		field.Enum("role_code").Values("owner", "operator", "viewer", "issuer"),
		field.Int64("site_id").NonNegative(),
		field.Int64("created_by").NonNegative().Default(0),
		field.Int64("created_at").Positive(),
	}
}

func (OperatorSiteGrant) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_id", "site_id", "role_code").Unique(),
		index.Fields("operator_id"),
		index.Fields("site_id"),
	}
}
