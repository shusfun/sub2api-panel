import {useState} from "react";
import {api} from "@/lib/http";
import {date, dateInputValue, smartMoney} from "@/lib/format";
import {useAction} from "@/lib/requests";
import {empty} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Button, CollapsibleSection, DatePicker, ErrorLine, Field, Form, FormActions, FormGrid, FormSection,
  GroupSelect, Input, InsetGroup, InsetRow, Switch, Textarea, expiryDatePresets,
} from "@/ui";
import type {KeyItem} from "./index";

export function parseKeyLines(value: string) {
  return value.split(/\r?\n/).map(item => item.trim()).filter(Boolean);
}

export function KeyInspectorForm({row, admin, onSaved}: {row: KeyItem; admin: boolean; onSaved: () => void}) {
  const save = useAction();
  const [name, setName] = useState(row.name);
  const [groupID, setGroupID] = useState(row.group_id ? String(row.group_id) : "");
  const [quota, setQuota] = useState(String(row.quota));
  const [limit5h, setLimit5h] = useState(String(row.rate_limit_5h));
  const [limit1d, setLimit1d] = useState(String(row.rate_limit_1d));
  const [limit7d, setLimit7d] = useState(String(row.rate_limit_7d));
  const [expiresAt, setExpiresAt] = useState(dateInputValue(row.expires_at));
  const [resetQuota, setResetQuota] = useState(false);
  const [resetWindows, setResetWindows] = useState(false);
  const [whitelist, setWhitelist] = useState(row.ip_whitelist.join("\n"));
  const [blacklist, setBlacklist] = useState(row.ip_blacklist.join("\n"));

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        const trimmedName = name.trim();
        if (!trimmedName) throw new Error("请输入密钥名称");
        const qVal = Number(quota || 0);
        const l5h = Number(limit5h || 0);
        const l1d = Number(limit1d || 0);
        const l7d = Number(limit7d || 0);
        if (![qVal, l5h, l1d, l7d].every(v => Number.isFinite(v) && v >= 0)) {
          throw new Error("额度与窗口限额必须为非负有效数字");
        }
        await api(`/keys/${row.id}`, empty, "PUT", {
          name: trimmedName,
          ...(groupID ? {group_id: Number(groupID)} : {clear_group: true}),
          quota: qVal,
          rate_limit_5h: l5h,
          rate_limit_1d: l1d,
          rate_limit_7d: l7d,
          ...(expiresAt ? {expires_at: `${expiresAt}T23:59:59Z`} : {clear_expires: true}),
          ...(resetQuota ? {reset_quota: true} : {}),
          ...(resetWindows ? {reset_rate_limit_usage: true} : {}),
          ip_whitelist: parseKeyLines(whitelist),
          ip_blacklist: parseKeyLines(blacklist),
        });
        setResetQuota(false);
        setResetWindows(false);
        onSaved();
      })}
    >
      <InsetGroup title="实时运行状态">
        <InsetRow label="今日 / 累计实际扣费">
          <span className="weir-digits">
            {row.today_actual_cost === null ? "—" : smartMoney(row.today_actual_cost)} / {row.total_actual_cost === null ? "—" : smartMoney(row.total_actual_cost)}
          </span>
        </InsetRow>
        <InsetRow label="当前并发连接"><span className="weir-digits">{row.current_concurrency}</span></InsetRow>
        <InsetRow label="最近调用">
          <span className="code-mono text-fine">{row.last_used_at ? date(row.last_used_at) : "尚未使用"}{row.last_used_ip ? ` · ${row.last_used_ip}` : ""}</span>
        </InsetRow>
        <InsetRow label="账单下钻">
          <Button size="xs" variant="outline" onClick={() => navigateTo("usage", {user: admin ? "self" : undefined, key: row.id})}>
            查看该 Key 趋势与明细 →
          </Button>
        </InsetRow>
      </InsetGroup>

      <FormSection title="名称与分组绑定">
        <Field label="名称">
          <Input required maxLength={100} value={name} onChange={e => setName(e.target.value)} />
        </Field>
        <Field label="调用分组">
          <GroupSelect variant="cards" admin={false} value={groupID} placeholder="不绑定特定分组" onChange={setGroupID} />
        </Field>
      </FormSection>

      <FormSection title="额度与窗口限流（0 表示不限）">
        <FormGrid>
          <Field label="总额度" hint={`已用 ${smartMoney(row.quota_used)}`}>
            <Input type="number" prefix="$" min="0" step="0.01" value={quota} onChange={e => setQuota(e.target.value)} />
          </Field>
          <Field label="5 小时限额" hint={`当前 ${smartMoney(row.usage_5h)}`}>
            <Input type="number" prefix="$" min="0" step="0.01" value={limit5h} onChange={e => setLimit5h(e.target.value)} />
          </Field>
          <Field label="24 小时限额" hint={`当前 ${smartMoney(row.usage_1d)}`}>
            <Input type="number" prefix="$" min="0" step="0.01" value={limit1d} onChange={e => setLimit1d(e.target.value)} />
          </Field>
          <Field label="7 天限额" hint={`当前 ${smartMoney(row.usage_7d)}`}>
            <Input type="number" prefix="$" min="0" step="0.01" value={limit7d} onChange={e => setLimit7d(e.target.value)} />
          </Field>
        </FormGrid>
        <Field label="到期日期（留空永不过期）">
          <div className="row-field"><DatePicker value={expiresAt} placeholder="永不过期" presets={expiryDatePresets} onChange={setExpiresAt} /></div>
        </Field>
        <InsetRow label="保存时清零累计已用额度">
          <Switch label="重置总额度计数" checked={resetQuota} onChange={setResetQuota} />
        </InsetRow>
        <InsetRow label="保存时清零 5h/1d/7d 窗口计数">
          <Switch label="重置窗口计数" checked={resetWindows} onChange={setResetWindows} />
        </InsetRow>
      </FormSection>

      <CollapsibleSection title="来源 IP 黑白名单" summary={`${row.ip_whitelist.length + row.ip_blacklist.length} 条规则`}>
        <Field label="白名单（每行一个 IP 或 CIDR）">
          <Textarea rows={2} value={whitelist} onChange={e => setWhitelist(e.target.value)} />
        </Field>
        <Field label="黑名单（每行一个 IP 或 CIDR）">
          <Textarea rows={2} value={blacklist} onChange={e => setBlacklist(e.target.value)} />
        </Field>
      </CollapsibleSection>

      <ErrorLine value={save.error} />
      <FormActions>
        <Button type="submit" busy={save.busy}>保存修改</Button>
      </FormActions>
    </Form>
  );
}
