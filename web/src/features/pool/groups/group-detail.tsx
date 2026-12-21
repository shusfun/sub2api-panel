import {useMemo, useState} from "react";
import {Copy as DuplicateIcon, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {adminGroupRow, empty} from "@/schemas";
import {count, entityLabel, statusLabel} from "@/lib/format";
import {moneyMicros, moneyPerMillion} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {useModelCatalog} from "@/lib/model-catalog";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  Badge,
  Button,
  ConfirmDialog,
  DetailHeader,
  EmptyState,
  EntityLink,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormGrid,
  FormSection,
  InlineStack,
  Input,
  InsetRow,
  MetricStrip,
  ModelSelect,
  MultiModelSelect,
  PlatformBadge,
  RemoteTable,
  Resource,
  SaveBar,
  Stack,
  Status,
  Switch,
  Tabs,
  WorkspaceContent,
  toast,
  useSiteKey,
  withSiteKey,
  type Column,
} from "@/ui";
import {type GroupRow, type PricingRule} from "@/features/pool/shared";
import {GroupCoreForm} from "./group-core-form";
import {CompositeRoutesEditor, GroupUserRatesEditor} from "./group-routes-rates";

const groupStatsSchema = z.object({
  total_api_keys: z.number(),
  active_api_keys: z.number(),
  total_requests: z.number(),
  total_cost_micros: z.number().int().safe(),
}).strict();

const groupKeyRowSchema = z.object({
  id: z.number(),
  name: z.string(),
  masked: z.string(),
  status: z.string(),
  user_id: z.number(),
  user_email: z.string().optional().default(""),
  quota_micros: z.number().int().safe(),
  quota_used_micros: z.number().int().safe(),
}).strict();

type GroupKeyRow = z.infer<typeof groupKeyRowSchema>;
type GroupTab = "core" | "models" | "composite" | "rates" | "keys";

function normalizeGroupTab(raw: string | null, isComposite: boolean): GroupTab {
  if (raw === "models") return "models";
  if (raw === "composite" && isComposite) return "composite";
  if (raw === "rates") return "rates";
  if (raw === "keys") return "keys";
  return "core";
}

