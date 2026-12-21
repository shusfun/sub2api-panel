import {useId, useState} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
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
  formatMicrosInput,
  Input,
  MoneyInput,
  Overlay,
  RefreshButton,
  Resource,
  Select,
  Stack,
  StepUpDialog,
  Switch,
  Textarea,
  toast,
  useSiteKey,
  validateMoneyMicros,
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

type BonusTierDraft = {
  id: number;
  minAmountRaw: string;
  bonusPercent: string;
};

function PaymentConfigForm({cfg, siteKey, onSaved}: {cfg: PaymentConfig; siteKey: string; onSaved: () => void}) {
  const formID = useId();
  const [enabled, setEnabled] = useState(cfg.enabled);
  const [balanceDisabled, setBalanceDisabled] = useState(cfg.balance_disabled);
  const [bonusMode, setBonusMode] = useState<"bonus" | "discount">(cfg.recharge_bonus_mode ?? "bonus");
  const [bonusNotice, setBonusNotice] = useState(cfg.recharge_bonus_notice ?? "");
  const [nextTierID, setNextTierID] = useState(() => (cfg.recharge_bonus_tiers?.length ?? 0) + 1);
  const [bonusTiers, setBonusTiers] = useState<BonusTierDraft[]>(() =>
    (cfg.recharge_bonus_tiers ?? []).map((tier, idx) => ({
      id: idx + 1,
      minAmountRaw: formatMicrosInput(tier.min_amount_micros),
      bonusPercent: String(Math.round(tier.bonus_percent)),
    })),
  );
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
            const minCheck = validateMoneyMicros(String(fd.get("min_amount") ?? "0"));
            const maxCheck = validateMoneyMicros(String(fd.get("max_amount") ?? "0"));
            const dailyCheck = validateMoneyMicros(String(fd.get("daily_limit") ?? "0"));
            if (minCheck.error || maxCheck.error || dailyCheck.error || minCheck.micros === null || maxCheck.micros === null || dailyCheck.micros === null || (maxCheck.micros > 0 && minCheck.micros > maxCheck.micros)) {
              toast(minCheck.error || maxCheck.error || dailyCheck.error || "请填写合法的最小/最大支付金额与单日限额", "error");
              return;
            }
            const tiersPayload: Array<{min_amount_micros: number; bonus_percent: number}> = [];
            const seenMin = new Set<number>();
            for (const tier of bonusTiers) {
              const tierMinCheck = validateMoneyMicros(tier.minAmountRaw, {required: true, allowZero: true, minMicros: 0});
              if (tierMinCheck.error || tierMinCheck.micros === null) {
                toast(tierMinCheck.error || "请填写合法的充值优惠阶梯门槛金额", "error");
                return;
              }
              if (seenMin.has(tierMinCheck.micros)) {
                toast("充值优惠阶梯的门槛金额不能重复", "error");
                return;
              }
              seenMin.add(tierMinCheck.micros);
              const pctRaw = tier.bonusPercent.trim();
              const pct = Number(pctRaw);
              if (!pctRaw || !Number.isInteger(pct) || pct < 0 || pct > 1000) {
                toast("充值优惠百分比需为 0–1000 之间的整数", "error");
                return;
              }
              if (bonusMode === "discount" && pct >= 100) {
                toast("折扣模式下百分比必须小于 100", "error");
                return;
              }
              tiersPayload.push({min_amount_micros: tierMinCheck.micros, bonus_percent: pct});
            }
            op.clearError();
            setPending({
              enabled,
              balance_disabled: balanceDisabled,
              min_amount_micros: minCheck.micros,
              max_amount_micros: maxCheck.micros,
              daily_limit_micros: dailyCheck.micros,
              order_timeout_minutes: Number(fd.get("order_timeout_minutes") ?? 0),
              max_pending_orders: Number(fd.get("max_pending_orders") ?? 0),
              recharge_bonus_mode: bonusMode,
              recharge_bonus_notice: bonusNotice.trim(),
              recharge_bonus_tiers: tiersPayload,
            });
          }}
        >
          <FormGrid cols={3}>
            <Field label="最小金额"><MoneyInput name="min_amount" defaultMicros={cfg.min_amount_micros} /></Field>
            <Field label="最大金额"><MoneyInput name="max_amount" defaultMicros={cfg.max_amount_micros} /></Field>
            <Field label="单日限额"><MoneyInput name="daily_limit" defaultMicros={cfg.daily_limit_micros} /></Field>
            <Field label="订单超时（分钟）"><Input name="order_timeout_minutes" type="number" min="0" defaultValue={String(cfg.order_timeout_minutes)} /></Field>
            <Field label="最大待支付单数"><Input name="max_pending_orders" type="number" min="0" defaultValue={String(cfg.max_pending_orders)} /></Field>
            <Field label="负载均衡策略"><Input value={cfg.load_balance_strategy || "—"} readOnly /></Field>
          </FormGrid>
          <Switch label="启用在线支付" checked={enabled} onChange={setEnabled} />
          <Switch label="禁用余额充值" checked={balanceDisabled} onChange={setBalanceDisabled} />
          <FormSection title="充值优惠阶梯">
            <FormGrid cols={2}>
              <Field label="优惠模式">
                <Select value={bonusMode} onChange={e => setBonusMode(e.target.value as "bonus" | "discount")}>
                  <option value="bonus">赠金模式（额外赠送余额）</option>
                  <option value="discount">折扣模式（实付金额打折）</option>
                </Select>
              </Field>
            </FormGrid>
            <Field label="活动公告（支持 Markdown）">
              <Textarea rows={3} value={bonusNotice} onChange={e => setBonusNotice(e.target.value)} maxLength={10000} placeholder="可选：展示在充值页面的活动说明" />
            </Field>
            <Stack>
              {bonusTiers.map(tier => (
                <FormGrid key={tier.id} cols={3}>
                  <Field label="门槛金额">
                    <MoneyInput
                      value={tier.minAmountRaw}
                      required
                      allowZero
                      minMicros={0}
                      onValueChange={raw => {
                        setBonusTiers(prev => prev.map(item => (
                          item.id === tier.id ? {...item, minAmountRaw: raw} : item
                        )));
                      }}
                    />
                  </Field>
                  <Field label={bonusMode === "discount" ? "折扣百分比" : "赠送百分比"}>
                    <Input
                      type="number"
                      step="1"
                      min="0"
                      max={bonusMode === "discount" ? "99" : "1000"}
                      suffix="%"
                      value={tier.bonusPercent}
                      onChange={e => {
                        const val = e.target.value;
                        setBonusTiers(prev => prev.map(item => (
                          item.id === tier.id ? {...item, bonusPercent: val} : item
                        )));
                      }}
                    />
                  </Field>
                  <Field label="操作">
                    <Button
                      type="button"
                      size="sm"
                      variant="danger-outline"
                      onClick={() => setBonusTiers(prev => prev.filter(item => item.id !== tier.id))}
                    >
                      删除档位
                    </Button>
                  </Field>
                </FormGrid>
              ))}
              <div>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={bonusTiers.length >= 20}
                  onClick={() => {
                    setBonusTiers(prev => [...prev, {id: nextTierID, minAmountRaw: "0", bonusPercent: "0"}]);
                    setNextTierID(id => id + 1);
                  }}
                >
                  添加优惠档位
                </Button>
              </div>
            </Stack>
          </FormSection>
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
