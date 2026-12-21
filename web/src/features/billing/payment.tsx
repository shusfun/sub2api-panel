import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {adminPaymentOrderSchema, empty} from "@/schemas";
import {date, entityLabel, enumLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {
  Button, Checkbox, EmptyState, EntityLink, ErrorLine, Field, FilterBar, FilterSlot, Form,
  Input, InsetGroup, InsetRow, MoneyInput, Overlay, RefreshButton, Resource, SearchInput, Select, Status,
  Tabs, WorkspaceContent, WorkspaceStage, toast, useSiteKey, validateMoneyMicros, withSiteKey, type Column, type TabItem,
} from "@/ui";
import {RemoteTable} from "@/ui";
import {PaymentDashboardPanel} from "./payment-dashboard";
import {PaymentPlansPanel} from "./payment-plans";
import {PaymentProvidersPanel} from "./payment-providers";

type PaymentTab = "orders" | "dashboard" | "plans" | "providers";

const PAYMENT_TABS: readonly TabItem<PaymentTab>[] = [
  {value: "orders", label: "支付订单"},
  {value: "dashboard", label: "营收看板"},
  {value: "plans", label: "订阅套餐"},
  {value: "providers", label: "支付配置与实例"},
];

function resolvePaymentTab(): PaymentTab {
  const raw = new URLSearchParams(location.search).get("tab");
  if (raw === "dashboard" || raw === "plans" || raw === "providers") return raw;
  return "orders";
}

const statuses: Record<string, string> = {PENDING: "待支付", PAID: "已付款", RECHARGING: "正在入账", COMPLETED: "已完成",
  EXPIRED: "已过期", CANCELLED: "已取消", FAILED: "失败", REFUND_REQUESTED: "已申请退款", REFUNDING: "退款中",
  REFUND_PENDING: "等待退款", PARTIALLY_REFUNDED: "部分退款", REFUNDED: "已退款", REFUND_FAILED: "退款失败"};
const methodNames: Record<string, string> = {alipay: "支付宝", alipay_direct: "支付宝", wxpay: "微信支付", wxpay_direct: "微信支付",
  easypay: "易支付", stripe: "Stripe", airwallex: "Airwallex"};
const adminBase = "/admin/payment/orders";
const adminOrder = adminPaymentOrderSchema;
const refund = z.object({success: z.boolean(), require_force: z.boolean()});
type AdminOrder = z.infer<typeof adminOrder>;
type OrderAction = "cancel" | "retry" | "refund" | "refund/query";
const orderActions: Record<OrderAction, string> = {
  cancel: "取消订单", retry: "重试入账", refund: "退款", "refund/query": "查询退款",
};

export function PaymentOrders() {
  const [tab, setTab] = useState<PaymentTab>(() => resolvePaymentTab());
  const [revision, revise] = useState(0);
  const [keyword, search] = useState("");
  const [status, setStatus] = useState("");
  const [method, setMethod] = useState("");
  const [selected, select] = useState<number>();
  const query = new URLSearchParams({status, payment_type: method, keyword: useDebouncedValue(keyword.trim())});

  const switchTab = (next: PaymentTab) => {
    setTab(next);
    const params = new URLSearchParams(location.search);
    if (next === "orders") params.delete("tab");
    else params.set("tab", next);
    const qs = params.toString();
    history.replaceState(null, "", location.pathname + (qs ? "?" + qs : ""));
  };

  const columns: Column<AdminOrder>[] = [
    // id-fallback-ok: 支付订单列表自身订单编号，无其他展示名称
    {id: "id", title: "订单号", width: "primary", render: row => <span className="code-mono whitespace-nowrap weir-digits">#{row.id}</span>},
    {id: "user", title: "用户", width: "text", hideWhenCompact: true, render: row => <OrderUser row={row} />},
    {id: "method", title: "支付方式", width: "short", hideWhenCompact: true, render: row => methodNames[row.payment_type] ?? enumLabel(row.payment_type)},
    {id: "amount", title: "到账金额", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.amount_micros)}</span>},
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
    {id: "created", title: "创建时间", width: "time", hideWhenNarrow: true, render: row => date(row.created_at)},
    {id: "actions", title: "操作", width: "action", align: "end", render: row => <Button size="sm" variant="ghost" onClick={() => select(row.id)}>查看</Button>},
  ];
  return <WorkspaceStage flush>
    <FilterBar sticky>
      <Tabs label="支付管理分页" value={tab} onChange={switchTab} items={PAYMENT_TABS} />
      {tab === "orders" && (
        <div className="obs-filter-row">
          <SearchInput value={keyword} onChange={search} placeholder="搜索订单号或邮箱" />
          <FilterSlot>
            <Select aria-label="订单状态" value={status} onChange={event => setStatus(event.target.value)}>
              <option value="">全部状态</option>
              {Object.entries(statuses).map(([id, title]) => <option key={id} value={id}>{title}</option>)}
            </Select>
          </FilterSlot>
          <FilterSlot>
            <Select aria-label="支付方式" value={method} onChange={event => setMethod(event.target.value)}>
              <option value="">全部支付方式</option>
              {Object.entries(methodNames).map(([id, title]) => <option key={id} value={id}>{title}{id.endsWith("_direct") ? "直连" : ""}</option>)}
            </Select>
          </FilterSlot>
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新订单" onClick={() => revise(v => v + 1)} />
          </div>
        </div>
      )}
    </FilterBar>
    {tab === "orders" ? (
      <div className="swift-pane-table">
        <RemoteTable
          path={adminBase + "?" + query}
          schema={adminOrder}
          columns={columns}
          rowID={row => row.id}
          onRowClick={row => select(row.id)}
          pinActions
          label="支付订单"
          revision={revision}
          empty={<EmptyState title="暂无符合条件的订单" />}
        />
      </div>
    ) : (
      <WorkspaceContent>
        {tab === "dashboard" && <PaymentDashboardPanel />}
        {tab === "plans" && <PaymentPlansPanel />}
        {tab === "providers" && <PaymentProvidersPanel />}
      </WorkspaceContent>
    )}
    {selected !== undefined && <AdminOrderDetail key={selected} id={selected} revision={revision} close={() => select(undefined)}
      update={message => { toast(message); revise(value => value + 1); }} />}
  </WorkspaceStage>;
}

