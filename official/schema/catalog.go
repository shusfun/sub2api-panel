package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// APIKey is a read-only view of official Sub2API api_keys (v0.2.22+).
type APIKey struct{ ent.Schema }

func (APIKey) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "api_keys"}}
}

func (APIKey) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int64("user_id").Immutable(),
		field.String("key").Default("").Immutable(),
		field.String("name").Default("").Immutable(),
		field.Int64("group_id").Optional().Nillable().Immutable(),
		field.String("status").Default("active").Immutable(),
		field.Float("quota").Default(0).Immutable(),
		field.Float("quota_used").Default(0).Immutable(),
		field.Time("last_used_at").Optional().Nillable().Immutable(),
		field.Time("expires_at").Optional().Nillable().Immutable(),
		field.Time("created_at").Optional().Immutable(),
		field.Time("updated_at").Optional().Immutable(),
		field.Time("deleted_at").Optional().Nillable().Immutable(),
	}
}

// Account is a read-only view of official Sub2API accounts (v0.2.22+).
// Credentials are intentionally excluded so upstream secrets can never be read.
type Account struct{ ent.Schema }

func (Account) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "accounts"}}
}

func (Account) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("name").Default("").Immutable(),
		field.String("platform").Default("").Immutable(),
		field.String("type").Default("").Immutable(),
		field.JSON("extra", map[string]any{}).
			Default(func() map[string]any { return map[string]any{} }).
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Immutable(),
		field.Int("concurrency").Default(0).Immutable(),
		field.Int("priority").Default(50).Immutable(),
		field.Float("rate_multiplier").Default(1.0).Immutable(),
		field.String("status").Default("active").Immutable(),
		field.Bool("schedulable").Default(true).Immutable(),
		field.Time("last_used_at").Optional().Nillable().Immutable(),
		field.Time("expires_at").Optional().Nillable().Immutable(),
		field.Time("created_at").Optional().Immutable(),
		field.Time("updated_at").Optional().Immutable(),
		field.Time("deleted_at").Optional().Nillable().Immutable(),
	}
}

func (Account) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("groups", Group.Type).
			Through("account_groups", AccountGroup.Type),
	}
}

// Group is a read-only view of official Sub2API groups (v0.2.22+).
type Group struct{ ent.Schema }

func (Group) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "groups"}}
}

func (Group) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("name").Default("").Immutable(),
		field.String("platform").Default("").Immutable(),
		field.String("status").Default("active").Immutable(),
		field.Bool("is_exclusive").Default(false).Immutable(),
		field.Float("rate_multiplier").Default(1.0).Immutable(),
		field.Bool("peak_rate_enabled").Default(false).Immutable(),
		field.String("peak_start").Default("").Immutable(),
		field.String("peak_end").Default("").Immutable(),
		field.Float("peak_rate_multiplier").Default(1.0).Immutable(),
		field.Time("created_at").Optional().Immutable(),
		field.Time("updated_at").Optional().Immutable(),
		field.Time("deleted_at").Optional().Nillable().Immutable(),
	}
}

func (Group) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("accounts", Account.Type).
			Ref("groups").
			Through("account_groups", AccountGroup.Type),
	}
}

// AccountGroup is a read-only view of official Sub2API account_groups (v0.2.22+).
type AccountGroup struct{ ent.Schema }

func (AccountGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "account_groups"},
		field.ID("account_id", "group_id"),
	}
}

func (AccountGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("account_id").Immutable(),
		field.Int64("group_id").Immutable(),
		field.Int("priority").Default(50).Immutable(),
		field.Time("created_at").Optional().Immutable(),
	}
}

func (AccountGroup) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("account", Account.Type).
			Unique().
			Required().
			Immutable().
			Field("account_id"),
		edge.To("group", Group.Type).
			Unique().
			Required().
			Immutable().
			Field("group_id"),
	}
}

// SchemaMigration is a read-only view of official Sub2API schema_migrations.
// Used by the Gate compatibility adapter to verify schema readiness without raw SQL.
type SchemaMigration struct{ ent.Schema }

func (SchemaMigration) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "schema_migrations"}}
}

func (SchemaMigration) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("filename").Immutable(),
		field.Time("applied_at").Optional().Immutable(),
	}
}
