import {useId, useState} from "react";
import {History, Pencil, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {empty} from "@/schemas";
import {count, date, dateTimeInputSeconds, dateTimeInputValue, entityLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction, useDebouncedValue} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {
  Button, ConfirmDialog, DatePicker, EmptyState, EntityLink, ErrorLine, Field, FilterBar, FilterSlot, Form, FormGrid,
  Input, MoneyInput, Overlay, RefreshButton, RemoteTable, SearchInput, SecretRevealDialog,
  Select, Status, Switch, Textarea, WorkspaceStage, expiryDateTimePresets, toast, useSiteKey, validateMoneyMicros, withSiteKey, type Column,
} from "@/ui";

const base = "/admin/promo-codes";
const promoCode = z.object({
  id: z.number(), code: z.string(), status: z.string(), bonus_amount_micros: z.number().int().safe(), max_uses: z.number(),
  used_count: z.number(), expires_at: z.string().nullish(), notes: z.string(),
}).strict();
const newPromoCode = z.object({code: z.string().min(1)});
const usage = z.object({id: z.number(), user_id: z.number(), user_email: z.string().optional(), bonus_amount_micros: z.number().int().safe(), used_at: z.string()}).strict();
type PromoCode = z.infer<typeof promoCode>;

const usageColumns: Column<z.infer<typeof usage>>[] = [
  {id: "user", title: "兑换用户", width: "primary", render: row => <EntityLink kind="user" id={row.user_id} label={entityLabel(row.user_email)} />},
  {id: "bonus", title: "入账金额", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.bonus_amount_micros)}</span>},
  {id: "date", title: "使用时间", width: "time", render: row => <span className="code-mono text-fine weir-digits">{date(row.used_at)}</span>},
];

export function PromoCodes() {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("codes", siteKey).can("promo_write");
  const [revision, revise] = useState(0);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [editing, edit] = useState<{row?: PromoCode}>();
  const [usageFor, setUsage] = useState<PromoCode>();
  const [removing, remove] = useState<PromoCode>();
  const [generated, setGenerated] = useState("");
  const removal = useAction();
  const debounced = useDebouncedValue(search.trim());
  const path = base + "?" + new URLSearchParams({search: debounced, status});

  const columns: Column<PromoCode>[] = [
    {
      id: "code",
      title: "优惠码",
      width: "primary",
      render: row => <code className="code-mono">{row.code}</code>,
    },
    {
      id: "status",
      title: "启用",
      width: "status",
      align: "center",
      render: row => canWrite ? (
        <Switch
          hideLabel
          checked={row.status === "active"}
          disabled={removal.busy}
          label={`${row.status === "active" ? "停用" : "启用"}优惠码 ${row.code}`}
          onChange={checked => void removal.run(async () => {
            await api(withSiteKey(base + "/" + row.id, siteKey), empty, "PUT", {
              bonus_amount_micros: row.bonus_amount_micros,
              max_uses: row.max_uses,
              notes: row.notes,
              expires_at: row.expires_at ? Math.floor(new Date(row.expires_at).getTime() / 1000) : 0,
              status: checked ? "active" : "disabled",
            });
            revise(v => v + 1);
            toast(checked ? "优惠码已启用" : "优惠码已停用");
          })}
        />
      ) : (
        <Status value={row.status === "active" ? "active" : "disabled"} />
      ),
    },
    {id: "amount", title: "赠送余额", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.bonus_amount_micros)}</span>},
    {id: "uses", title: "已用 / 上限", width: "number", align: "number", hideWhenCompact: true, render: row => <span className="weir-digits">{count.format(row.used_count) + " / " + (row.max_uses ? count.format(row.max_uses) : "不限")}</span>},
    {id: "expiry", title: "到期时间", width: "time", hideWhenNarrow: true, render: row => <span className="code-mono text-fine weir-digits">{row.expires_at ? date(row.expires_at) : "长期"}</span>},
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        <div className="row-actions">
          <Button variant="ghost" size="icon-sm" title="使用记录" aria-label="使用记录" onClick={() => setUsage(row)}><History aria-hidden /></Button>
          {canWrite && (
            <>
              <Button variant="ghost" size="icon-sm" title="编辑优惠码" aria-label="编辑优惠码" onClick={() => edit({row})}><Pencil aria-hidden /></Button>
              <Button variant="ghost" size="icon-sm" title="删除优惠码" aria-label="删除优惠码" onClick={() => { removal.clearError(); remove(row); }}><Trash2 aria-hidden /></Button>
            </>
          )}
        </div>
      ),
    },
  ];

  return <WorkspaceStage flush>
    <FilterBar sticky>
      <div className="obs-filter-row">
        <SearchInput value={search} onChange={setSearch} placeholder="搜索优惠码或备注" />
        <FilterSlot>
          <Select aria-label="优惠码状态" value={status} onChange={event => setStatus(event.target.value)}>
            <option value="">全部状态</option><option value="active">已启用</option><option value="disabled">已停用</option>
          </Select>
        </FilterSlot>
        <div className="obs-filter-spacer">
          <RefreshButton iconOnly size="default" variant="ghost" label="刷新优惠码" onClick={() => revise(v => v + 1)} />
          {canWrite && <Button onClick={() => edit({})}>创建优惠码</Button>}
        </div>
      </div>
    </FilterBar>
    <div className="swift-pane-table">
      <RemoteTable
        path={path}
        schema={promoCode}
        columns={columns}
        rowID={row => row.id}
        pinActions
        label="优惠码"
        revision={revision}
        empty={<EmptyState title="暂无优惠码" action={canWrite ? <Button size="sm" variant="outline" onClick={() => edit({})}>创建优惠码</Button> : undefined} />}
      />
    </div>
    {editing && <PromoEditor row={editing.row} onClose={() => edit(undefined)} onSaved={code => {
      edit(undefined);
      revise(value => value + 1);
      if (code) setGenerated(code);
      else toast("优惠码已保存");
    }} />}
    <SecretRevealDialog
      open={Boolean(generated)}
      title="优惠码已创建"
      label="注册优惠码"
      value={generated}
      onClose={() => setGenerated("")}
    />
    {usageFor && <Overlay open drawer title="优惠码使用记录" onClose={() => setUsage(undefined)}>
      <RemoteTable path={base + "/" + usageFor.id + "/usages"} schema={usage} columns={usageColumns} rowID={row => row.id} label="优惠码使用记录" />
    </Overlay>}
    {removing && <ConfirmDialog open title="删除优惠码" description="删除后，此优惠码将无法继续用于注册赠送。" confirm="删除优惠码"
      busy={removal.busy} error={removal.error} onClose={() => remove(undefined)} onConfirm={() => void removal.run(async () => {
        await api(withSiteKey(base + "/" + removing.id, siteKey), empty, "DELETE");
        remove(undefined);
        revise(value => value + 1);
        toast("优惠码已删除");
      })} />}
  </WorkspaceStage>;
}

