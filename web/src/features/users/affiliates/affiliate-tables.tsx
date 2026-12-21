import {z} from "zod";
import {formatUsdPaymentAmount} from "@/features/billing/currency-display";
import {date} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {Badge, EntityLink, type Column} from "@/ui";
import {affiliateInviteRow, affiliateRebateRow, affiliateTransferRow, affiliateUserRow} from "@/schemas";

export type AffUser = z.infer<typeof affiliateUserRow>;
export type AffInvite = z.infer<typeof affiliateInviteRow>;
export type AffRebate = z.infer<typeof affiliateRebateRow>;
export type AffTransfer = z.infer<typeof affiliateTransferRow>;
export type AffUserTarget = {id: number; label: string};

const stamp = (value: string) => <span className="code-mono text-fine whitespace-nowrap weir-digits">{date(value)}</span>;

const orderStatusLabels: Record<string, string> = {
  paid: "已付款",
  pending: "待支付",
  recharging: "正在入账",
  completed: "已完成",
  failed: "失败",
  cancelled: "已取消",
  canceled: "已取消",
  expired: "已过期",
  refund_requested: "已申请退款",
  refund_pending: "等待退款",
  refunding: "退款中",
  partially_refunded: "部分退款",
  refunded: "已退款",
  refund_failed: "退款失败",
};

const transferActionLabels: Record<string, string> = {
  transfer_to_balance: "转出至余额",
  withdraw: "转出至余额",
  transfer: "转出至余额",
  rebate: "推广返利",
  clear: "清除记录",
};

export function formatAffiliateOrderStatus(value: string | null | undefined): string {
  const key = (value ?? "").trim().toLowerCase();
  if (!key) return "未知";
  return Object.hasOwn(orderStatusLabels, key) ? orderStatusLabels[key] : "未知";
}

export function formatAffiliateTransferAction(value: string | null | undefined): string {
  const key = (value ?? "").trim().toLowerCase();
  if (!key) return "未知";
  return Object.hasOwn(transferActionLabels, key) ? transferActionLabels[key] : "未知";
}

function person(id: number, email: string, username: string, onInspectUser: (target: AffUserTarget) => void) {
  const label = email || username || `用户 ${id}`;
  return <EntityLink kind="user" id={id} label={label} onClick={() => onInspectUser({id, label})} />;
}

export function buildUserColumns(onInspectUser: (target: AffUserTarget) => void): Column<AffUser>[] {
  return [
    {id: "user", title: "专属用户", width: "primary", render: row => person(row.user_id, row.email, row.username, onInspectUser)},
    {id: "code", title: "邀请码", width: "short", render: row => <span className="code-mono">{row.aff_code}</span>},
    {id: "custom", title: "类型", width: "status", align: "center", hideWhenNarrow: true, render: row => <Badge variant="soft" tone={row.aff_code_custom ? "info" : "neutral"}>{row.aff_code_custom ? "自定义码" : "系统码"}</Badge>},
    {id: "rate", title: "专属返利比例", width: "number", align: "number", render: row => row.aff_rebate_rate_percent != null ? <span className="weir-digits">{`${row.aff_rebate_rate_percent}%`}</span> : <span className="muted">沿用全局</span>},
    {id: "count", title: "邀请人数", width: "number", align: "number", render: row => <span className="weir-digits">{row.aff_count}</span>},
  ];
}

export function buildInviteColumns(onInspectUser: (target: AffUserTarget) => void): Column<AffInvite>[] {
  return [
    {id: "inviter", title: "邀请人", width: "primary", render: row => person(row.inviter_id, row.inviter_email, row.inviter_username, onInspectUser)},
    {id: "invitee", title: "被邀请人", width: "text", render: row => person(row.invitee_id, row.invitee_email, row.invitee_username, onInspectUser)},
    {id: "code", title: "邀请码", width: "short", hideWhenNarrow: true, render: row => <span className="code-mono">{row.aff_code}</span>},
    {id: "rebate", title: "累计返利", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.total_rebate_micros)}</span>},
    {id: "at", title: "绑定时间", width: "time", hideWhenNarrow: true, render: row => stamp(row.created_at)},
  ];
}

export function formatAffiliatePayAmount(amount: number | null | undefined, currency: string | null | undefined): string {
  // Official sub2api GET /api/v1/admin/affiliates/rebates omits currency, while pay_amount
  // is denominated in the payment gateway currency (may be CNY). Missing or non-USD renders "未知".
  return amount != null && Number.isFinite(amount) ? formatUsdPaymentAmount(amount, currency) : "未知";
}

export function buildRebateColumns(onInspectUser: (target: AffUserTarget) => void): Column<AffRebate>[] {
  return [
    {id: "order", title: "订单号", width: "primary", render: row => <span className="code-mono text-fine whitespace-nowrap weir-digits">{row.out_trade_no || (row.order_id != null ? `#${row.order_id}` : "—")}</span>},
    {
      id: "users",
      title: "邀请人 / 被邀请人",
      width: "text",
      render: row => (
        <div>
          <div>{person(row.inviter_id, row.inviter_email, row.inviter_username, onInspectUser)}</div>
          <div className="muted text-fine">
            {row.invitee_id != null ? person(row.invitee_id, row.invitee_email, row.invitee_username, onInspectUser) : "—"}
          </div>
        </div>
      ),
    },
    // order_amount_micros and rebate_amount_micros are credited USD/quota units; pay_amount_micros uses gateway currency.
    {id: "pay", title: "实付 / 订单额", width: "number", align: "number", hideWhenNarrow: true, render: row => <span className="weir-digits">{`${formatAffiliatePayAmount(row.pay_amount_micros, row.currency)} / ${moneyMicros(row.order_amount_micros)}`}</span>},
    {id: "rebate", title: "返利", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.rebate_amount_micros)}</span>},
    {id: "status", title: "订单状态", width: "status", align: "center", hideWhenCompact: true, render: row => <Badge variant="tag">{formatAffiliateOrderStatus(row.order_status)}</Badge>},
    {id: "at", title: "时间", width: "time", hideWhenNarrow: true, render: row => stamp(row.created_at)},
  ];
}

export function buildTransferColumns(onInspectUser: (target: AffUserTarget) => void): Column<AffTransfer>[] {
  return [
    {id: "ledger", title: "流水", width: "primary", render: row => <span className="code-mono text-fine whitespace-nowrap weir-digits">#{row.ledger_id}</span>},
    {id: "user", title: "用户", width: "text", render: row => person(row.user_id, row.user_email, row.username, onInspectUser)},
    {id: "action", title: "动作", width: "status", align: "center", render: row => <Badge variant="tag">{formatAffiliateTransferAction(row.action)}</Badge>},
    {id: "amount", title: "金额", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.amount_micros)}</span>},
    {id: "after", title: "转出后可用", width: "number", align: "number", hideWhenNarrow: true, render: row => row.snapshot_available && row.available_quota_after_micros != null ? <span className="weir-digits">{moneyMicros(row.available_quota_after_micros)}</span> : <span className="muted">无快照</span>},
    {id: "at", title: "时间", width: "time", hideWhenNarrow: true, render: row => stamp(row.created_at)},
  ];
}
