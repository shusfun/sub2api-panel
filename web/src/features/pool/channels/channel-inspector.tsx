import {useRef, useState} from "react";
import {Pencil, Plus, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {money, moneyPerMillion} from "@/lib/money";
import {channelRowSchema, empty} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {useModelCatalog} from "@/lib/model-catalog";
import {usePageAccess} from "@/app/page-access";
import {
  Button,
  CollapsibleSection,
  ConfirmDialog,
  ErrorLine,
  Field,
  Form,
  FormGrid,
  FormSection,
  InlineStack,
  Input,
  InsetGroup,
  InsetRow,
  ModelSelect,
  MultiGroupSelect,
  Resource,
  SaveBar,
  Select,
  Stack,
  Switch,
  platformLabel,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type ChannelRow, type PricingRule} from "@/features/pool/shared";

const TIME_HHMM_RE = /^([01]\d|2[0-3]):[0-5]\d$/;

export function ChannelInspector({
  id,
  revision,
  onChanged,
  onDeleted,
}: {
  id: number;
  revision: number;
  onChanged: () => void;
  onDeleted: () => void;
}) {
  const siteKey = useSiteKey();
  const detailPath = withSiteKey(`/admin/channels/${id}`, siteKey);
  const detail = useResource(() => api(detailPath, channelRowSchema), detailPath, true, revision);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const del = useAction();

  return (
    <Resource state={detail}>
      {ch => (
        <>
          <ChannelEditForm
            key={`${ch.id}-${ch.updated_at ?? revision}`}
            ch={ch}
            revision={revision}
            onSaved={() => {
              toast(`调价模板「${ch.name}」已保存`);
              onChanged();
            }}
            onRequestDelete={() => { del.clearError(); setConfirmDelete(true); }}
          />
          <ConfirmDialog
            open={confirmDelete}
            title="删除调价模板"
            description={`确定删除调价模板「${ch.name}」吗？`}
            confirm="删除"
            busy={del.busy}
            error={del.error}
            onClose={() => { del.clearError(); setConfirmDelete(false); }}
            onConfirm={() => void del.run(async () => {
              await api(withSiteKey(`/admin/channels/${ch.id}`, siteKey), empty, "DELETE");
              setConfirmDelete(false);
              toast(`已删除调价模板「${ch.name}」`);
              onDeleted();
            })}
          />
        </>
      )}
    </Resource>
  );
}

function toPerM(v?: number | null) {
  return v != null ? String(Number((v * 1_000_000).toFixed(6))) : "";
}

function parseNonNegPerM(raw: string, label: string): number | undefined {
  const trimmed = raw.trim();
  if (trimmed === "") return undefined;
  const n = Number(trimmed);
  if (!Number.isFinite(n) || n < 0) throw new Error(`${label} 需为大于等于 0 的数字`);
  return n / 1_000_000;
}

function parseNonNegPrice(raw: string, label: string): number | undefined {
  const trimmed = raw.trim();
  if (trimmed === "") return undefined;
  const n = Number(trimmed);
  if (!Number.isFinite(n) || n < 0) throw new Error(`${label} 需为大于等于 0 的数字`);
  return n;
}

function flattenMapping(map?: Record<string, Record<string, string>>) {
  const out: Array<{platform: string; from: string; to: string}> = [];
  for (const [plat, entries] of Object.entries(map ?? {})) {
    for (const [from, to] of Object.entries(entries)) out.push({platform: plat, from, to});
  }
  return out;
}

function ChannelEditForm({
  ch,
  revision,
  onSaved,
  onRequestDelete,
}: {
  ch: ChannelRow;
  revision: number;
  onSaved: () => void;
  onRequestDelete: () => void;
}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("channels", siteKey).can("write");
  const save = useAction();
  const initialMappings = flattenMapping(ch.model_mapping);
  const [name, setName] = useState(ch.name);
  const [desc, setDesc] = useState(ch.description);
  const [active, setActive] = useState(ch.status === "active");
  const [billingSource, setBillingSource] = useState(ch.billing_model_source || "requested");
  const [restrictModels, setRestrictModels] = useState(ch.restrict_models);
  const [applyToStats, setApplyToStats] = useState(ch.apply_pricing_to_account_stats);
  const [groupIDs, setGroupIDs] = useState<number[]>(ch.group_ids);
  const [pricing, setPricing] = useState<PricingRule[]>(ch.model_pricing);
  const [mappingRows, setMappingRows] = useState<Array<{platform: string; from: string; to: string}>>(initialMappings);

  const [editIdx, setEditIdx] = useState<number | null>(null);
  const [draftPlatform, setDraftPlatform] = useState("openai");
  const [draftModel, setDraftModel] = useState("");
  const [draftMode, setDraftMode] = useState("token");
  const [draftIn, setDraftIn] = useState("");
  const [draftOut, setDraftOut] = useState("");
  const [draftCacheW, setDraftCacheW] = useState("");
  const [draftCacheR, setDraftCacheR] = useState("");
  const [draftImgIn, setDraftImgIn] = useState("");
  const [draftImgOut, setDraftImgOut] = useState("");
  const [draftPerReq, setDraftPerReq] = useState("");
  const [draftIntervalMin, setDraftIntervalMin] = useState("");
  const [draftIntervalIn, setDraftIntervalIn] = useState("");
  const [draftIntervalOut, setDraftIntervalOut] = useState("");
  const [draftTz, setDraftTz] = useState("");
  const [draftPeriodStart, setDraftPeriodStart] = useState("");
  const [draftPeriodEnd, setDraftPeriodEnd] = useState("");
  const [draftPeriodMult, setDraftPeriodMult] = useState("");
  const [draftError, setDraftError] = useState("");

  const pricingModels = useModelCatalog(withSiteKey(`/admin/channels/sync-models?platform=${encodeURIComponent(draftPlatform)}`, siteKey), revision);
  const referencePrice = useAction();
  const priceSelection = useRef(0);

  const isDirty =
    name !== ch.name ||
    desc !== ch.description ||
    active !== (ch.status === "active") ||
    billingSource !== (ch.billing_model_source || "requested") ||
    restrictModels !== ch.restrict_models ||
    applyToStats !== ch.apply_pricing_to_account_stats ||
    JSON.stringify(groupIDs) !== JSON.stringify(ch.group_ids) ||
    JSON.stringify(pricing) !== JSON.stringify(ch.model_pricing) ||
    JSON.stringify(mappingRows) !== JSON.stringify(initialMappings);

  function resetForm() {
    setName(ch.name);
    setDesc(ch.description);
    setActive(ch.status === "active");
    setBillingSource(ch.billing_model_source || "requested");
    setRestrictModels(ch.restrict_models);
    setApplyToStats(ch.apply_pricing_to_account_stats);
    setGroupIDs(ch.group_ids);
    setPricing(ch.model_pricing);
    setMappingRows(initialMappings);
    resetDraft();
    save.clearError();
  }

  const resetDraft = () => {
    priceSelection.current += 1;
    setEditIdx(null);
    setDraftModel("");
    setDraftMode("token");
    setDraftIn("");
    setDraftOut("");
    setDraftCacheW("");
    setDraftCacheR("");
    setDraftImgIn("");
    setDraftImgOut("");
    setDraftPerReq("");
    setDraftIntervalMin("");
    setDraftIntervalIn("");
    setDraftIntervalOut("");
    setDraftTz("");
    setDraftPeriodStart("");
    setDraftPeriodEnd("");
    setDraftPeriodMult("");
    setDraftError("");
  };

  const loadRuleIntoDraft = (idx: number) => {
    priceSelection.current += 1;
    const r = pricing[idx];
    setEditIdx(idx);
    setDraftPlatform(r.platform);
    setDraftModel(r.models.join(", "));
    setDraftMode(r.billing_mode || "token");
    setDraftIn(toPerM(r.input_price));
    setDraftOut(toPerM(r.output_price));
    setDraftCacheW(toPerM(r.cache_write_price));
    setDraftCacheR(toPerM(r.cache_read_price));
    setDraftImgIn(toPerM(r.image_input_price));
    setDraftImgOut(toPerM(r.image_output_price));
    setDraftPerReq(r.per_request_price != null ? String(r.per_request_price) : "");
    const iv = r.intervals?.[0];
    setDraftIntervalMin(iv ? String(iv.min_tokens) : "");
    setDraftIntervalIn(toPerM(iv?.input_price));
    setDraftIntervalOut(toPerM(iv?.output_price));
    setDraftTz(r.time_pricing?.timezone ?? "");
    const tp = r.time_pricing?.periods?.[0];
    setDraftPeriodStart(tp?.start_time ?? "");
    setDraftPeriodEnd(tp?.end_time ?? "");
    setDraftPeriodMult(tp ? String(tp.multiplier) : "");
    setDraftError("");
  };

  async function fillDefaultPrice() {
    if (!draftModel.trim()) return;
    const selection = priceSelection.current;
    const def = await api(
      withSiteKey(`/admin/channels/model-pricing?model=${encodeURIComponent(draftModel.split(",")[0].trim())}`, siteKey),
      z.object({found: z.boolean(), input_price: z.number().optional(), output_price: z.number().optional()}),
    );
    if (selection === priceSelection.current && def.found) {
      if (def.input_price !== undefined) setDraftIn(toPerM(def.input_price));
      if (def.output_price !== undefined) setDraftOut(toPerM(def.output_price));
    }
  }

  function commitRule() {
    try {
      const models = draftModel.split(",").map(s => s.trim()).filter(Boolean);
      if (!models.length) throw new Error("请填写至少一个模型名称");
      const rule: PricingRule = {
        platform: draftPlatform,
        models,
        billing_mode: draftMode,
        input_price: parseNonNegPerM(draftIn, "输入单价"),
        output_price: parseNonNegPerM(draftOut, "输出单价"),
        cache_write_price: parseNonNegPerM(draftCacheW, "缓存写单价"),
        cache_read_price: parseNonNegPerM(draftCacheR, "缓存读单价"),
        image_input_price: parseNonNegPerM(draftImgIn, "图像入单价"),
        image_output_price: parseNonNegPerM(draftImgOut, "图像出单价"),
        per_request_price: parseNonNegPrice(draftPerReq, "按次单价"),
      };
      if (draftIntervalMin.trim() !== "") {
        const minTokens = Number(draftIntervalMin.trim());
        if (!Number.isInteger(minTokens) || minTokens < 0) {
          throw new Error("阶梯起始 Tokens 需为大于等于 0 的整数");
        }
        rule.intervals = [{
          min_tokens: minTokens,
          input_price: parseNonNegPerM(draftIntervalIn, "阶梯输入单价"),
          output_price: parseNonNegPerM(draftIntervalOut, "阶梯输出单价"),
          sort_order: 0,
        }];
      }
      const hasAnyPeriod = Boolean(draftTz.trim() || draftPeriodStart.trim() || draftPeriodEnd.trim() || draftPeriodMult.trim());
      if (hasAnyPeriod) {
        if (!draftTz.trim() || !draftPeriodStart.trim() || !draftPeriodEnd.trim()) {
          throw new Error("配置分时倍率需同时填写时区、开始时间与结束时间");
        }
        if (!TIME_HHMM_RE.test(draftPeriodStart.trim()) || !TIME_HHMM_RE.test(draftPeriodEnd.trim())) {
          throw new Error("分时时段格式需为 HH:MM（如 00:00）");
        }
        const multRaw = draftPeriodMult.trim();
        const mult = multRaw === "" ? 1 : Number(multRaw);
        if (!Number.isFinite(mult) || mult <= 0) {
          throw new Error("时段倍率需为大于 0 的数字");
        }
        rule.time_pricing = {
          timezone: draftTz.trim(),
          periods: [{start_time: draftPeriodStart.trim(), end_time: draftPeriodEnd.trim(), multiplier: mult}],
        };
      }
      if (editIdx !== null) {
        setPricing(pricing.map((item, i) => (i === editIdx ? rule : item)));
      } else {
        setPricing([...pricing, rule]);
      }
      resetDraft();
    } catch (err) {
      setDraftError(err instanceof Error ? err.message : "价目规则格式有误");
    }
  }

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        const trimmedName = name.trim();
        if (!trimmedName) throw new Error("请填写模板名称");
        if (trimmedName.length > 100) throw new Error("模板名称不能超过 100 个字符");
        const modelMapping: Record<string, Record<string, string>> = {};
        for (const row of mappingRows) {
          if (row.platform.trim() && row.from.trim() && row.to.trim()) {
            modelMapping[row.platform.trim()] ??= {};
            modelMapping[row.platform.trim()][row.from.trim()] = row.to.trim();
          }
        }
        await api(withSiteKey(`/admin/channels/${ch.id}`, siteKey), channelRowSchema, "PUT", {
          name: trimmedName,
          description: desc,
          status: active ? "active" : "disabled",
          billing_model_source: billingSource,
          restrict_models: restrictModels,
          apply_pricing_to_account_stats: applyToStats,
          group_ids: groupIDs,
          model_pricing: pricing,
          model_mapping: modelMapping,
        });
        onSaved();
      })}
    >
      <FormSection title="调价模板范围与策略">
        <InsetRow label="启用模板"><Switch hideLabel label="启用调价模板" disabled={!canWrite} checked={active} onChange={setActive} /></InsetRow>
        <Field label="模板名称"><Input required maxLength={100} disabled={!canWrite} value={name} onChange={e => setName(e.target.value)} /></Field>
        <Field label="计费模型名称基准">
          <Select value={billingSource} disabled={!canWrite} onChange={e => setBillingSource(e.target.value)}>
            <option value="requested">请求模型名</option>
            <option value="upstream">上游模型名</option>
            <option value="response_model">响应模型名</option>
          </Select>
        </Field>
        <InsetRow label="限制仅允许已定价模型"><Switch hideLabel label="限制模型" disabled={!canWrite} checked={restrictModels} onChange={setRestrictModels} /></InsetRow>
        <InsetRow label="将调价同步至账号统计成本"><Switch hideLabel label="应用到账号统计" disabled={!canWrite} checked={applyToStats} onChange={setApplyToStats} /></InsetRow>
        <Field label="作用分组"><MultiGroupSelect value={groupIDs} revision={revision} onChange={canWrite ? setGroupIDs : () => {}} /></Field>
        <Field label="说明"><Input maxLength={200} disabled={!canWrite} value={desc} onChange={e => setDesc(e.target.value)} /></Field>
      </FormSection>

      <FormSection title="模型价目规则 ($ / 1M Token)">
        {pricing.map((rule, idx) => (
          <InsetRow
            key={idx}
            label={`${enumLabel(rule.platform, platformLabel(rule.platform))}: ${rule.models.join(", ")}`}
            hint={`输入 ${moneyPerMillion(rule.input_price)} · 输出 ${moneyPerMillion(rule.output_price)}${rule.per_request_price != null && Number.isFinite(rule.per_request_price) ? ` · 按次 ${money(rule.per_request_price)} / 次` : ""}`}
          >
            {canWrite && (
              <InlineStack density="compact">
                <Button type="button" size="icon-xs" variant="ghost" aria-label="编辑价目" onClick={() => loadRuleIntoDraft(idx)}><Pencil /></Button>
                <Button type="button" size="icon-xs" variant="ghost" aria-label="移除价目" onClick={() => setPricing(pricing.filter((_, i) => i !== idx))}><Trash2 /></Button>
              </InlineStack>
            )}
          </InsetRow>
        ))}

        {canWrite && (
        <FormSection title={editIdx !== null ? "编辑模型价目规则" : "新增模型价目规则"}>
          <Stack>
            <FormGrid cols={2}>
              <Field label="平台">
                <Select value={draftPlatform} onChange={e => { priceSelection.current += 1; setDraftPlatform(e.target.value); setDraftModel(""); setDraftError(""); }}>
                  <option value="openai">OpenAI</option>
                  <option value="anthropic">Anthropic</option>
                  <option value="gemini">Gemini</option>
                  <option value="antigravity">Antigravity</option>
                  <option value="grok">Grok</option>
                  <option value="deepseek">DeepSeek</option>
                </Select>
              </Field>
              <Field label="计费模式">
                <Select value={draftMode} onChange={e => setDraftMode(e.target.value)}>
                  <option value="token">按 Token</option>
                  <option value="per_request">按请求次数</option>
                </Select>
              </Field>
            </FormGrid>
            <Field label="模型">
              <ModelSelect label="定价模型" value={draftModel} onChange={next => { priceSelection.current += 1; setDraftModel(next); setDraftError(""); }} placeholder="选择或输入模型" catalog={pricingModels} allowCustom />
            </Field>
            <InlineStack>
              <Button type="button" size="xs" variant="outline" disabled={!draftModel.trim()} busy={referencePrice.busy} onClick={() => void referencePrice.run(fillDefaultPrice)}>读取参考价</Button>
              {editIdx !== null && <Button type="button" size="xs" variant="ghost" onClick={resetDraft}>取消编辑</Button>}
            </InlineStack>
            <ErrorLine value={referencePrice.error} />
            <FormGrid cols={2}>
              <Field label="输入 $/1M"><Input type="number" min="0" step="0.01" value={draftIn} onChange={e => { setDraftIn(e.target.value); setDraftError(""); }} /></Field>
              <Field label="输出 $/1M"><Input type="number" min="0" step="0.01" value={draftOut} onChange={e => { setDraftOut(e.target.value); setDraftError(""); }} /></Field>
              <Field label="按次单价 $"><Input type="number" min="0" step="0.001" value={draftPerReq} onChange={e => { setDraftPerReq(e.target.value); setDraftError(""); }} /></Field>
              <Field label="缓存写 $/1M"><Input type="number" min="0" step="0.01" value={draftCacheW} onChange={e => { setDraftCacheW(e.target.value); setDraftError(""); }} /></Field>
              <Field label="缓存读 $/1M"><Input type="number" min="0" step="0.01" value={draftCacheR} onChange={e => { setDraftCacheR(e.target.value); setDraftError(""); }} /></Field>
              <Field label="图像入 $/1M"><Input type="number" min="0" step="0.01" value={draftImgIn} onChange={e => { setDraftImgIn(e.target.value); setDraftError(""); }} /></Field>
              <Field label="图像出 $/1M"><Input type="number" min="0" step="0.01" value={draftImgOut} onChange={e => { setDraftImgOut(e.target.value); setDraftError(""); }} /></Field>
            </FormGrid>
            <CollapsibleSection title="阶梯区间与分时倍率" summary="可选高级定价">
              <Stack>
                <FormGrid cols={2}>
                  <Field label="阶梯起始 Tokens"><Input type="number" min="0" value={draftIntervalMin} onChange={e => { setDraftIntervalMin(e.target.value); setDraftError(""); }} placeholder="如 128000" /></Field>
                  <Field label="阶梯输入 $/1M"><Input type="number" min="0" step="0.01" value={draftIntervalIn} onChange={e => { setDraftIntervalIn(e.target.value); setDraftError(""); }} /></Field>
                  <Field label="阶梯输出 $/1M"><Input type="number" min="0" step="0.01" value={draftIntervalOut} onChange={e => { setDraftIntervalOut(e.target.value); setDraftError(""); }} /></Field>
                  <Field label="时区"><Input value={draftTz} onChange={e => { setDraftTz(e.target.value); setDraftError(""); }} placeholder="Asia/Shanghai" /></Field>
                </FormGrid>
                <FormGrid cols={2}>
                  <Field label="开始时段 (HH:MM)"><Input value={draftPeriodStart} onChange={e => { setDraftPeriodStart(e.target.value); setDraftError(""); }} placeholder="00:00" /></Field>
                  <Field label="结束时段 (HH:MM)"><Input value={draftPeriodEnd} onChange={e => { setDraftPeriodEnd(e.target.value); setDraftError(""); }} placeholder="08:00" /></Field>
                </FormGrid>
                <Field label="时段倍率"><Input type="number" min="0.01" step="0.01" value={draftPeriodMult} onChange={e => { setDraftPeriodMult(e.target.value); setDraftError(""); }} placeholder="0.5" /></Field>
              </Stack>
            </CollapsibleSection>
            <ErrorLine value={draftError} />
            <Button type="button" size="xs" variant="outline" disabled={!draftModel.trim()} onClick={commitRule}>
              {editIdx !== null ? "更新该规则" : "加入规则列表"}
            </Button>
          </Stack>
        </FormSection>
        )}
      </FormSection>

      <CollapsibleSection title="渠道级模型映射" summary={`${mappingRows.length} 条`}>
        <Stack>
          {mappingRows.map((row, idx) => (
            <FormGrid key={idx} cols={2}>
              <Input disabled={!canWrite} value={row.platform} onChange={e => setMappingRows(mappingRows.map((r, i) => i === idx ? {...r, platform: e.target.value} : r))} placeholder="平台" />
              <Input disabled={!canWrite} value={row.from} onChange={e => setMappingRows(mappingRows.map((r, i) => i === idx ? {...r, from: e.target.value} : r))} placeholder="请求模型" />
              <div className="field-action-row">
                <Input disabled={!canWrite} value={row.to} onChange={e => setMappingRows(mappingRows.map((r, i) => i === idx ? {...r, to: e.target.value} : r))} placeholder="目标模型" />
                {canWrite && <Button type="button" size="icon-xs" variant="ghost" aria-label="删除映射" onClick={() => setMappingRows(mappingRows.filter((_, i) => i !== idx))}><Trash2 /></Button>}
              </div>
            </FormGrid>
          ))}
          {canWrite && (
            <Button type="button" size="xs" variant="outline" onClick={() => setMappingRows([...mappingRows, {platform: "openai", from: "", to: ""}])}>
              <Plus aria-hidden />新增映射
            </Button>
          )}
        </Stack>
      </CollapsibleSection>

      {canWrite && (
        <InsetGroup title="危险操作">
          <InsetRow label="删除该调价模板">
            <Button type="button" variant="destructive" size="sm" onClick={onRequestDelete}>删除模板</Button>
          </InsetRow>
        </InsetGroup>
      )}

      {canWrite && (
        <SaveBar
          dirty={isDirty}
          busy={save.busy}
          error={save.error}
          submitLabel="保存调价模板"
          onReset={resetForm}
        />
      )}
    </Form>
  );
}