function PromoEditor({row, onClose, onSaved}: {row?: PromoCode; onClose: () => void; onSaved: (code?: string) => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const action = useAction();
  return <Overlay open drawer title={row ? "编辑优惠码" : "创建优惠码"} busy={action.busy} onClose={onClose}
    footer={<>
      <Button variant="ghost" onClick={onClose}>取消</Button>
      <Button type="submit" form={formID} busy={action.busy}>{row ? "保存优惠码" : "生成优惠码"}</Button>
    </>}>
    <Form id={formID} busy={action.busy} errors={action.fieldErrors} onSubmit={event => {
      const data = new FormData(event.currentTarget);
      void action.run(async () => {
        const code = String(data.get("code") ?? "").trim();
        const rawBonus = String(data.get("bonus_amount") ?? "").trim();
        const bonusCheck = validateMoneyMicros(rawBonus, {required: true, allowZero: Boolean(row), minMicros: row ? 0 : 1});
        const rawMaxUses = String(data.get("max_uses") ?? "").trim();
        const maxUses = rawMaxUses === "" ? 0 : Number(rawMaxUses);
        if (bonusCheck.error || bonusCheck.micros === null) {
          throw new Error(bonusCheck.error || (row ? "赠送余额必须为不小于 0 的有效金额（最多 6 位小数）" : "赠送余额必须大于 0（最多 6 位小数）"));
        }
        if (!Number.isInteger(maxUses) || maxUses < 0) {
          throw new Error("使用次数上限必须为不小于 0 的整数");
        }
        const input = {
          code: code || undefined,
          bonus_amount_micros: bonusCheck.micros,
          max_uses: maxUses,
          notes: String(data.get("notes") ?? ""),
          expires_at: dateTimeInputSeconds(data.get("expires_at")),
        };
        if (row) {
          await api(withSiteKey(base + "/" + row.id, siteKey), empty, "PUT", {...input, expires_at: input.expires_at ?? 0, status: data.get("status")});
          onSaved();
        } else {
          const created = await api(withSiteKey(base, siteKey), newPromoCode, "POST", input);
          onSaved(created.code);
        }
      });
    }}>
      <Field
        label={row ? "重置优惠码（选填）" : "自定义优惠码"}
        hint={row ? `当前掩码：${row.code}，留空保持原优惠码不变` : "留空由系统随机生成"}
      >
        <Input
          name="code"
          defaultValue=""
          placeholder={row ? "留空保持原优惠码不变" : "例如：WELCOME2026"}
          autoComplete="off"
        />
      </Field>
      <FormGrid>
        <Field label="赠送余额"><MoneyInput name="bonus_amount" prefix={null} suffix="USD" allowZero={Boolean(row)} minMicros={row ? 0 : 1} defaultMicros={row ? row.bonus_amount_micros : undefined} required /></Field>
        <Field label="使用次数上限" hint="0 表示不限次数"><Input type="number" name="max_uses" suffix="次" min={0} defaultValue={row?.max_uses ?? 0} required /></Field>
        <Field label="到期时间" hint="留空长期有效"><DatePicker mode="datetime" withSeconds name="expires_at" defaultValue={dateTimeInputValue(row?.expires_at)} presets={expiryDateTimePresets} /></Field>
        {row && <Field label="状态"><Select name="status" defaultValue={row.status === "disabled" ? "disabled" : "active"}>
          <option value="active">已启用</option><option value="disabled">已停用</option>
        </Select></Field>}
      </FormGrid>
      <Field label="备注"><Textarea name="notes" defaultValue={row?.notes} /></Field>
      <ErrorLine value={action.error} />
    </Form>
  </Overlay>;
}
