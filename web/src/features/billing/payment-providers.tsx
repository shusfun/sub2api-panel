import {useId, useState} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {fromMicros, parseUsdToMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {empty, paymentConfigSchema, paymentProviderInstanceSchema} from "@/schemas";
import {
  Badge,
  Button,
  DataTable,
  EmptyState,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormActions,
  FormGrid,
  FormSection,
  Input,
  Overlay,
  RefreshButton,
  Resource,
  Select,
  Stack,
  StepUpDialog,
  Switch,
  toast,
  useSiteKey,
  withSiteKey,
  type Column,
} from "@/ui";

type ProviderRow = z.infer<typeof paymentProviderInstanceSchema>;
type PaymentConfig = z.infer<typeof paymentConfigSchema>;

export function PaymentProvidersPanel() {
  const siteKey = useSiteKey();
  const [revision, revise] = useState(0);
  const [editing, setEditing] = useState<ProviderRow | "new">();
  const [deleting, setDeleting] = useState<ProviderRow>();
  const action = useAction();
  const refresh = () => revise(v => v + 1);

  const cfgPath = withSiteKey("/admin/payment/config", siteKey);
  const provPath = withSiteKey("/admin/payment/providers", siteKey);
  const cfgState = useResource(() => api(cfgPath, paymentConfigSchema), cfgPath, true, revision);
  const provState = useResource(() => api(provPath, z.array(paymentProviderInstanceSchema)), provPath, true, revision);

  const columns: Column<ProviderRow>[] = [
    {id: "name", title: "实例名称", width: "primary", render: r => <strong>{r.name}</strong>},
    {id: "provider", title: "提供方", width: "short", render: r => <Badge variant="tag">{r.provider_key}</Badge>},
    {id: "mode", title: "模式", width: "short", render: r => r.payment_mode || "default"},
    {
      id: "secrets",
      title: "已配置密钥",
      width: "text",
      render: r => (r.configured_secret_keys.length > 0 ? r.configured_secret_keys.join(", ") : "无"),
    },
    {id: "enabled", title: "状态", width: "status", align: "center", render: r => <Badge variant="soft" tone={r.enabled ? "ok" : "neutral"}>{r.enabled ? "启用" : "停用"}</Badge>},
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: r => (
        <div className="row-actions">
          <Button size="xs" variant="outline" onClick={() => setEditing(r)}>编辑</Button>
          <Button size="xs" variant="danger-outline" onClick={() => { action.clearError(); setDeleting(r); }}>删除</Button>
        </div>
      ),
    },
  ];

  return (
    <Stack>
      <Resource state={cfgState}>
        {cfg => <PaymentConfigForm key={`pay-cfg-${revision}`} cfg={cfg} siteKey={siteKey} onSaved={refresh} />}
      </Resource>

      <div className="obs-filter-row">
        <div className="obs-filter-spacer">
          <RefreshButton iconOnly size="default" variant="ghost" label="刷新支付实例" onClick={refresh} />
          <Button size="sm" onClick={() => setEditing("new")}><Plus aria-hidden />新增支付实例</Button>
        </div>
      </div>

      <Resource state={provState}>
        {rows => (
          <DataTable
            label="支付实例"
            rows={rows}
            rowID={r => r.id}
            columns={columns}
            empty={<EmptyState title="暂无支付实例" description="新增支付渠道实例以接收在线订单。" />}
          />
        )}
      </Resource>

      {editing && (
        <ProviderDialog
          item={editing === "new" ? undefined : editing}
          siteKey={siteKey}
          onClose={() => setEditing(undefined)}
          onSaved={() => { setEditing(undefined); toast(editing === "new" ? "支付实例已创建" : "支付实例已更新"); refresh(); }}
        />
      )}

      {deleting && (
        <StepUpDialog
          title="删除支付实例"
          critical
          labels={[deleting.name, deleting.provider_key]}
          actionLabel="删除"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => { action.clearError(); setDeleting(undefined); }}
          onConfirm={({totp}) => void action.run(async () => {
            await api(withSiteKey(`/admin/payment/providers/${deleting.id}`, siteKey), empty, "DELETE", totp ? {totp} : undefined);
            setDeleting(undefined);
            toast("支付实例已删除");
            refresh();
          })}
        />
      )}
    </Stack>
  );
}

