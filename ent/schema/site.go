// 变更类型: 新事实
// 权威来源: sites 表保存多站中控台纳管的 Sub2API 站点主数据、标签、部署方式、版本与粗粒度健康快照
// 查询方式: 按 site_key 唯一查询站点，按 domain、region、health_status 筛选站点列表
// 保留期限: 站点主数据长期保留，下线站点按停用/归档标记维护
// 旧数据: RC 阶段新增表，旧单站数据不自动迁移
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Site struct{ ent.Schema }

func (Site) Fields() []ent.Field {
	return []ent.Field{
		field.String("site_key").Unique().NotEmpty(),
		field.String("name").NotEmpty(),
		field.String("domain").Default(""),
		field.String("region").Default(""),
		field.Strings("tags").Optional(),
		field.String("deploy_mode").Default(""),
		field.String("sub2api_version").Default(""),
		field.String("sub2api_version_source").Default(""),
		field.String("health_status").Default("unknown"),
		field.String("health_error").Default(""),
		field.String("collector_state").Default(""),
		field.String("collector_reason").Default(""),
		field.Int64("usage_cursor").Default(0),
		field.Int64("db_cursor_at").Default(0),
		field.Int64("last_health_at").Default(0),
		field.Int64("gateway_error_rate_ppm").Default(0),
		field.Int64("gateway_latency_ms").Default(0),
		field.Int("config_drift_count").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (Site) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("domain"),
		index.Fields("region", "health_status"),
	}
}