function OrderUser({row}: {row: AdminOrder}) {
  return row.user_id > 0 ? <EntityLink kind="user" id={row.user_id} label={entityLabel(row.user_email)} /> : "—";
}

function AdminOrderDetail({id, revision, close, update}: {id: number; revision: number; close: () => void; update: (value: string) => void}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("payment-orders", siteKey).can("write");
  const path = adminBase + "/" + id;
  const scopedPath = withSiteKey(path, siteKey);
  const data = useResource(() => api(scopedPath, adminOrder), scopedPath, true, revision);
  const [operation, select] = useState<OrderAction>();
  const [deduct, setDeduct] = useState(true);
  const [force, setForce] = useState(false);
  const [requiresForce, requireForce] = useState(false);
  const action = useAction();
  const formID = useId();
  const reset = (next?: OrderAction) => {
    action.clearError();
    setDeduct(true);
    setForce(false);
    requireForce(false);
    select(next);
  };
  // id-fallback-ok: 支付订单详情自身订单编号，无其他展示名称
  return <Overlay open title={"订单 #" + id} onClose={close} busy={action.busy}
    footer={operation && <>
      <Button variant="ghost" disabled={action.busy} onClick={() => reset()}>返回详情</Button>
      <Button type="submit" form={formID} busy={action.busy} disabled={operation === "refund" && requiresForce && !force}
        variant={operation === "cancel" || operation === "refund" ? "danger-outline" : "default"}>确认{orderActions[operation]}</Button>
    </>}>
    <Resource state={data}>{row => {
      const available: OrderAction | undefined = row.status === "PENDING" ? "cancel" : row.status === "FAILED" ? "retry" :
        row.status === "REFUND_PENDING" ? "refund/query" :
        ["REFUND_REQUESTED", "COMPLETED", "REFUND_FAILED"].includes(row.status) ? "refund" : undefined;
      return <>
        <InsetGroup>
          <InsetRow label="用户"><OrderUser row={row} /></InsetRow>
          <InsetRow label="类型" hint={row.order_type === "subscription" ? "订阅" : "充值"} />
          <InsetRow label="支付方式" hint={methodNames[row.payment_type] ?? enumLabel(row.payment_type)} />
          <InsetRow label="到账金额" hint={moneyMicros(row.amount_micros)} />
          {row.bonus_amount_micros > 0 && <InsetRow label="其中赠送" hint={moneyMicros(row.bonus_amount_micros)} />}
          <InsetRow label="实付（网关）" hint={moneyMicros(row.pay_amount_micros)} />
          <InsetRow label="状态"><Status value={row.status} /></InsetRow>
          <InsetRow label="创建时间" hint={date(row.created_at)} />
          {row.refund_amount_micros > 0 && <InsetRow label="退款金额" hint={moneyMicros(row.refund_amount_micros)} />}
        </InsetGroup>
        {canWrite && !operation && available && <Button variant="outline" onClick={() => reset(available)}>{orderActions[available]}</Button>}
        {operation && <Form id={formID} busy={action.busy} errors={action.fieldErrors} onSubmit={event => {
          const fields = new FormData(event.currentTarget);
          void action.run(async () => {
            if (operation === "refund") {
              const check = validateMoneyMicros(String(fields.get("amount") ?? ""), {required: true, allowZero: false, minMicros: 1, maxMicros: row.amount_micros});
              if (check.error || check.micros === null) throw new Error(check.error || "请输入大于 0 的退款金额（最多 6 位小数）");
              const result = await api(withSiteKey(path + "/refund", siteKey), refund, "POST", {amount_micros: check.micros,
                reason: String(fields.get("reason")), deduct_balance: deduct, force});
              if (result.require_force) { requireForce(true); return; }
              if (!result.success) { reset(); update("退款尚未完成，已刷新订单状态"); return; }
            } else if (operation === "refund/query") {
              await api(withSiteKey(path + "/refund/query", siteKey), refund, "POST", {});
            } else {
              await api(withSiteKey(path + "/" + operation, siteKey), empty, "POST", {});
            }
            reset();
            update(operation === "refund/query" ? "退款状态已查询并刷新" : "已提交" + orderActions[operation]);
          });
        }}>
          {operation === "refund" && <>
            <Field label="退款金额" hint="按订单到账金额口径填写。">
              <MoneyInput name="amount" allowZero={false} minMicros={1} maxMicros={row.amount_micros}
                defaultMicros={row.status === "REFUND_REQUESTED" ? row.refund_amount_micros || row.amount_micros : row.amount_micros} required />
            </Field>
            <Field label="退款原因"><Input name="reason" maxLength={500} /></Field>
            <Checkbox label="扣回已入账的余额或订阅" checked={deduct} onChange={setDeduct}>扣回已入账的余额或订阅</Checkbox>
            {requiresForce && <Checkbox label="余额或订阅不足时仍强制退款" checked={force} onChange={setForce}>余额或订阅不足时仍强制退款</Checkbox>}
          </>}
          <ErrorLine value={action.error} />
        </Form>}
      </>;
    }}</Resource>
  </Overlay>;
}
