import {useState} from "react";
import {Plus, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {compositeRouteSchema, empty} from "@/schemas";
import {entityLabel, enumLabel} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {useModelCatalog} from "@/lib/model-catalog";
import {
  Button,
  ConfirmDialog,
  DataTable,
  EmptyState,
  EntityLink,
  ErrorLine,
  Field,
  Form,
  FormActions,
  FormGrid,
  FormSection,
  InlineStack,
  Input,
  InsetRow,
  ModelSelect,
  Resource,
  Select,
  Stack,
  StepUpDialog,
  Switch,
  UserSelect,
  platformLabel,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type CompositeRoute} from "@/features/pool/shared";

function matchTypeLabel(value: string) {
  if (value === "prefix") return "前缀";
  if (value === "exact") return "精确";
  return enumLabel(value);
}

export function CompositeRoutesEditor({groupID, revision, onChanged}: {groupID: number; revision: number; onChanged: () => void}) {
  const siteKey = useSiteKey();
  const candidates = useModelCatalog(withSiteKey(`/admin/groups/${groupID}/model-candidates`, siteKey), revision);
  const [localRev, setLocalRev] = useState(0);
  const [previewModel, setPreviewModel] = useState("");
  const [previewResult, setPreviewResult] = useState<string>("");
  const routesPath = withSiteKey(`/admin/groups/${groupID}/composite-routes`, siteKey);
  const routes = useResource(
    () => api(routesPath, z.array(compositeRouteSchema)),
    routesPath,
    true,
    revision + localRev,
  );
  const op = useAction();

  return (
    <>
      <FormSection title="路由规则在线命中预览">
        <Field label="测试模型">
          <div className="field-action-row">
            <ModelSelect label="路由预览模型" value={previewModel} onChange={setPreviewModel} placeholder="选择或输入模型" catalog={candidates} allowCustom />
            <Button
              size="sm"
              variant="outline"
              disabled={!previewModel.trim()}
              busy={op.busy}
              onClick={() => void op.run(async () => {
                const res = await api(
                  withSiteKey(`/admin/groups/${groupID}/composite-routes/preview`, siteKey),
                  z.object({matched: z.boolean(), target_platform: z.string(), upstream_model: z.string(), source: z.string(), reason: z.string().optional()}),
                  "POST",
                  {model: previewModel.trim(), endpoint: "any"},
                );
                const targetPlatformName = enumLabel(res.target_platform, platformLabel(res.target_platform));
                setPreviewResult(
                  res.matched
                    ? `命中 ${targetPlatformName} → ${res.upstream_model || previewModel.trim()}（${enumLabel(res.source)}）`
                    : `未命中路由${res.reason ? `：${res.reason}` : ""}`,
                );
              })}
            >
              测试命中
            </Button>
          </div>
        </Field>
        {previewResult && <InsetRow label="决策结果"><span className="code-mono text-fine">{previewResult}</span></InsetRow>}
      </FormSection>

      <FormSection title="新增模型转发规则">
        <Form
          busy={op.busy}
          onSubmit={e => {
            const fd = new FormData(e.currentTarget);
            const formEl = e.currentTarget;
            void op.run(async () => {
              const publicModel = String(fd.get("public_model") ?? "").trim();
              if (!publicModel) throw new Error("请填写匹配模型或前缀");
              const prioRaw = String(fd.get("priority") ?? "").trim();
              const priority = prioRaw === "" ? 10 : Number(prioRaw);
              if (!Number.isInteger(priority)) throw new Error("优先级需为整数");
              await api(routesPath, compositeRouteSchema, "POST", {
                public_model: publicModel,
                match_type: String(fd.get("match_type") ?? "prefix"),
                target_platform: String(fd.get("target_platform") ?? "anthropic"),
                upstream_model: String(fd.get("upstream_model") ?? "").trim(),
                endpoint: String(fd.get("endpoint") ?? "any"),
                priority,
                enabled: true,
              });
              formEl.reset();
              toast("已添加复合路由规则");
              setLocalRev(v => v + 1);
              onChanged();
            });
          }}
        >
          <FormGrid>
            <Field label="匹配模型 / 前缀"><Input name="public_model" required placeholder="claude-" /></Field>
            <Field label="匹配方式">
              <Select name="match_type" defaultValue="prefix">
                <option value="prefix">前缀匹配</option>
                <option value="exact">精确匹配</option>
              </Select>
            </Field>
            <Field label="目标上游平台">
              <Select name="target_platform" defaultValue="anthropic">
                <option value="anthropic">Anthropic</option>
                <option value="openai">OpenAI</option>
                <option value="gemini">Gemini</option>
                <option value="antigravity">Antigravity</option>
                <option value="grok">Grok</option>
                <option value="deepseek">DeepSeek</option>
              </Select>
            </Field>
            <Field label="改写上游模型（可选）"><Input name="upstream_model" /></Field>
            <Field label="适用端点">
              <Select name="endpoint" defaultValue="any">
                <option value="any">全部端点</option>
                <option value="messages">Anthropic Messages</option>
                <option value="responses">OpenAI Responses</option>
                <option value="chat_completions">对话补全</option>
              </Select>
            </Field>
            <Field label="优先级"><Input name="priority" type="number" defaultValue="10" /></Field>
          </FormGrid>
          <FormActions>
            <Button type="submit" size="xs" busy={op.busy}><Plus aria-hidden />添加路由规则</Button>
          </FormActions>
        </Form>
      </FormSection>

      <Resource state={routes}>
        {rows => (
          <DataTable
            label="复合路由规则"
            rows={rows}
            rowID={r => r.id}
            empty={<EmptyState title="尚未添加复合路由规则" description="未匹配规则时将按模型名前缀自动推断目标平台。" />}
            columns={[
              {
                id: "rule",
                title: "匹配规则 → 目标平台",
                width: "primary",
                render: (r: CompositeRoute) => (
                  <div className="code-mono text-fine">
                    <strong>{r.public_model}</strong>（{matchTypeLabel(r.match_type)}）→ {enumLabel(r.target_platform, platformLabel(r.target_platform))}
                    {r.upstream_model ? ` / ${r.upstream_model}` : ""}
                  </div>
                ),
              },
              {id: "prio", title: "优先级", width: "number", align: "number", render: r => r.priority},
              {
                id: "enabled",
                title: "启用",
                width: "short",
                align: "center",
                render: r => (
                  <Switch
                    hideLabel
                    label={`启用路由 ${r.public_model}`}
                    checked={r.enabled}
                    onChange={next => void op.run(async () => {
                      await api(withSiteKey(`/admin/groups/${groupID}/composite-routes/${r.id}`, siteKey), compositeRouteSchema, "PUT", {
                        public_model: r.public_model,
                        match_type: r.match_type,
                        target_platform: r.target_platform,
                        upstream_model: r.upstream_model,
                        endpoint: r.endpoint,
                        priority: r.priority,
                        enabled: next,
                        notes: r.notes,
                      });
                      setLocalRev(v => v + 1);
                      onChanged();
                    })}
                  />
                ),
              },
              {
                id: "del",
                title: "",
                width: "action",
                align: "end",
                render: r => (
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    title="删除路由"
                    aria-label="删除路由"
                    onClick={() => void op.run(async () => {
                      await api(withSiteKey(`/admin/groups/${groupID}/composite-routes/${r.id}`, siteKey), empty, "DELETE");
                      setLocalRev(v => v + 1);
                    })}
                  >
                    <Trash2 />
                  </Button>
                ),
              },
            ]}
          />
        )}
      </Resource>
      <ErrorLine value={op.error} />
    </>
  );
}

const groupRateRowSchema = z.object({
  user_id: z.number(),
  user_email: z.string(),
  rate_multiplier: z.number().nullable(),
  rpm_override: z.number().nullable().optional(),
});

type GroupRateRow = z.infer<typeof groupRateRowSchema>;

function toRateEntry(row: GroupRateRow) {
  return {
    user_id: row.user_id,
    rate_multiplier: row.rate_multiplier ?? 1,
    ...(row.rpm_override != null ? {rpm_override: row.rpm_override} : {}),
  };
}

export function GroupUserRatesEditor({groupID, revision, onChanged}: {groupID: number; revision: number; onChanged: () => void}) {
  const siteKey = useSiteKey();
  const [localRev, setLocalRev] = useState(0);
  const [targetUser, setTargetUser] = useState("");
  const [rateVal, setRateVal] = useState("1");
  const [rpmVal, setRpmVal] = useState("");
  const [rpmOnlyUser, setRpmOnlyUser] = useState("");
  const [rpmOnlyUserLabel, setRpmOnlyUserLabel] = useState("");
  const [rpmOnlyVal, setRpmOnlyVal] = useState("");
  const [pendingRpmBody, setPendingRpmBody] = useState<{user_id: number; rpm_override: number | null}>();
  const [confirmClearRpm, setConfirmClearRpm] = useState(false);
  const [confirmClearAll, setConfirmClearAll] = useState(false);
  const ratesPath = withSiteKey(`/admin/groups/${groupID}/rate-multipliers`, siteKey);
  const rpmPath = withSiteKey(`/admin/groups/${groupID}/rpm-overrides`, siteKey);
  const rows = useResource(() => api(ratesPath, z.array(groupRateRowSchema)), ratesPath, true, revision + localRev);
  const op = useAction();

  async function removeUserRate(items: readonly GroupRateRow[], userID: number) {
    const remaining = items.filter(item => item.user_id !== userID);
    await api(ratesPath, empty, "DELETE");
    if (remaining.length > 0) {
      await api(ratesPath, empty, "PUT", {
        entries: remaining.map(toRateEntry),
      });
    }
    toast("已移除该用户的专属倍率");
    setLocalRev(v => v + 1);
    onChanged();
  }

  return (
    <>
      <FormSection title="设置单用户专属分组倍率与限流">
        <Stack>
          <Field label="目标用户"><UserSelect value={targetUser} placeholder="选择用户" onChange={v => setTargetUser(v)} /></Field>
          <InlineStack wrap>
            <Field label="专属倍率"><Input type="number" min="0" step="0.01" value={rateVal} onChange={e => setRateVal(e.target.value)} aria-label="专属倍率" /></Field>
            <Field label="RPM 覆写（可选）"><Input type="number" min="0" value={rpmVal} onChange={e => setRpmVal(e.target.value)} aria-label="RPM 覆写" /></Field>
            <Button
              size="sm"
              disabled={!targetUser}
              busy={op.busy}
              onClick={() => void op.run(async () => {
                const uid = Number(targetUser);
                const rateRaw = rateVal.trim();
                const rateNum = rateRaw === "" ? 1 : Number(rateRaw);
                if (!Number.isFinite(rateNum) || rateNum < 0) {
                  throw new Error("专属倍率需为大于等于 0 的数字");
                }
                let rpmOverride: number | undefined;
                if (rpmVal.trim() !== "") {
                  const rpmNum = Number(rpmVal.trim());
                  if (!Number.isInteger(rpmNum) || rpmNum < 0) {
                    throw new Error("RPM 覆写需为大于等于 0 的整数");
                  }
                  rpmOverride = rpmNum;
                }
                const existing = (rows?.value ?? []).filter(item => item.user_id !== uid).map(toRateEntry);
                await api(ratesPath, empty, "PUT", {
                  entries: [
                    ...existing,
                    {
                      user_id: uid,
                      rate_multiplier: rateNum,
                      ...(rpmOverride !== undefined ? {rpm_override: rpmOverride} : {}),
                    },
                  ],
                });
                setTargetUser("");
                setRpmVal("");
                toast("已应用用户专属倍率");
                setLocalRev(v => v + 1);
                onChanged();
              })}
            >
              应用倍率
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={(rows?.value?.length ?? 0) === 0 || op.busy}
              onClick={() => { op.clearError(); setConfirmClearAll(true); }}
            >
              清空全部覆写
            </Button>
          </InlineStack>
        </Stack>
      </FormSection>

      <Resource state={rows}>
        {items => (
          <DataTable
            label="组内专属倍率"
            rows={items}
            rowID={r => r.user_id}
            empty={<EmptyState title="暂无专属用户倍率" />}
            columns={[
              {id: "user", title: "用户", width: "primary", render: r => <EntityLink kind="user" id={r.user_id} label={entityLabel(r.user_email)} />},
              {id: "rate", title: "专属倍率", width: "number", align: "number", render: r => r.rate_multiplier !== null ? `${r.rate_multiplier}×` : "默认"},
              {id: "rpm", title: "RPM 覆写", width: "number", align: "number", render: r => r.rpm_override != null ? `${r.rpm_override}` : "默认"},
              {
                id: "del",
                title: "",
                width: "action",
                align: "end",
                render: r => (
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    title="移除专属倍率"
                    aria-label={`移除 ${entityLabel(r.user_email)} 专属倍率`}
                    disabled={op.busy}
                    onClick={() => void op.run(() => removeUserRate(items, r.user_id))}
                  >
                    <Trash2 />
                  </Button>
                ),
              },
            ]}
          />
        )}
      </Resource>
      <ErrorLine value={op.error} />
      <FormSection title="仅调整分组 RPM 覆写（不修改倍率）">
        <Stack>
          <Field label="目标用户"><UserSelect value={rpmOnlyUser} placeholder="选择用户" onChange={(v, label) => { setRpmOnlyUser(v); setRpmOnlyUserLabel(label ?? ""); }} /></Field>
          <InlineStack wrap>
            <Field label="RPM 上限（留空则清除该用户覆写）"><Input type="number" min="0" value={rpmOnlyVal} onChange={e => setRpmOnlyVal(e.target.value)} aria-label="独立 RPM 覆写" /></Field>
            <Button
              size="sm"
              variant="outline"
              disabled={!rpmOnlyUser || op.busy}
              onClick={() => {
                op.clearError();
                const uid = Number(rpmOnlyUser);
                const trimmed = rpmOnlyVal.trim();
                let nextRpm: number | null = null;
                if (trimmed !== "") {
                  const n = Number(trimmed);
                  if (!Number.isInteger(n) || n < 0 || n > 1_000_000) {
                    toast("RPM 覆写需为 0 到 1000000 的整数", "error");
                    return;
                  }
                  nextRpm = n;
                }
                setPendingRpmBody({user_id: uid, rpm_override: nextRpm});
              }}
            >
              更新 RPM 覆写
            </Button>
            <Button
              size="sm"
              variant="danger-outline"
              disabled={op.busy}
              onClick={() => { op.clearError(); setConfirmClearRpm(true); }}
            >
              清空全部 RPM 覆写
            </Button>
          </InlineStack>
        </Stack>
      </FormSection>
      {pendingRpmBody && (
        <StepUpDialog
          title="更新分组 RPM 覆写"
          labels={[entityLabel(rpmOnlyUserLabel), pendingRpmBody.rpm_override === null ? "清除该用户 RPM 覆写" : `设为 ${pendingRpmBody.rpm_override} RPM`]}
          actionLabel="应用"
          busy={op.busy}
          error={op.error}
          fieldErrors={op.fieldErrors}
          onClose={() => { op.clearError(); setPendingRpmBody(undefined); }}
          onConfirm={({totp}) => void op.run(async () => {
            await api(rpmPath, empty, "PUT", {entries: [pendingRpmBody], ...(totp ? {totp} : {})});
            setPendingRpmBody(undefined);
            setRpmOnlyUser("");
            setRpmOnlyUserLabel("");
            setRpmOnlyVal("");
            toast("已更新用户 RPM 覆写");
            setLocalRev(v => v + 1);
            onChanged();
          })}
        />
      )}
      {confirmClearRpm && (
        <StepUpDialog
          title="清空全部 RPM 覆写"
          critical
          description="确定清空当前分组下所有用户的独立 RPM 覆写吗？"
          actionLabel="清空"
          busy={op.busy}
          error={op.error}
          fieldErrors={op.fieldErrors}
          onClose={() => { op.clearError(); setConfirmClearRpm(false); }}
          onConfirm={({totp}) => void op.run(async () => {
            await api(rpmPath, empty, "DELETE", totp ? {totp} : undefined);
            setConfirmClearRpm(false);
            toast("已清空分组 RPM 覆写");
            setLocalRev(v => v + 1);
            onChanged();
          })}
        />
      )}
      <ConfirmDialog
        open={confirmClearAll}
        critical
        title="清空全部专属倍率"
        description={`确定清空当前分组下全部 ${rows?.value?.length ?? 0} 条用户专属倍率与 RPM 覆写吗？`}
        confirm="清空"
        busy={op.busy}
        error={op.error}
        onClose={() => { op.clearError(); setConfirmClearAll(false); }}
        onConfirm={() => void op.run(async () => {
          await api(ratesPath, empty, "DELETE");
          setConfirmClearAll(false);
          toast("已清空全部用户专属倍率");
          setLocalRev(v => v + 1);
          onChanged();
        })}
      />
    </>
  );
}
