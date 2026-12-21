import {useEffect, useState} from "react";
import {X} from "lucide-react";
import {api} from "@/lib/http";
import {entityLabel} from "@/lib/format";
import {empty} from "@/schemas";
import {ledgerSettings, type LedgerSettings} from "@/schemas/ledger";
import {fromMicros, parseUsdToMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge, Button, Field, Form, FormGrid, FormSection, InlineStack, Input, InsetRow, Resource,
  SaveBar, Switch, UserSelect, toast,
} from "@/ui";

export const ledgerSettingsSection = {id: "ledger", title: "上游账本"} as const;

type NumberKey = Exclude<keyof LedgerSettings, "show_profit" | "excluded_self_user_ids">;

const numberFields: {key: NumberKey; label: string; suffix: string; step: string; min: number; max: number}[] = [
  {key: "deviation_pct", label: "偏差百分比", suffix: "%", step: "any", min: 0, max: 1000},
  {key: "deviation_min_micros", label: "偏差最低金额", suffix: "$", step: "any", min: 0, max: 1_000_000},
  {key: "runway_hours", label: "可撑小时预警线", suffix: "小时", step: "any", min: 0, max: 8760},
  {key: "failure_threshold", label: "连续失败告警阈值", suffix: "次", step: "1", min: 1, max: 100},
  {key: "hour_retention_days", label: "小时账本保留", suffix: "天", step: "1", min: 7, max: 3650},
  {key: "sample_retention_days", label: "余额采样保留", suffix: "天", step: "1", min: 1, max: 365},
];

function sameUserIDs(a: readonly number[] | null | undefined, b: readonly number[] | null | undefined): boolean {
  const left = [...new Set(a ?? [])].sort((x, y) => x - y);
  const right = [...new Set(b ?? [])].sort((x, y) => x - y);
  return left.length === right.length && left.every((id, index) => id === right[index]);
}

export function LedgerSettingsSection({onDirty}: {onDirty: (dirty: boolean) => void}) {
  const [revision, revise] = useState(0);
  const settings = useResource(() => api("/admin/ledger/settings", ledgerSettings), "ledger-settings", true, revision);
  const [draft, setDraft] = useState<Partial<LedgerSettings>>({});
  const [userLabels, setUserLabels] = useState<Record<number, string>>({});
  const save = useAction();
  const keys = Object.keys(draft);
  const dirty = keys.length > 0;
  useEffect(() => { onDirty(dirty); }, [dirty, onDirty]);
  useEffect(() => () => onDirty(false), [onDirty]);

  function change<K extends keyof LedgerSettings>(base: LedgerSettings, key: K, value: LedgerSettings[K]) {
    setDraft(previous => {
      const next = {...previous, [key]: value};
      const same = key === "excluded_self_user_ids"
        ? sameUserIDs(base.excluded_self_user_ids, value as number[] | null | undefined)
        : base[key] === value;
      if (same) delete next[key];
      return next;
    });
  }

  return (
    <Resource state={settings}>
      {value => {
        const current = {...value, ...draft} as LedgerSettings;
        const excludedIDs = current.excluded_self_user_ids ?? [];
        return (
          <Form
            busy={save.busy}
            errors={save.fieldErrors}
            className="setting-fields"
            noValidate
            onSubmit={() => {
              if (!dirty) return;
              void save.run(async () => {
                await api("/admin/ledger/settings", empty, "PUT", {
                  ...current,
                  excluded_self_user_ids: excludedIDs,
                });
                setDraft({});
                toast("账本设置已保存");
                revise(n => n + 1);
              });
            }}
          >
            <FormSection title="展示与自用排除">
              <InsetRow label="显示毛利">
                <Switch hideLabel label="显示毛利" checked={current.show_profit} onChange={next => change(value, "show_profit", next)} />
              </InsetRow>
              <Field label="自用排除用户（默认不计入对外毛利）" name="excluded_self_user_ids">
                <UserSelect
                  value=""
                  placeholder="搜索并添加自用账号…"
                  onChange={(next, label) => {
                    const id = Number(next);
                    if (!Number.isInteger(id) || id < 1 || excludedIDs.includes(id)) return;
                    if (label) setUserLabels(prev => ({...prev, [id]: label}));
                    change(value, "excluded_self_user_ids", [...excludedIDs, id]);
                  }}
                />
                {excludedIDs.length > 0 && (
                  <InlineStack wrap>
                    {excludedIDs.map(id => (
                      <Badge key={id} variant="tag" tone="neutral">
                        <span>{entityLabel(userLabels[id])}</span>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          aria-label={`移除用户 ${entityLabel(userLabels[id])}`}
                          onClick={() => change(value, "excluded_self_user_ids", excludedIDs.filter(item => item !== id))}
                        >
                          <X aria-hidden />
                        </Button>
                      </Badge>
                    ))}
                  </InlineStack>
                )}
              </Field>
            </FormSection>
            <FormSection title="告警阈值与保留">
              <FormGrid>
                {numberFields.map(field => {
                  const isMicros = field.key === "deviation_min_micros";
                  const displayValue = isMicros
                    ? String(fromMicros(current.deviation_min_micros) ?? 0)
                    : String(current[field.key]);
                  return (
                    <Field key={field.key} label={field.label} name={field.key}>
                      <Input
                        aria-label={field.label}
                        type="number"
                        suffix={field.suffix}
                        step={field.step}
                        min={field.min}
                        max={field.max}
                        value={displayValue}
                        onChange={event => {
                          const raw = event.target.value;
                          if (isMicros) {
                            const micros = raw === "" ? 0 : (parseUsdToMicros(raw, false) ?? current.deviation_min_micros);
                            change(value, "deviation_min_micros", micros);
                          } else {
                            change(value, field.key, raw === "" ? 0 : Number(raw));
                          }
                        }}
                      />
                    </Field>
                  );
                })}
              </FormGrid>
            </FormSection>
            <SaveBar
              dirty={dirty}
              dirtyCount={keys.length}
              busy={save.busy}
              error={save.error}
              onReset={() => { setDraft({}); save.clearError(); }}
            />
          </Form>
        );
      }}
    </Resource>
  );
}
