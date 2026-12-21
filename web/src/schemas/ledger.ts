import {z} from "zod";

// 上游账本契约：与 internal/server/billing/ledger_types.go 及 core.LedgerCardSummary 一一对应。
// 所有金额字段统一为 int64 微单位（1e-6，*_micros）。
// 收入与毛利字段只在 show_profit 开启时由后端返回，所以都是可选。

export const ledgerAlertKind = z.enum([
  "deviation", "multiplier_change", "runway", "sample_failure", "shared_wallet_suspect", "low_balance", "billing_missing",
]);
export const ledgerSeverity = z.enum(["info", "warn", "bad"]);
export const ledgerEventKind = z.enum(["recharge", "recharge_inferred", "manual_adjust", "refund", "quota_raised", "baseline_reset"]);
// 与 internal/server/billing/ledger_rollup.go 的 ledgerSourceKeyDelta / ledgerSourceBalance 一致。
export const ledgerActualSource = z.enum(["usage_delta", "balance_delta"]);
export const ledgerProvider = z.enum(["sub2api", "newapi", "oneapi", "deepseek", "kimi"]);

export const ledgerAlertBadge = z.object({kind: ledgerAlertKind, severity: ledgerSeverity, label: z.string()});

// 账号卡片 / 检查器用的摘要，合并进账号列表的 ledger 字段。
export const ledgerCardSummary = z.object({
  provider: ledgerProvider.nullable(),
  currency: z.string(),
  reconcile: z.boolean(),
  granularity: z.enum(["hour", "day"]),
  balance_micros: z.number().int().safe().nullable(),
  runway_hours: z.number().nullable(),
  multiplier: z.number().nullable(),
  local_multiplier: z.number().nullable(),
  multiplier_mismatch: z.boolean().optional(),
  previous_multiplier: z.number().nullable(),
  actual_today_micros: z.number().int().safe().nullable(),
  expected_today_micros: z.number().int().safe(),
  deviation_micros: z.number().int().safe().nullable(),
  deviation_pct: z.number().nullable(),
  revenue_today_micros: z.number().int().safe().optional(),
  profit_today_micros: z.number().int().safe().optional(),
  estimated: z.boolean(),
  sampled_at: z.string().nullable(),
  stale: z.boolean(),
  alerts: z.array(ledgerAlertBadge),
});

export const ledgerSummary = z.object({
  show_profit: z.boolean(),
  totals: z.object({
    balance_micros: z.number().int().safe(),
    upstream_cost_today_micros: z.number().int().safe(),
    revenue_today_micros: z.number().int().safe().optional(),
    profit_today_micros: z.number().int().safe().optional(),
    attention_accounts: z.number(),
  }),
  accounts: z.array(ledgerCardSummary.extend({account_id: z.number()})),
});

export const ledgerEvent = z.object({
  id: z.number(),
  kind: ledgerEventKind,
  amount_micros: z.number().int().safe(),
  occurred_at: z.string(),
  source: z.enum(["log", "inferred", "manual"]),
  status: z.enum(["confirmed", "pending", "void"]),
  note: z.string(),
});

export const ledgerPoint = z.object({
  bucket: z.string(),
  requests: z.number(),
  revenue_micros: z.number().int().safe().optional(),
  expected_balance_cost_micros: z.number().int().safe(),
  expected_subscription_cost_micros: z.number().int().safe(),
  actual_cost_micros: z.number().int().safe().nullable(),
  actual_source: ledgerActualSource.nullable(),
});

export const ledgerAccountSeries = z.object({
  account_id: z.number(),
  tracked: z.boolean(),
  granularity: z.enum(["hour", "day"]),
  show_profit: z.boolean(),
  summary: ledgerCardSummary,
  points: z.array(ledgerPoint),
  events: z.array(ledgerEvent),
  connection: z.object({
    provider: ledgerProvider.nullable(),
    base_url: z.string(),
    api_key_configured: z.boolean(),
    access_token_configured: z.boolean(),
    api_key_from_account: z.boolean(),
  }),
});

export const ledgerAlert = z.object({
  id: z.number(),
  account_id: z.number().nullable(),
  account_name: z.string().optional(),
  kind: ledgerAlertKind,
  severity: ledgerSeverity,
  status: z.enum(["open", "resolved"]),
  title: z.string(),
  opened_at: z.string(),
  resolved_at: z.string().nullable(),
  read: z.boolean(),
  value: z.number(),
});