export function GroupDetailWorkspace({
  id,
  queryString = "",
  revision,
  onBack,
  onChanged,
  onDeleted,
}: {
  id: number;
  queryString?: string;
  revision: number;
  onBack: () => void;
  onChanged: () => void;
  onDeleted: () => void;
}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("groups", siteKey).can("write");
  const params = useMemo(() => Object.fromEntries(new URLSearchParams(queryString)), [queryString]);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [hint, setHint] = useState("");
  const detailPath = withSiteKey(`/admin/groups/${id}`, siteKey);
  const statsPath = withSiteKey(`/admin/groups/${id}/stats`, siteKey);
  const detail = useResource(() => api(detailPath, adminGroupRow), detailPath, true, revision);
  const stats = useResource(() => api(statsPath, groupStatsSchema), statsPath, true, revision);
  const dup = useAction();
  const del = useAction();

  return (
    <WorkspaceContent>
      <Resource
        state={detail}
        notFound={
          <EmptyState
            title="未找到该分组"
            action={<Button size="sm" variant="outline" onClick={onBack}>返回分组列表</Button>}
          />
        }
      >
        {grp => {
          const isComposite = grp.platform === "composite";
          const activeTab = normalizeGroupTab(params.tab ?? null, isComposite);
          const healthTone = grp.health === "healthy" ? "ok" : grp.health === "critical" ? "bad" : grp.health === "warning" ? "warn" : "neutral";
          const healthValue = grp.health_score !== null
            ? `${Math.round(grp.health_score)} 分`
            : grp.health && grp.health !== "unknown" && grp.health !== "unavailable"
              ? statusLabel(grp.health)
              : "无样本";

          const tabItems = [
            {value: "core" as const, label: "核心与调度策略"},
            {value: "models" as const, label: "白名单与模型定价"},
            ...(isComposite ? [{value: "composite" as const, label: "复合路由"}] : []),
            {value: "rates" as const, label: "专属倍率与限流"},
            {value: "keys" as const, label: "组内密钥与统计"},
          ];

          return (
            <Stack>
              <DetailHeader
                title={grp.name}
                backLabel="返回分组列表"
                onBack={onBack}
                badges={
                  <InlineStack density="compact">
                    <PlatformBadge platform={grp.platform} />
                    <Status value={grp.status} />
                    {grp.is_exclusive && <Badge variant="tag">私有</Badge>}
                  </InlineStack>
                }
                actions={canWrite ? (
                  <Button
                    size="sm"
                    variant="outline"
                    busy={dup.busy}
                    onClick={() => void dup.run(async () => {
                      await api(withSiteKey(`/admin/groups/${grp.id}/duplicate`, siteKey), adminGroupRow, "POST", {operation_id: crypto.randomUUID()});
                      setHint("已复制生成新分组");
                      onChanged();
                    })}
                  >
                    <DuplicateIcon aria-hidden />复制分组
                  </Button>
                ) : undefined}
              />

              <MetricStrip
                items={[
                  {id: "health", label: "24h 健康", value: healthValue, tone: healthTone},
                  {
                    id: "keys",
                    label: "活跃 / 总密钥",
                    value: stats?.value ? `${count.format(stats.value.active_api_keys)} / ${count.format(stats.value.total_api_keys)}` : null,
                  },
                  {id: "reqs", label: "累计请求", value: stats?.value ? count.format(stats.value.total_requests) : null},
                  {id: "today", label: "今日消耗", value: moneyMicros(grp.today_cost_micros)},
                  {id: "total", label: "累计消耗", value: moneyMicros(stats?.value ? stats.value.total_cost_micros : grp.total_cost_micros)},
                ]}
              />

              {hint && <Feedback tone="success">{hint}</Feedback>}
              <ErrorLine value={dup.error} />

              <Tabs
                label="分组详情分页"
                value={activeTab}
                onChange={next => {
                  if (next === activeTab && params.tab === next) return;
                  setHint("");
                  navigateTo("groups", {...params, inspect: id, tab: next});
                }}
                items={tabItems}
              />

              {activeTab === "core" && (
                <GroupCoreForm
                  key={`grp-core-${grp.id}-${grp.updated_at ?? revision}`}
                  grp={grp}
                  revision={revision}
                  onSaved={() => { setHint("分组配置已保存"); onChanged(); }}
                  onRequestDelete={() => { del.clearError(); setConfirmDelete(true); }}
                />
              )}

              {activeTab === "models" && (
                <GroupModelsPricingTab
                  key={`grp-models-${grp.id}-${grp.updated_at ?? revision}`}
                  grp={grp}
                  revision={revision}
                  onSaved={() => { setHint("白名单与定价已保存"); onChanged(); }}
                />
              )}

              {activeTab === "composite" && isComposite && (
                <CompositeRoutesEditor groupID={grp.id} revision={revision} onChanged={onChanged} />
              )}

              {activeTab === "rates" && <GroupUserRatesEditor groupID={grp.id} revision={revision} onChanged={onChanged} />}

              {activeTab === "keys" && <GroupStatsKeysTab groupID={grp.id} stats={stats?.value} revision={revision} />}

              <ConfirmDialog
                open={confirmDelete}
                title="删除调度分组"
                description={`确定删除分组「${grp.name}」吗？`}
                confirm="删除"
                busy={del.busy}
                error={del.error}
                onClose={() => { del.clearError(); setConfirmDelete(false); }}
                onConfirm={() => void del.run(async () => {
                  await api(withSiteKey(`/admin/groups/${grp.id}`, siteKey), empty, "DELETE");
                  setConfirmDelete(false);
                  toast(`已删除分组「${grp.name}」`);
                  onDeleted();
                })}
              />
            </Stack>
          );
        }}
      </Resource>
    </WorkspaceContent>
  );
}

