import {useState} from "react";
import {api} from "@/lib/http";
import {adminGroupRow} from "@/schemas";
import {useAction} from "@/lib/requests";
import {useModelCatalog} from "@/lib/model-catalog";
import {
  Button,
  CollapsibleSection,
  ErrorLine,
  Field,
  Form,
  FormActions,
  FormGrid,
  FormSection,
  GroupSelect,
  InlineStack,
  Input,
  InsetGroup,
  InsetRow,
  MultiModelSelect,
  Segmented,
  Switch,
} from "@/ui";
import {type GroupRow} from "@/features/pool/shared";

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
  const save = useAction();
  const [name, setName] = useState(grp.name);
  const [desc, setDesc] = useState(grp.description);
  const [rate, setRate] = useState(String(grp.rate_multiplier));
  const [rpm, setRpm] = useState(String(grp.rpm_limit));
  const [subType, setSubType] = useState(grp.subscription_type);
  const [exclusive, setExclusive] = useState(grp.is_exclusive);
  const [active, setActive] = useState(grp.status === "active");
  const [fallbackID, setFallbackID] = useState(grp.fallback_group_id ? String(grp.fallback_group_id) : "");
  const [invalidFallbackID, setInvalidFallbackID] = useState(grp.fallback_group_id_on_invalid_request ? String(grp.fallback_group_id_on_invalid_request) : "");
  const [claudeCodeOnly, setClaudeCodeOnly] = useState(grp.claude_code_only);
  const [requireOAuthOnly, setRequireOAuthOnly] = useState(grp.require_oauth_only);
  const [allowMessagesDispatch, setAllowMessagesDispatch] = useState(grp.allow_messages_dispatch);
  const [allowBatchImage, setAllowBatchImage] = useState(grp.allow_batch_image_generation);
  const [longContext, setLongContext] = useState(grp.long_context_pricing_enabled);
  const [defaultMappedModel, setDefaultMappedModel] = useState(grp.default_mapped_model || "");
  const [maxReasoningEffort, setMaxReasoningEffort] = useState(grp.max_reasoning_effort || "");
  const [allowlistOn, setAllowlistOn] = useState(grp.model_allowlist.enabled);
  const [models, setModels] = useState<string[]>(grp.model_allowlist.models);
  const [dailyLimit, setDailyLimit] = useState(grp.daily_limit_usd !== null ? String(grp.daily_limit_usd) : "");
  const [weeklyLimit, setWeeklyLimit] = useState(grp.weekly_limit_usd !== null ? String(grp.weekly_limit_usd) : "");
  const [monthlyLimit, setMonthlyLimit] = useState(grp.monthly_limit_usd !== null ? String(grp.monthly_limit_usd) : "");
  const [peakOn, setPeakOn] = useState(grp.peak_rate_enabled);
  const [peakStart, setPeakStart] = useState(grp.peak_start || "09:00");
  const [peakEnd, setPeakEnd] = useState(grp.peak_end || "23:00");
  const [peakRate, setPeakRate] = useState(String(grp.peak_rate_multiplier || 1));

  const candidates = useModelCatalog(`/admin/groups/${grp.id}/model-candidates?platform=${encodeURIComponent(grp.platform)}`, revision, allowlistOn);

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        await api(`/admin/groups/${grp.id}`, adminGroupRow, "PUT", {
          name: name.trim(),
          description: desc,
          status: active ? "active" : "inactive",
          is_exclusive: exclusive,
          subscription_type: subType,
          rate_multiplier: Number(rate || 1),
          rpm_limit: Number(rpm || 0),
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
            ...(dailyLimit ? {daily_limit_usd: Number(dailyLimit)} : {clear_daily_limit: true}),
            ...(weeklyLimit ? {weekly_limit_usd: Number(weeklyLimit)} : {clear_weekly_limit: true}),
            ...(monthlyLimit ? {monthly_limit_usd: Number(monthlyLimit)} : {clear_monthly_limit: true}),
          } : {}),
          peak_rate_enabled: peakOn,
          ...(peakOn ? {peak_start: peakStart, peak_end: peakEnd, peak_rate_multiplier: Number(peakRate || 1)} : {}),
        });
        onSaved();
      })}
    >
      <FormSection title="基础信息与计费">
        <FormGrid>
          <Field label="分组名称"><Input required value={name} onChange={e => setName(e.target.value)} /></Field>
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
          <InsetRow label="启用分组调度"><Switch label="启用分组" checked={active} onChange={setActive} /></InsetRow>
          <InsetRow label="专属分组（仅授权用户可见）"><Switch label="专属分组" checked={exclusive} onChange={setExclusive} /></InsetRow>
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
          <Field label="默认映射模型"><Input value={defaultMappedModel} onChange={e => setDefaultMappedModel(e.target.value)} placeholder="留空不映射" /></Field>
          <Field label="最大推理强度"><Input value={maxReasoningEffort} onChange={e => setMaxReasoningEffort(e.target.value)} placeholder="low / medium / high" /></Field>
        </FormGrid>
        <InsetGroup>
          <InsetRow label="启用模型白名单过滤">
            <Switch label="启用模型白名单" checked={allowlistOn} onChange={setAllowlistOn} />
          </InsetRow>
        </InsetGroup>
        {allowlistOn && (
          <Field label="允许调用的模型列表">
            <MultiModelSelect label="模型白名单" placeholder="添加模型" value={models} catalog={candidates} onChange={setModels} allowCustom />
          </Field>
        )}
      </CollapsibleSection>

      <CollapsibleSection
        title="调度协议与高级开关"
        summary={[claudeCodeOnly, requireOAuthOnly, allowMessagesDispatch, allowBatchImage, longContext].filter(Boolean).length ? `已开 ${[claudeCodeOnly, requireOAuthOnly, allowMessagesDispatch, allowBatchImage, longContext].filter(Boolean).length} 项` : "默认"}
      >
        <InsetGroup>
          <InsetRow label="仅允许 Claude Code 客户端"><Switch label="仅 Claude Code" checked={claudeCodeOnly} onChange={setClaudeCodeOnly} /></InsetRow>
          <InsetRow label="仅调度 OAuth 账号"><Switch label="仅 OAuth" checked={requireOAuthOnly} onChange={setRequireOAuthOnly} /></InsetRow>
          <InsetRow label="允许 /v1/messages 协议分发"><Switch label="允许 Messages 分发" checked={allowMessagesDispatch} onChange={setAllowMessagesDispatch} /></InsetRow>
          <InsetRow label="允许批量图像生成"><Switch label="允许批量生图" checked={allowBatchImage} onChange={setAllowBatchImage} /></InsetRow>
          <InsetRow label="启用长上下文阶梯计费"><Switch label="长上下文计费" checked={longContext} onChange={setLongContext} /></InsetRow>
        </InsetGroup>
      </CollapsibleSection>

      <CollapsibleSection title="订阅额度、RPM 与错峰倍率" summary={subType === "subscription" ? "订阅限额生效中" : peakOn ? "错峰倍率已开" : "默认"}>
        <FormGrid>
          <Field label="组级 RPM 限制"><Input type="number" min="0" value={rpm} onChange={e => setRpm(e.target.value)} /></Field>
          {subType === "subscription" && <>
            <Field label="日限额 USD"><Input type="number" min="0" step="0.01" value={dailyLimit} onChange={e => setDailyLimit(e.target.value)} placeholder="不限" /></Field>
            <Field label="周限额 USD"><Input type="number" min="0" step="0.01" value={weeklyLimit} onChange={e => setWeeklyLimit(e.target.value)} placeholder="不限" /></Field>
            <Field label="月限额 USD"><Input type="number" min="0" step="0.01" value={monthlyLimit} onChange={e => setMonthlyLimit(e.target.value)} placeholder="不限" /></Field>
          </>}
        </FormGrid>
        <InlineStack justify="between" wrap>
          <span className="text-meta">启用高峰时段动态倍率</span>
          <Switch label="启用高峰时段倍率" checked={peakOn} onChange={setPeakOn} />
        </InlineStack>
        {peakOn && (
          <FormGrid cols={3}>
            <Field label="开始 (HH:MM)"><Input value={peakStart} onChange={e => setPeakStart(e.target.value)} /></Field>
            <Field label="结束 (HH:MM)"><Input value={peakEnd} onChange={e => setPeakEnd(e.target.value)} /></Field>
            <Field label="高峰倍率"><Input type="number" min="0" step="0.01" value={peakRate} onChange={e => setPeakRate(e.target.value)} /></Field>
          </FormGrid>
        )}
        <Field label="分组说明"><Input value={desc} onChange={e => setDesc(e.target.value)} /></Field>
      </CollapsibleSection>

      <ErrorLine value={save.error} />
      <FormActions>
        <Button type="button" variant="destructive" size="sm" onClick={onRequestDelete}>删除分组</Button>
        <Button type="submit" size="sm" busy={save.busy}>保存分组</Button>
      </FormActions>
    </Form>
  );
}
