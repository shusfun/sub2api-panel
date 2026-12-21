// 变更类型: 新事实
// 权威来源: gate_devices 表保存已配对站点 Gate 的设备公钥、所属站点标识、版本、状态与最近心跳快照
// 查询方式: 按 device_id 与 public_key 唯一查询，按 (site_key, status) 与 status 查询活跃设备
// 保留期限: 设备记录随站点长期保留，吊销设备保留 revoked_at 审计状态
// 旧数据: RC 阶段新增表，站点首次安装 Gate 并配对后写入
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type GateDevice struct{ ent.Schema }

func (GateDevice) Fields() []ent.Field {
	return []ent.Field{
		field.String("device_id").Unique().NotEmpty(),
		field.String("site_key").NotEmpty(),
		field.String("name").NotEmpty(),
		field.String("public_key").Unique().NotEmpty(),
		field.Enum("status").Values("active", "revoked").Default("active"),
		field.String("version").Default(""),
		field.String("arch").Default(""),
		field.String("hostname").Default(""),
		field.String("center_url").Default(""),
		field.String("deploy_mode").Default(""),
		field.String("sub2api_version").Default(""),
		field.String("last_digest").Default(""),
		field.Int64("last_seen_at").Default(0),
		field.JSON("self_update", map[string]any{}).Optional(),
		field.Strings("missing_capabilities").Optional(),
		field.Int64("revoked_at").Default(0),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
	}
}

func (GateDevice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_key", "status"),
		index.Fields("status", "last_seen_at"),
	}
}
