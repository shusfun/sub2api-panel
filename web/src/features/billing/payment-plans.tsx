import {useId, useState} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {moneyMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {empty, paymentPlanSchema} from "@/schemas";
import {
  Badge,
  Button,
  DataTable,
  EmptyState,
  ErrorLine,
  Field,
  Form,
  FormGrid,
  GroupSelect,
  InlineStack,
  Input,
  MoneyInput,
  Overlay,
  RefreshButton,
  Resource,
  Stack,
  StepUpDialog,
  Switch,
  toast,
  useSiteKey,
  validateMoneyMicros,
  withSiteKey,
  type Column,
} from "@/ui";

type PlanRow = z.infer<typeof paymentPlanSchema>;

export function PaymentPlansPanel() {
  const siteKey = useSiteKey();
  const [revision, revise] = useState(0);
  const [editing, setEditing] = useState<PlanRow | "new">();
  const [deleting, setDeleting] = useState<PlanRow>();
  const action = useAction();
  const path = withSiteKey("/admin/payment/plans", siteKey);
  const state = useResource(() => api(path, z.array(paymentPlanSchema)), path, true, revision);
  const refresh = () => revise(v => v + 1);

  const columns: Column<PlanRow>[] = [
    {id: "name", title: "套餐名称", width: "primary", render: r => <strong>{r.name}</strong>},
    {id: "group", title: "绑定分组", width: "text", render: r => r.group_name || `#${r.group_id}`},
    {
      id: "price",
      title: "售价",
      width: "number",
      align: "number",
      render: r => (
        <InlineStack density="compact" justify="end">
          {r.original_price_micros != null && r.original_price_micros > 0 && (
            <span className="weir-digits line-through muted text-fine">{moneyMicros(r.original_price_micros)}</span>
          )}
          <span className="weir-digits">{moneyMicros(r.price_micros)}</span>
        </InlineStack>
      ),
    },
    {id: "validity", title: "有效期", width: "short", render: r => `${r.validity_days} ${r.validity_unit || "day"}`},
    {id: "sale", title: "状态", width: "status", align: "center", render: r => <Badge variant="soft" tone={r.for_sale ? "ok" : "neutral"}>{r.for_sale ? "在售" : "下架"}</Badge>},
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
      <div className="obs-filter-row">
        <div className="obs-filter-spacer">
          <RefreshButton iconOnly size="default" variant="ghost" label="刷新套餐" onClick={refresh} />
          <Button size="sm" onClick={() => setEditing("new")}><Plus aria-hidden />新建套餐</Button>
        </div>
      </div>

      <Resource state={state}>
        {rows => (
          <DataTable
            label="订阅套餐"
            rows={rows}
            rowID={r => r.id}
            columns={columns}
            empty={<EmptyState title="暂无订阅套餐" action={<Button size="sm" variant="outline" onClick={() => setEditing("new")}><Plus aria-hidden />新建套餐</Button>} />}
          />
        )}
      </Resource>

      {editing && (
        <PlanFormDialog
          plan={editing === "new" ? undefined : editing}
          siteKey={siteKey}
          onClose={() => setEditing(undefined)}
          onSaved={() => { setEditing(undefined); toast(editing === "new" ? "订阅套餐已创建" : "订阅套餐已更新"); refresh(); }}
        />
      )}

      {deleting && (
        <StepUpDialog
          title="删除订阅套餐"
          critical
          labels={[deleting.name]}
          actionLabel="删除"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => { action.clearError(); setDeleting(undefined); }}
          onConfirm={({totp}) => void action.run(async () => {
            await api(withSiteKey(`/admin/payment/plans/${deleting.id}`, siteKey), empty, "DELETE", totp ? {totp} : undefined);
            setDeleting(undefined);
            toast("订阅套餐已删除");
            refresh();
          })}
        />
      )}
    </Stack>
  );
}

