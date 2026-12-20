// 变更类型: 修改既有表结构（载荷静态加密为密文文本，新增载荷摘要列与过期索引）
// 权威来源: gate_commands 表保存中心向站点 Gate 下发的签名指令队列、租约状态、幂等操作号、载荷密文/SHA-256 摘要与执行结果
// 查询方式: 按 command_id 与 op_id 唯一查询，按 (device_id, status, expires_at) 拉取待执行指令，按 (status, expires_at) 批量过期清理
// 保留期限: 指令元数据与 payload_sha256 长期保留供幂等核对与审计回溯；payload 密文在进入终态（succeeded/failed/expired/cancelled）后立即清空，result 仅存剥离凭证后的视图
// 旧数据: RC 阶段迁移时清空历史终态记录的明文载荷并将遗留未终态旧明文置空标记 expired，不再保留明文 jsonb
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type GateCommand struct{ ent.Schema }

func (GateCommand) Fields() []ent.Field {
	return []ent.Field{
		field.String("command_id").Unique().NotEmpty(),
		field.String("op_id").Unique().NotEmpty(),
		field.String("device_id").NotEmpty(),
		field.String("site_key").NotEmpty(),
		field.String("kind").NotEmpty(),
		field.Int("version").Default(1),
		field.Text("payload").Default(""),
		field.String("payload_sha256").Default(""),
		field.String("key_id").NotEmpty(),
		field.String("signature").NotEmpty(),
		field.Int64("issued_at").Positive(),
		field.Int64("expires_at").Positive(),
		field.Enum("status").Values("pending", "leased", "running", "succeeded", "failed", "expired", "cancelled").Default("pending"),
		field.Int("attempt").Default(0),
		field.String("lease_token_hash").Default(""),
		field.Int64("lease_until").Default(0),
		field.JSON("result", json.RawMessage{}).Optional(),
		field.String("error_code").Default(""),
		field.String("error_message").Default(""),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
		field.Int64("completed_at").Default(0),
	}
}

func (GateCommand) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("device_id", "status", "expires_at"),
		index.Fields("site_key", "created_at"),
		index.Fields("status", "expires_at"),
	}
}
