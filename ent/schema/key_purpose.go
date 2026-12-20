// 变更类型: 新事实
// 权威来源: key_purposes 表保存站长在中控台标注的 API Key 业务用途归属（user/downstream/self）及下游名称
// 查询方式: 按 (site_id, key_id) 唯一查询与 upsert，按 (site_id, updated_at) 筛选变更
// 保留期限: 永久（未标注的 Key 在聚合计算时缺省视为 user）
// 旧数据: RC 阶段新增表，未标注 Key 默认按 user 归属
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type KeyPurpose struct{ ent.Schema }

func (KeyPurpose) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("site_id").Positive(),
		field.Int64("key_id").Positive(),
		field.Enum("purpose").Values("user", "downstream", "self").Default("user"),
		field.String("downstream_name").Default(""),
		field.Int64("updated_at").Positive(),
	}
}

func (KeyPurpose) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "key_id").Unique(),
		index.Fields("site_id", "updated_at"),
	}
}
