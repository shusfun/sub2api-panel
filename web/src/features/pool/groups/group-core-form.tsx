import {useState} from "react";
import {api} from "@/lib/http";
import {fromMicros, parseUsdToMicros} from "@/lib/money";
import {adminGroupRow} from "@/schemas";
import {useAction} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {useModelCatalog} from "@/lib/model-catalog";
import {
  Button,
  CollapsibleSection,
  Field,
  Form,
  FormGrid,
  FormSection,
  GroupSelect,
  InlineStack,
  Input,
  InsetGroup,
  InsetRow,
  MultiModelSelect,
  SaveBar,
  Segmented,
  Switch,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type GroupRow} from "@/features/pool/shared";

const TIME_HHMM_RE = /^([01]\d|2[0-3]):[0-5]\d$/;

function parseOptionalNonNegMicros(raw: string, label: string): number | null {
  const trimmed = raw.trim();
  if (trimmed === "") return null;
  const n = parseUsdToMicros(trimmed, false);
  if (n === null) throw new Error(`${label} 需为大于等于 0 的金额（最多 6 位小数）`);
  return n;
}

export function GroupCoreForm({
  grp,
  revision,
  onSaved,
  onRequestDelete,
}: {
  grp: GroupRow;
  revision: number;
  onSaved: () => void;
  onRequestDelete: () => void;
}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("groups", siteKey).can("write");
  const save = useAction();
  const initialFallback = grp.fallback_group_id ? String(grp.fallback_group_id) : "";
  const initialInvalidFallback = grp.fallback_group_id_on_invalid_request ? String(grp.fallback_group_id_on_invalid_request) : "";
  const initialDaily = grp.daily_limit_micros !== null ? String(fromMicros(grp.daily_limit_micros) ?? "") : "";
  const initialWeekly = grp.weekly_limit_micros !== null ? String(fromMicros(grp.weekly_limit_micros) ?? "") : "";
  const initialMonthly = grp.monthly_limit_micros !== null ? String(fromMicros(grp.monthly_limit_micros) ?? "") : "";
  const initialPeakStart = grp.peak_start || "09:00";
  const initialPeakEnd = grp.peak_end || "23:00";
  const initialPeakRate = String(grp.peak_rate_multiplier ?? 1);

  const [name, setName] = useState(grp.name);
  const [desc, setDesc] = useState(grp.description);
  const [rate, setRate] = useState(String(grp.rate_multiplier));
  const [rpm, setRpm] = useState(String(grp.rpm_limit));
  const [subType, setSubType] = useState(grp.subscription_type);
  const [exclusive, setExclusive] = useState(grp.is_exclusive);
  const [active, setActive] = useState(grp.status === "active");
  const [fallbackID, setFallbackID] = useState(initialFallback);
  const [invalidFallbackID, setInvalidFallbackID] = useState(initialInvalidFallback);
  const [claudeCodeOnly, setClaudeCodeOnly] = useState(grp.claude_code_only);
  const [requireOAuthOnly, setRequireOAuthOnly] = useState(grp.require_oauth_only);
  const [allowMessagesDispatch, setAllowMessagesDispatch] = useState(grp.allow_messages_dispatch);
  const [allowBatchImage, setAllowBatchImage] = useState(grp.allow_batch_image_generation);
  const [longContext, setLongContext] = useState(grp.long_context_pricing_enabled);
  const [defaultMappedModel, setDefaultMappedModel] = useState(grp.default_mapped_model || "");
  const [maxReasoningEffort, setMaxReasoningEffort] = useState(grp.max_reasoning_effort || "");
  const [allowlistOn, setAllowlistOn] = useState(grp.model_allowlist.enabled);
  const [models, setModels] = useState<string[]>(grp.model_allowlist.models);
  const [dailyLimit, setDailyLimit] = useState(initialDaily);
  const [weeklyLimit, setWeeklyLimit] = useState(initialWeekly);
  const [monthlyLimit, setMonthlyLimit] = useState(initialMonthly);
  const [peakOn, setPeakOn] = useState(grp.peak_rate_enabled);
  const [peakStart, setPeakStart] = useState(initialPeakStart);
  const [peakEnd, setPeakEnd] = useState(initialPeakEnd);
  const [peakRate, setPeakRate] = useState(initialPeakRate);

  const candidates = useModelCatalog(withSiteKey(`/admin/groups/${grp.id}/model-candidates?platform=${encodeURIComponent(grp.platform)}`, siteKey), revision, allowlistOn);

  const isDirty =
    name !== grp.name ||
    desc !== grp.description ||
    rate !== String(grp.rate_multiplier) ||
    rpm !== String(grp.rpm_limit) ||
    subType !== grp.subscription_type ||
    exclusive !== grp.is_exclusive ||
    active !== (grp.status === "active") ||
    fallbackID !== initialFallback ||
    invalidFallbackID !== initialInvalidFallback ||
    claudeCodeOnly !== grp.claude_code_only ||
    requireOAuthOnly !== grp.require_oauth_only ||
    allowMessagesDispatch !== grp.allow_messages_dispatch ||
    allowBatchImage !== grp.allow_batch_image_generation ||
    longContext !== grp.long_context_pricing_enabled ||
    defaultMappedModel !== (grp.default_mapped_model || "") ||
    maxReasoningEffort !== (grp.max_reasoning_effort || "") ||
    allowlistOn !== grp.model_allowlist.enabled ||
    JSON.stringify(models) !== JSON.stringify(grp.model_allowlist.models) ||
    dailyLimit !== initialDaily ||
    weeklyLimit !== initialWeekly ||
    monthlyLimit !== initialMonthly ||
    peakOn !== grp.peak_rate_enabled ||
    peakStart !== initialPeakStart ||
    peakEnd !== initialPeakEnd ||
    peakRate !== initialPeakRate;

  function resetForm() {
    setName(grp.name);
    setDesc(grp.description);
    setRate(String(grp.rate_multiplier));
    setRpm(String(grp.rpm_limit));
    setSubType(grp.subscription_type);
    setExclusive(grp.is_exclusive);
    setActive(grp.status === "active");
    setFallbackID(initialFallback);
    setInvalidFallbackID(initialInvalidFallback);
    setClaudeCodeOnly(grp.claude_code_only);
    setRequireOAuthOnly(grp.require_oauth_only);
    setAllowMessagesDispatch(grp.allow_messages_dispatch);
    setAllowBatchImage(grp.allow_batch_image_generation);
    setLongContext(grp.long_context_pricing_enabled);
    setDefaultMappedModel(grp.default_mapped_model || "");
    setMaxReasoningEffort(grp.max_reasoning_effort || "");
    setAllowlistOn(grp.model_allowlist.enabled);
    setModels(grp.model_allowlist.models);
    setDailyLimit(initialDaily);
    setWeeklyLimit(initialWeekly);
    setMonthlyLimit(initialMonthly);
    setPeakOn(grp.peak_rate_enabled);
    setPeakStart(initialPeakStart);
    setPeakEnd(initialPeakEnd);
    setPeakRate(initialPeakRate);
    save.clearError();
  }

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        const trimmedName = name.trim();
        if (!trimmedName) throw new Error("请填写分组名称");
        if (trimmedName.length > 100) throw new Error("分组名称不能超过 100 个字符");
        const rateNum = rate.trim() === "" ? 1 : Number(rate.trim());
        if (!Number.isFinite(rateNum) || rateNum < 0) {
          throw new Error("基础计费倍率需为大于等于 0 的数字");
        }
        const rpmNum = rpm.trim() === "" ? 0 : Number(rpm.trim());
        if (!Number.isInteger(rpmNum) || rpmNum < 0) {
          throw new Error("组级 RPM 限制需为大于等于 0 的整数");
        }
        const dailyVal = subType === "subscription" ? parseOptionalNonNegMicros(dailyLimit, "日限额") : null;
        const weeklyVal = subType === "subscription" ? parseOptionalNonNegMicros(weeklyLimit, "周限额") : null;
        const monthlyVal = subType === "subscription" ? parseOptionalNonNegMicros(monthlyLimit, "月限额") : null;
        let peakRateNum = 1;
        if (peakOn) {
          if (!TIME_HHMM_RE.test(peakStart.trim()) || !TIME_HHMM_RE.test(peakEnd.trim())) {
            throw new Error("高峰时段格式需为 HH:MM（如 09:00）");
          }
          peakRateNum = peakRate.trim() === "" ? 1 : Number(peakRate.trim());
          if (!Number.isFinite(peakRateNum) || peakRateNum < 0) {
            throw new Error("高峰倍率需为大于等于 0 的数字");
          }
        }
        await api(withSiteKey(`/admin/groups/${grp.id}`, siteKey), adminGroupRow, "PUT", {
          name: trimmedName,
          description: desc,
          status: active ? "active" : "inactive",
          is_exclusive: exclusive,
          subscription_type: subType,
          rate_multiplier: rateNum,
          rpm_limit: rpmNum,
          ...(fallbackID ? {fallback_group_id: Number(fallbackID)} : {clear_fallback_group: true}),
          ...(invalidFallbackID ? {fallback_group_id_on_invalid_request: Number(invalidFallbackID)} : {clear_invalid_fallback_group: true}),
          claude_code_only: claudeCodeOnly,
          require_oauth_only: requireOAuthOnly,
          allow_messages_dispatch: allowMessagesDispatch,
          allow_batch_image_generation: allowBatchImage,
          long_context_pricing_enabled: longContext,
          default_mapped_model: defaultMappedModel.trim(),
          max_reasoning_effort: maxReasoningEffort.trim(),
          model_allowlist: {enabled: allowlistOn, models},
          ...(subType === "subscription" ? {
            ...(dailyVal !== null ? {daily_limit_micros: dailyVal} : {clear_daily_limit: true}),
            ...(weeklyVal !== null ? {weekly_limit_micros: weeklyVal} : {clear_weekly_limit: true}),
            ...(monthlyVal !== null ? {monthly_limit_micros: monthlyVal} : {clear_monthly_limit: true}),
          } : {}),
          peak_rate_enabled: peakOn,
          ...(peakOn ? {peak_start: peakStart.trim(), peak_end: peakEnd.trim(), peak_rate_multiplier: peakRateNum} : {}),
        });
        onSaved();
      })}
    >
      <FormSection title="基础信息与计费">
        <FormGrid>
          <Field label="分组名称"><Input required maxLength={100} value={name} onChange={e => setName(e.target.value)} /></Field>
          <Field label="基础计费倍率"><Input type="number" min="0" step="0.01" value={rate} onChange={e => setRate(e.target.value)} /></Field>
        </FormGrid>
        <Field label="计费模式">
          <Segmented
            label="计费模式"
            value={subType === "subscription" ? "subscription" : "standard"}
            options={[["standard", "按量余额"], ["subscription", "套餐订阅"]] as const}
            onChange={setSubType}
          />
        </Field>
      <InsetGroup>
        <InsetRow label="启用分组调度"><Switch label="启用分组" disabled={!canWrite} checked={active} onChange={setActive} /></InsetRow>
        <InsetRow label="专属分组（仅授权用户可见）"><Switch label="专属分组" disabled={!canWrite} checked={exclusive} onChange={setExclusive} /></InsetRow>
      </InsetGroup>
      </FormSection>

      <CollapsibleSection title="路由兜底与模型映射" summary={allowlistOn ? `白名单 ${models.length} 个模型` : fallbackID || defaultMappedModel ? "已配置" : "默认"}>
        <FormGrid>
          <Field label="故障兜底分组">
            <GroupSelect value={fallbackID} placeholder="不配置兜底" onChange={setFallbackID} />
          </Field>
          <Field label="无效请求兜底分组">
            <GroupSelect value={invalidFallbackID} placeholder="不配置无效兜底" onChange={setInvalidFallbackID} />
          </Field>
          <Field label="默认映射模型"><Input value={defaultMappedModel} onChange={e => setDefaultMappedModel(e.target.value)} /></Field>
          <Field label="最大推理强度"><Input value={maxReasoningEffort} onChange={e => setMaxReasoningEffort(e.target.value)} placeholder="low / medium / high" /></Field>
        </FormGrid>
        <InsetGroup>
          <InsetRow label="启用模型白名单过滤">
            <Switch label="启用模型白名单" disabled={!canWrite} checked={allowlistOn} onChange={setAllowlistOn} />
          </InsetRow>
        </InsetGroup>
        {allowlistOn && (
          <Field label="允许调用的模型列表">
            <MultiModelSelect label="模型白名单" placeholder="添加模型" value={models} catalog={candidates} onChange={canWrite ? setModels : () => {}} allowCustom />
          </Field>
        )}
      </CollapsibleSection>

      <CollapsibleSection
        title="调度协议与高级开关"
        summary={[claudeCodeOnly, requireOAuthOnly, allowMessagesDispatch, allowBatchImage, longContext].filter(Boolean).length ? `已开 ${[claudeCodeOnly, requireOAuthOnly, allowMessagesDispatch, allowBatchImage, longContext].filter(Boolean).length} 项` : "默认"}
      >
        <InsetGroup>
          <InsetRow label="仅允许 Claude Code 客户端"><Switch label="仅 Claude Code" disabled={!canWrite} checked={claudeCodeOnly} onChange={setClaudeCodeOnly} /></InsetRow>
          <InsetRow label="仅调度 OAuth 账号"><Switch label="仅 OAuth" disabled={!canWrite} checked={requireOAuthOnly} onChange={setRequireOAuthOnly} /></InsetRow>
          <InsetRow label="允许 /v1/messages 协议分发"><Switch label="允许 Messages 分发" disabled={!canWrite} checked={allowMessagesDispatch} onChange={setAllowMessagesDispatch} /></InsetRow>
          <InsetRow label="允许批量图像生成"><Switch label="允许批量生图" disabled={!canWrite} checked={allowBatchImage} onChange={setAllowBatchImage} /></InsetRow>
          <InsetRow label="启用长上下文阶梯计费"><Switch label="长上下文计费" disabled={!canWrite} checked={longContext} onChange={setLongContext} /></InsetRow>
        </InsetGroup>
      </CollapsibleSection>

      <CollapsibleSection title="订阅额度、RPM 与错峰倍率" summary={subType === "subscription" ? "订阅限额生效中" : peakOn ? "错峰倍率已开" : "默认"}>
        <FormGrid>
          <Field label="组级 RPM 限制"><Input type="number" min="0" disabled={!canWrite} value={rpm} onChange={e => setRpm(e.target.value)} /></Field>
          {subType === "subscription" && <>
            <Field label="日限额 ($)"><Input type="number" min="0" step="0.000001" disabled={!canWrite} value={dailyLimit} onChange={e => setDailyLimit(e.target.value)} placeholder="不限" /></Field>
            <Field label="周限额 ($)"><Input type="number" min="0" step="0.000001" disabled={!canWrite} value={weeklyLimit} onChange={e => setWeeklyLimit(e.target.value)} placeholder="不限" /></Field>
            <Field label="月限额 ($)"><Input type="number" min="0" step="0.000001" disabled={!canWrite} value={monthlyLimit} onChange={e => setMonthlyLimit(e.target.value)} placeholder="不限" /></Field>
          </>}
        </FormGrid>
        <InlineStack justify="between" wrap>
          <span className="text-meta">启用高峰时段动态倍率</span>
          <Switch label="启用高峰时段倍率" disabled={!canWrite} checked={peakOn} onChange={setPeakOn} />
        </InlineStack>
        {peakOn && (
          <FormGrid cols={3}>
            <Field label="开始 (HH:MM)"><Input disabled={!canWrite} value={peakStart} onChange={e => setPeakStart(e.target.value)} /></Field>
            <Field label="结束 (HH:MM)"><Input disabled={!canWrite} value={peakEnd} onChange={e => setPeakEnd(e.target.value)} /></Field>
            <Field label="高峰倍率"><Input type="number" min="0" step="0.01" disabled={!canWrite} value={peakRate} onChange={e => setPeakRate(e.target.value)} /></Field>
          </FormGrid>
        )}
        <Field label="分组说明"><Input disabled={!canWrite} value={desc} onChange={e => setDesc(e.target.value)} /></Field>
      </CollapsibleSection>

      {canWrite && (
        <InsetGroup title="危险操作">
          <InsetRow label="删除该调度分组" hint="删除前请确认没有线上密钥依赖此分组">
            <Button type="button" variant="destructive" size="sm" onClick={onRequestDelete}>删除分组</Button>
          </InsetRow>
        </InsetGroup>
      )}

      {canWrite && (
        <SaveBar
          dirty={isDirty}
          busy={save.busy}
          error={save.error}
          submitLabel="保存分组"
          onReset={resetForm}
        />
      )}
    </Form>
  );
}