function PlanFormDialog({
  plan,
  siteKey,
  onClose,
  onSaved,
}: {
  plan?: PlanRow;
  siteKey: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const formID = useId();
  const [groupID, setGroupID] = useState(plan ? String(plan.group_id) : "");
  const [forSale, setForSale] = useState(plan ? plan.for_sale : true);
  const [pendingBody, setPendingBody] = useState<Record<string, unknown>>();
  const op = useAction();

  return (
    <>
      <Overlay
        open
        title={plan ? `编辑套餐 · ${plan.name}` : "新建订阅套餐"}
        onClose={onClose}
        busy={op.busy}
        footer={
          <>
            <Button variant="outline" onClick={onClose}>取消</Button>
            <Button type="submit" form={formID} busy={op.busy}>保存套餐</Button>
          </>
        }
      >
        <Form
          id={formID}
          busy={op.busy}
          onSubmit={e => {
            const fd = new FormData(e.currentTarget);
            const name = String(fd.get("name") ?? "").trim();
            const gid = Number(groupID);
            const priceCheck = validateMoneyMicros(String(fd.get("price") ?? ""), {required: true});
            const origRaw = String(fd.get("original_price") ?? "").trim();
            const origCheck = origRaw === "" ? {micros: null, error: ""} : validateMoneyMicros(origRaw);
            const validityDays = Number(fd.get("validity_days"));
            if (!name || !gid || priceCheck.error || priceCheck.micros === null || origCheck.error || !Number.isInteger(validityDays) || validityDays < 1) {
              toast(priceCheck.error || origCheck.error || "请填写完整的套餐信息", "error");
              return;
            }
            op.clearError();
            setPendingBody({
              group_id: gid,
              name,
              description: String(fd.get("description") ?? ""),
              price_micros: priceCheck.micros,
              original_price_micros: origCheck.micros,
              currency: String(fd.get("currency") ?? "USD").trim() || "USD",
              validity_days: validityDays,
              for_sale: forSale,
              sort_order: Number(fd.get("sort_order") ?? 0) || 0,
            });
          }}
        >
          <FormGrid cols={2}>
            <Field label="套餐名称"><Input name="name" defaultValue={plan?.name ?? ""} required maxLength={120} /></Field>
            <Field label="绑定订阅分组"><GroupSelect value={groupID} subscriptionOnly onChange={setGroupID} /></Field>
            <Field label="售价"><MoneyInput name="price" defaultMicros={plan ? plan.price_micros : 10_000_000} required /></Field>
            <Field label="原价（选填）"><MoneyInput name="original_price" defaultMicros={plan?.original_price_micros ?? null} placeholder="留空无原价" /></Field>
            <Field label="币种"><Input name="currency" defaultValue={plan?.currency || "USD"} maxLength={10} /></Field>
            <Field label="有效期（天）"><Input name="validity_days" type="number" min="1" max="36500" defaultValue={plan ? String(plan.validity_days) : "30"} required /></Field>
            <Field label="排序值"><Input name="sort_order" type="number" defaultValue={plan ? String(plan.sort_order) : "0"} /></Field>
          </FormGrid>
          <Field label="套餐说明"><Input name="description" defaultValue={plan?.description ?? ""} /></Field>
          <Switch label="上架销售" checked={forSale} onChange={setForSale} />
          <ErrorLine value={op.error} />
        </Form>
      </Overlay>
      {pendingBody && (
        <StepUpDialog
          title={plan ? "更新订阅套餐" : "创建订阅套餐"}
          labels={[String(pendingBody.name ?? "")]}
          actionLabel="保存"
          busy={op.busy}
          error={op.error}
          fieldErrors={op.fieldErrors}
          onClose={() => { op.clearError(); setPendingBody(undefined); }}
          onConfirm={({totp}) => void op.run(async () => {
            const url = plan ? `/admin/payment/plans/${plan.id}` : "/admin/payment/plans";
            const method = plan ? "PUT" : "POST";
            await api(withSiteKey(url, siteKey), paymentPlanSchema, method, {...pendingBody, ...(totp ? {totp} : {})});
            setPendingBody(undefined);
            onSaved();
          })}
        />
      )}
    </>
  );
}