export const ledgerAlertList = z.object({items: z.array(ledgerAlert), total: z.number()});
export const ledgerUnreadCount = z.object({unread: z.number()});

export const ledgerSettings = z.object({
  show_profit: z.boolean(),
  deviation_pct: z.number(),
  deviation_min_micros: z.number().int().safe(),
  runway_hours: z.number(),
  failure_threshold: z.number(),
  hour_retention_days: z.number(),
  sample_retention_days: z.number(),
  excluded_self_user_ids: z.array(z.number()).nullable().optional(),
});

export const ledgerProbeResult = z.object({
  type: z.enum(["sub2api", "newapi", "oneapi", "unknown"]),
  origin: z.string(),
  quota_per_unit: z.number().nullable(),
  token_page_url: z.string(),
  scopes: z.array(z.string()),
});

export const ledgerProfitConcessionsSchema = z.object({
  discount_micros: z.number().int().safe(),
  gift_micros: z.number().int().safe(),
  compensation_micros: z.number().int().safe(),
  promo_micros: z.number().int().safe(),
  invite_micros: z.number().int().safe(),
  clawback_micros: z.number().int().safe(),
});

export const ledgerProfitAccountRowSchema = z.object({
  account_id: z.number(),
  account_name: z.string(),
  platform: z.string(),
  effective_multiplier: z.number().nullable(),
  requests: z.number(),
  std_cost_micros: z.number().int().safe(),
  external_revenue_micros: z.number().int().safe(),
  upstream_cost_micros: z.number().int().safe(),
  net_profit_micros: z.number().int().safe(),
  balance_micros: z.number().int().safe().nullable(),
  runway_hours: z.number().nullable(),
});

export const ledgerProfitUserRowSchema = z.object({
  user_id: z.number(),
  user_email: z.string(),
  is_self: z.boolean(),
  requests: z.number(),
  revenue_micros: z.number().int().safe(),
  std_cost_micros: z.number().int().safe(),
  upstream_cost_micros: z.number().int().safe(),
  net_profit_micros: z.number().int().safe(),
});

export const ledgerProfitSummarySchema = z.object({
  degraded: z.boolean(),
  degraded_reason: z.string(),
  start: z.string(),
  end: z.string(),
  exclude_self: z.boolean(),
  excluded_user_ids: z.array(z.number()),
  external_revenue_micros: z.number().int().safe(),
  external_std_cost_micros: z.number().int().safe(),
  upstream_cost_micros: z.number().int().safe(),
  upstream_cost_source: z.string(),
  gross_profit_micros: z.number().int().safe(),
  concession_total_micros: z.number().int().safe(),
  concessions: ledgerProfitConcessionsSchema,
  activated_received_micros: z.number().int().safe(),
  offline_refund_micros: z.number().int().safe(),
  unregistered_micros: z.number().int().safe(),
  unregistered_count: z.number().int().safe(),
  net_profit_micros: z.number().int().safe(),
  profit_margin_pct: z.number().nullable(),
  self_revenue_micros: z.number().int().safe(),
  self_upstream_cost_micros: z.number().int().safe(),
  redeem_topup_micros: z.number().int().safe(),
  by_account: z.array(ledgerProfitAccountRowSchema),
  by_user: z.array(ledgerProfitUserRowSchema),
});

export type LedgerCardSummary = z.infer<typeof ledgerCardSummary>;
export type LedgerSummary = z.infer<typeof ledgerSummary>;
export type LedgerEvent = z.infer<typeof ledgerEvent>;
export type LedgerPoint = z.infer<typeof ledgerPoint>;
export type LedgerAccountSeries = z.infer<typeof ledgerAccountSeries>;
export type LedgerAlert = z.infer<typeof ledgerAlert>;
export type LedgerSettings = z.infer<typeof ledgerSettings>;
export type LedgerProbeResult = z.infer<typeof ledgerProbeResult>;
export type LedgerProfitConcessions = z.infer<typeof ledgerProfitConcessionsSchema>;
export type LedgerProfitAccountRow = z.infer<typeof ledgerProfitAccountRowSchema>;
export type LedgerProfitUserRow = z.infer<typeof ledgerProfitUserRowSchema>;
export type LedgerProfitSummary = z.infer<typeof ledgerProfitSummarySchema>;
