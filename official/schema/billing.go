package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// PaymentOrder is a read-only view of official Sub2API payment_orders (v0.2.22+).
// Only columns required for credited-amount daily aggregation are mapped; gateway
// URLs, QR payloads, client IPs, notes, and user contact fields are excluded.
type PaymentOrder struct{ ent.Schema }

func (PaymentOrder) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "payment_orders"}}
}

func (PaymentOrder) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int64("user_id").Immutable(),
		field.Float("amount").Default(0).Immutable(),
		field.Float("bonus_amount").Default(0).Immutable(),
		field.Float("pay_amount").Default(0).Immutable(),
		field.Float("refund_amount").Default(0).Immutable(),
		field.String("order_type").Default("balance").Immutable(),
		field.String("payment_type").Default("").Immutable(),
		field.String("status").Default("PENDING").Immutable(),
		field.Time("paid_at").Optional().Nillable().Immutable(),
		field.Time("completed_at").Optional().Nillable().Immutable(),
		field.Time("created_at").Optional().Immutable(),
		field.Time("updated_at").Optional().Immutable(),
	}
}

// RedeemCode is a read-only view of official Sub2API redeem_codes (v0.2.22+).
// The plaintext `code` column is intentionally excluded so secrets never leave the site host.
type RedeemCode struct{ ent.Schema }

func (RedeemCode) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "redeem_codes"}}
}

func (RedeemCode) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("type").Default("balance").Immutable(),
		field.Float("value").Default(0).Immutable(),
		field.String("status").Default("unused").Immutable(),
		field.Int64("used_by").Optional().Nillable().Immutable(),
		field.Time("used_at").Optional().Nillable().Immutable(),
		field.Time("created_at").Optional().Immutable(),
		field.String("notes").Optional().Nillable().Immutable(),
		field.Int64("group_id").Optional().Nillable().Immutable(),
		field.Int("validity_days").Default(30).Immutable(),
		field.Time("expires_at").Optional().Nillable().Immutable(),
	}
}

// PromoCodeUsage is a read-only view of official Sub2API promo_code_usages (v0.2.22+).
type PromoCodeUsage struct{ ent.Schema }

func (PromoCodeUsage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "promo_code_usages"}}
}

func (PromoCodeUsage) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int64("promo_code_id").Immutable(),
		field.Int64("user_id").Immutable(),
		field.Float("bonus_amount").Default(0).Immutable(),
		field.Time("used_at").Immutable(),
	}
}