function PaymentConfigForm({cfg, siteKey, onSaved}: {cfg: PaymentConfig; siteKey: string; onSaved: () => void}) {
  const formID = useId();
  const [enabled, setEnabled] = useState(cfg.enabled);
  const [balanceDisabled, setBalanceDisabled] = useState(cfg.balance_disabled);
  const [pending, setPending] = useState<Record<string, unknown>>();
  const op = useAction();

  return (
    <>
      <FormSection title="支付全局配置">
        <Form
          id={formID}
          busy={op.busy}
          onSubmit={e => {
            const fd = new FormData(e.currentTarget);
            const minAmountMicros = parseUsdToMicros(String(fd.get("min_amount") ?? ""), false);
            const maxAmountMicros = parseUsdToMicros(String(fd.get("max_amount") ?? ""), false);
            const dailyLimitMicros = parseUsdToMicros(String(fd.get("daily_limit") ?? "0"), false);
            if (minAmountMicros === null || maxAmountMicros === null || dailyLimitMicros === null || (maxAmountMicros > 0 && minAmountMicros > maxAmountMicros)) {
              toast("请填写合法的最小/最大支付金额与单日限额", "error");
              return;
            }
            op.clearError();
            setPending({
              enabled,
              balance_disabled: balanceDisabled,
              min_amount_micros: minAmountMicros,
              max_amount_micros: maxAmountMicros,
              daily_limit_micros: dailyLimitMicros,
              order_timeout_minutes: Number(fd.get("order_timeout_minutes") ?? 0),
              max_pending_orders: Number(fd.get("max_pending_orders") ?? 0),
            });
          }}
        >
          <FormGrid cols={3}>
            <Field label="最小金额"><Input name="min_amount" type="number" min="0" step="0.000001" defaultValue={String(fromMicros(cfg.min_amount_micros) ?? 0)} /></Field>
            <Field label="最大金额"><Input name="max_amount" type="number" min="0" step="0.000001" defaultValue={String(fromMicros(cfg.max_amount_micros) ?? 0)} /></Field>
            <Field label="单日限额"><Input name="daily_limit" type="number" min="0" step="0.000001" defaultValue={String(fromMicros(cfg.daily_limit_micros) ?? 0)} /></Field>
            <Field label="订单超时（分钟）"><Input name="order_timeout_minutes" type="number" min="0" defaultValue={String(cfg.order_timeout_minutes)} /></Field>
            <Field label="最大待支付单数"><Input name="max_pending_orders" type="number" min="0" defaultValue={String(cfg.max_pending_orders)} /></Field>
            <Field label="负载均衡策略"><Input value={cfg.load_balance_strategy || "—"} readOnly /></Field>
          </FormGrid>
          <Switch label="启用在线支付" checked={enabled} onChange={setEnabled} />
          <Switch label="禁用余额充值" checked={balanceDisabled} onChange={setBalanceDisabled} />
          <ErrorLine value={op.error} />
          <FormActions>
            <Button type="submit" size="sm" busy={op.busy}>保存支付配置</Button>
          </FormActions>
        </Form>
      </FormSection>

      {pending && (
        <StepUpDialog
          title="更新支付全局配置"
          actionLabel="保存"
          busy={op.busy}
          error={op.error}
          fieldErrors={op.fieldErrors}
          onClose={() => { op.clearError(); setPending(undefined); }}
          onConfirm={({totp}) => void op.run(async () => {
            await api(withSiteKey("/admin/payment/config", siteKey), empty, "PUT", {...pending, ...(totp ? {totp} : {})});
            setPending(undefined);
            toast("支付全局配置已更新");
            onSaved();
          })}
        />
      )}
    </>
  );
}

