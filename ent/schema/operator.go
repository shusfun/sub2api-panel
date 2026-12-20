// 变更类型: 新事实
// 权威来源: operators 表持久化保存中控台自有操作者账号、argon2id 密码哈希、加密 TOTP 密钥、可选通行密钥凭据及角色/状态
// 查询方式: 按 email 唯一登录查询，按 status 与 role_code 筛选运营账号列表
// 保留期限: 永久（停用通过 status=disabled 软禁用，保留审计关联）
// 旧数据: RC 阶段新增表，替代借用上游站点的用户身份；无操作者时通过一次性初始化凭证创建首个站长
// 关联决策: docs/decisions/0012-多站中控台与站点Gate架构.md
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Operator struct{ ent.Schema }

func (Operator) Fields() []ent.Field {
	return []ent.Field{
		field.String("email").Unique().NotEmpty(),
		field.String("display_name").Default(""),
		field.String("password_hash").NotEmpty(),
		field.String("totp_secret_enc").Default(""),
		field.Bool("totp_enabled").Default(false),
		field.Int64("totp_confirmed_at").Default(0),
		field.Int64("totp_last_step").Default(0),
		field.Bytes("passkey_credentials").Optional(),
		field.Enum("status").Values("active", "disabled").Default("active"),
		field.Enum("role_code").Values("owner", "operator", "viewer", "issuer").Default("viewer"),
		field.Int64("created_at").Positive(),
		field.Int64("updated_at").Positive(),
		field.Int64("last_login_at").Default(0),
	}
}

func (Operator) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("status"),
		index.Fields("role_code"),
	}
}