function GroupModelsPricingTab({grp, revision, onSaved}: {grp: GroupRow; revision: number; onSaved: () => void}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("groups", siteKey).can("write");
  const save = useAction();
  const [allowlistOn, setAllowlistOn] = useState(grp.model_allowlist.enabled);
  const [models, setModels] = useState<string[]>(grp.model_allowlist.models);
  const [longContext, setLongContext] = useState(grp.long_context_pricing_enabled);
  const [pricing, setPricing] = useState<PricingRule[]>(grp.model_pricing);
  const [draftModel, setDraftModel] = useState("");
  const [draftIn, setDraftIn] = useState("");
  const [draftOut, setDraftOut] = useState("");
  const [draftError, setDraftError] = useState("");
  const candidates = useModelCatalog(withSiteKey(`/admin/groups/${grp.id}/model-candidates?platform=${encodeURIComponent(grp.platform)}`, siteKey), revision);

  const isDirty =
    allowlistOn !== grp.model_allowlist.enabled ||
    JSON.stringify(models) !== JSON.stringify(grp.model_allowlist.models) ||
    longContext !== grp.long_context_pricing_enabled ||
    JSON.stringify(pricing) !== JSON.stringify(grp.model_pricing);

  function resetForm() {
    setAllowlistOn(grp.model_allowlist.enabled);
    setModels(grp.model_allowlist.models);
    setLongContext(grp.long_context_pricing_enabled);
    setPricing(grp.model_pricing);
    setDraftModel("");
    setDraftIn("");
    setDraftOut("");
    setDraftError("");
    save.clearError();
  }

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        await api(withSiteKey(`/admin/groups/${grp.id}`, siteKey), adminGroupRow, "PUT", {
          model_allowlist: {enabled: allowlistOn, models},
          long_context_pricing_enabled: longContext,
          model_pricing: pricing,
        });
        onSaved();
      })}
    >
      <FormSection title="模型访问白名单">
        <InsetRow label="启用模型白名单过滤">
          <Switch hideLabel label="启用模型白名单" disabled={!canWrite} checked={allowlistOn} onChange={setAllowlistOn} />
        </InsetRow>
        {allowlistOn && (
          <Field label="允许调用的模型列表">
            <MultiModelSelect label="模型白名单" placeholder="添加模型" value={models} catalog={candidates} onChange={canWrite ? setModels : () => {}} allowCustom />
          </Field>
        )}
      </FormSection>

      <FormSection title="组级模型定价覆写 ($ / 1M)">
        <InsetRow label="启用长上下文阶梯计费">
          <Switch hideLabel label="长上下文计费" disabled={!canWrite} checked={longContext} onChange={setLongContext} />
        </InsetRow>
        {pricing.map((rule, idx) => (
          <InsetRow
            key={idx}
            label={rule.models.join(", ")}
            hint={`输入 ${moneyPerMillion(rule.input_price)} · 输出 ${moneyPerMillion(rule.output_price)}`}
          >
            {canWrite && (
              <Button type="button" size="icon-xs" variant="ghost" aria-label="移除价目" onClick={() => setPricing(pricing.filter((_, i) => i !== idx))}>
                <Trash2 />
              </Button>
            )}
          </InsetRow>
        ))}
        {canWrite && (
          <>
            <FormGrid cols={3}>
              <Field label="模型"><ModelSelect label="定价模型" value={draftModel} onChange={next => { setDraftModel(next); setDraftError(""); }} catalog={candidates} allowCustom placeholder="选择或输入模型" /></Field>
              <Field label="输入 $/1M"><Input type="number" min="0" step="0.01" value={draftIn} onChange={e => { setDraftIn(e.target.value); setDraftError(""); }} /></Field>
              <Field label="输出 $/1M"><Input type="number" min="0" step="0.01" value={draftOut} onChange={e => { setDraftOut(e.target.value); setDraftError(""); }} /></Field>
            </FormGrid>
            <ErrorLine value={draftError} />
            <Button
              type="button"
              size="xs"
              variant="outline"
              disabled={!draftModel.trim()}
              onClick={() => {
                const inVal = draftIn.trim() === "" ? 0 : Number(draftIn.trim());
                const outVal = draftOut.trim() === "" ? 0 : Number(draftOut.trim());
                if (!Number.isFinite(inVal) || inVal < 0 || !Number.isFinite(outVal) || outVal < 0) {
                  setDraftError("输入与输出单价需为大于等于 0 的数字");
                  return;
                }
                setPricing([...pricing, {
                  platform: grp.platform,
                  models: [draftModel.trim()],
                  billing_mode: "token",
                  input_price: inVal / 1_000_000,
                  output_price: outVal / 1_000_000,
                }]);
                setDraftModel("");
                setDraftIn("");
                setDraftOut("");
                setDraftError("");
              }}
            >
              添加组级模型定价
            </Button>
          </>
        )}
      </FormSection>

      {canWrite && (
        <SaveBar
          dirty={isDirty}
          busy={save.busy}
          error={save.error}
          submitLabel="保存白名单与定价"
          onReset={resetForm}
        />
      )}
    </Form>
  );
}

function GroupStatsKeysTab({
  groupID,
  stats,
  revision,
}: {
  groupID: number;
  stats?: z.infer<typeof groupStatsSchema>;
  revision: number;
}) {
  const keyCols: Column<GroupKeyRow>[] = [
    {id: "name", title: "密钥名称", width: "primary", render: r => <div><strong>{r.name}</strong><div className="muted code-mono text-fine">{r.masked}</div></div>},
    {id: "user", title: "归属用户", width: "text", render: r => <EntityLink kind="user" id={r.user_id} label={entityLabel(r.user_email)} />},
    {id: "quota", title: "已用 / 额度", width: "number", align: "number", render: r => `${moneyMicros(r.quota_used_micros)} / ${r.quota_micros > 0 ? moneyMicros(r.quota_micros) : "不限"}`},
    {id: "status", title: "状态", width: "status", align: "center", render: r => <Status value={r.status} />},
  ];

  return (
    <Stack>
      {stats && (
        <MetricStrip
          items={[
            {id: "keys", label: "组内密钥数", value: count.format(stats.total_api_keys)},
            {id: "active-keys", label: "活跃密钥", value: count.format(stats.active_api_keys), tone: "ok"},
            {id: "reqs", label: "累计请求", value: count.format(stats.total_requests)},
            {id: "cost", label: "累计消耗", value: moneyMicros(stats.total_cost_micros)},
          ]}
        />
      )}
      <RemoteTable
        path={`/admin/groups/${groupID}/keys`}
        schema={groupKeyRowSchema}
        columns={keyCols}
        rowID={r => r.id}
        label="组内密钥"
        revision={revision}
        empty={<EmptyState title="该分组下暂无关联密钥" />}
      />
    </Stack>
  );
}
