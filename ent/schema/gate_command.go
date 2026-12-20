// 变更类型: 新事实
// 权威来源: gate_commands 表保存中心向站点 Gate 下发的签名指令队列、租约状态、幂等操作号与执行结果
// 查询方式: 按 command_id 与 op_id 唯一查询，按 (device_id, status, expires_at) 拉取待执行指令
// 保留期限: 指令记录长期保留供幂等核对与审计回溯，载荷与结果受协议上限约束
// 旧数据: RC 阶段新增表，升级后由中心指令调度写入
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
		field.JSON("payload", json.RawMessage{}).Optional(),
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
	}
}