function ProviderDialog({
  item,
  siteKey,
  onClose,
  onSaved,
}: {
  item?: ProviderRow;
  siteKey: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const formID = useId();
  const [providerKey, setProviderKey] = useState(item?.provider_key ?? "stripe");
  const [enabled, setEnabled] = useState(item ? item.enabled : false);
  const [refundEnabled, setRefundEnabled] = useState(item ? item.refund_enabled : false);
  const [allowUserRefund, setAllowUserRefund] = useState(item ? item.allow_user_refund : false);
  const [pending, setPending] = useState<Record<string, unknown>>();
  const op = useAction();

  return (
    <>
      <Overlay
        open
        title={item ? `编辑支付实例 · ${item.name}` : "新增支付实例"}
        onClose={onClose}
        busy={op.busy}
        footer={
          <>
            <Button variant="outline" onClick={onClose}>取消</Button>
            <Button type="submit" form={formID} busy={op.busy}>保存实例</Button>
          </>
        }
      >
        <Form
          id={formID}
          busy={op.busy}
          onSubmit={e => {
            const fd = new FormData(e.currentTarget);
            const name = String(fd.get("name") ?? "").trim();
            if (!name) {
              toast("请填写实例名称", "error");
              return;
            }
            const types = String(fd.get("supported_types") ?? "")
              .split(/[,，\s]+/)
              .map(s => s.trim())
              .filter(Boolean);
            op.clearError();
            setPending({
              ...(item ? {} : {provider_key: providerKey}),
              name,
              enabled,
              refund_enabled: refundEnabled,
              allow_user_refund: allowUserRefund,
              payment_mode: String(fd.get("payment_mode") ?? "").trim(),
              sort_order: Number(fd.get("sort_order") ?? 0) || 0,
              supported_types: types,
            });
          }}
        >
          <Feedback>敏感密钥仅在站点本机加密保存，不回传中控台浏览器；如需轮换密钥请直接在站点本机更新。</Feedback>
          <FormGrid cols={2}>
            <Field label="提供方类型">
              <Select value={providerKey} disabled={Boolean(item)} onChange={e => setProviderKey(e.target.value)}>
                <option value="stripe">Stripe</option>
                <option value="alipay">支付宝</option>
                <option value="wxpay">微信支付</option>
                <option value="easypay">易支付</option>
                <option value="airwallex">Airwallex</option>
              </Select>
            </Field>
            <Field label="实例名称"><Input name="name" defaultValue={item?.name ?? ""} required maxLength={120} /></Field>
            <Field label="支付模式"><Input name="payment_mode" defaultValue={item?.payment_mode ?? ""} /></Field>
            <Field label="排序值"><Input name="sort_order" type="number" defaultValue={item ? String(item.sort_order) : "0"} /></Field>
          </FormGrid>
          <Field label="支持支付方式（逗号分隔）">
            <Input name="supported_types" defaultValue={item?.supported_types.join(", ") ?? ""} placeholder="alipay, wxpay" />
          </Field>
          <Switch label="启用该实例" checked={enabled} onChange={setEnabled} />
          <Switch label="支持退款" checked={refundEnabled} onChange={setRefundEnabled} />
          <Switch label="允许用户自助申请退款" checked={allowUserRefund} onChange={setAllowUserRefund} />
          <ErrorLine value={op.error} />
        </Form>
      </Overlay>
      {pending && (
        <StepUpDialog
          title={item ? "更新支付实例" : "创建支付实例"}
          labels={[String(pending.name ?? "")]}
          actionLabel="保存"
          busy={op.busy}
          error={op.error}
          fieldErrors={op.fieldErrors}
          onClose={() => { op.clearError(); setPending(undefined); }}
          onConfirm={({totp}) => void op.run(async () => {
            const url = item ? `/admin/payment/providers/${item.id}` : "/admin/payment/providers";
            const method = item ? "PUT" : "POST";
            await api(withSiteKey(url, siteKey), paymentProviderInstanceSchema, method, {...pending, ...(totp ? {totp} : {})});
            setPending(undefined);
            onSaved();
          })}
        />
      )}
    </>
  );
}
