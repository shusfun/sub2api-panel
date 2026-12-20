import {useEffect, useMemo, useState} from "react";
import {KeyRound, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {empty, patrolPolicySchema, probeTemplateSchema} from "@/schemas";
import {
  AccountSelect, Button, EmptyState, ErrorLine, Feedback, Field, Form, FormGrid, FormSection, GroupSelect,
  InlineStack, Input, InsetGroup, InsetRow, ModelSelect, Overlay, PasswordInput, QuickPills, Resource,
  Segmented, Select, Stack, Switch, Textarea, modelOptions,
} from "@/ui";
import {groupBriefSchema} from "@/features/pool/shared";

type PatrolPolicy = z.infer<typeof patrolPolicySchema>;
type ProbeTemplate = z.infer<typeof probeTemplateSchema>;

export type PatrolDialogTarget =
  | {mode: "edit"; policyID: number}
  | {mode: "new"; targetType?: "group" | "account"; groupID?: number; accountID?: number};

const intervalPresets = [
  {value: "15", label: "每 15 分钟"},
  {value: "30", label: "每 30 分钟"},
  {value: "60", label: "每 1 小时"},
  {value: "180", label: "每 3 小时"},
  {value: "360", label: "每 6 小时"},
  {value: "1440", label: "每天一次"},
] as const;

const defaultModelCatalog = modelOptions([
  "claude-opus-4-6", "claude-sonnet-4-6", "gpt-5.4", "gpt-5.2", "gemini-2.5-pro", "deepseek-r1", "grok-4",
]);

const protocolLabels: Record<string, string> = {
  chat_completions: "对话补全",
  responses: "响应接口",
  messages: "消息接口",
};

const matchKindLabels: Record<string, string> = {
  exact_number: "精确数值",
  contains: "包含匹配",
  regex: "正则匹配",
  status_ok: "流式可用",
};

function protocolLabel(value: string) {
  return protocolLabels[value] ?? enumLabel(value, value);
}

function matchKindLabel(value: string) {
  return matchKindLabels[value] ?? enumLabel(value, value);
}

export function PatrolPolicyDialog({
  target,
  revision,
  onClose,
  onSaved,
}: {
  target: PatrolDialogTarget | undefined;
  revision: number;
  onClose: () => void;
  onSaved: () => void;
}) {
  const open = target !== undefined;
  const groups = useResource(() => api("/admin/groups/all", z.array(groupBriefSchema)), "patrol-groups", open, revision);
  const policies = useResource(() => api("/admin/patrol/policies", z.array(patrolPolicySchema)), "patrol-policies", open, revision);
  const templates = useResource(() => api("/admin/patrol/templates", z.array(probeTemplateSchema)), "patrol-tpls", open, revision);

  const existing: PatrolPolicy | undefined = useMemo(() => {
    if (target?.mode !== "edit") return undefined;
    return policies?.value?.find(p => p.id === target.policyID);
  }, [policies?.value, target]);

  const [planName, setPlanName] = useState("");
  const [targetType, setTargetType] = useState<"group" | "account">("group");
  const [groupID, setGroupID] = useState("");
  const [accountID, setAccountID] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [publicVisible, setPublicVisible] = useState(true);
  const [activeOnly, setActiveOnly] = useState(true);
  const [engine, setEngine] = useState("lmfpd");
  const [templateID, setTemplateID] = useState("");
  const [model, setModel] = useState("gpt-5.4");
  const [protocol, setProtocol] = useState("responses");
  const [effort, setEffort] = useState("low");
  const [preset, setPreset] = useState("fast");
  const [patrolKey, setPatrolKey] = useState("");
  const [windowMin, setWindowMin] = useState("15");
  const [minUsers, setMinUsers] = useState("3");
  const [minReqs, setMinReqs] = useState("15");
  const [peakUsers, setPeakUsers] = useState("15");
  const [intervalMin, setIntervalMin] = useState("30");
  const [peakIntervalMin, setPeakIntervalMin] = useState("15");
  const [recheckMin, setRecheckMin] = useState("5");
  const [dailyTokens, setDailyTokens] = useState("300000");
  const [dailyUSD, setDailyUSD] = useState("2.00");
  const [mintNotice, setMintNotice] = useState("");

  const saveAct = useAction();
  const mintAct = useAction();
  const delAct = useAction();

  useEffect(() => {
    setMintNotice("");
    saveAct.clearError();
    if (existing) {
      setPlanName(existing.name || "");
      setTargetType(existing.target_type === "account" ? "account" : "group");
      setGroupID(existing.group_id > 0 ? String(existing.group_id) : "");
      setAccountID(existing.account_id > 0 ? String(existing.account_id) : "");
      setEnabled(existing.enabled);
      setPublicVisible(existing.public_visible);
      setActiveOnly(existing.active_only ?? true);
      setEngine(existing.engine);
      setTemplateID(existing.template_id ? String(existing.template_id) : "");
      setModel(existing.model);
      setProtocol(existing.protocol);
      setEffort(existing.effort);
      setPreset(existing.inspector_preset || "fast");
      setPatrolKey("");
      setWindowMin(String(existing.window_minutes));
      setMinUsers(String(existing.min_active_users));
      setMinReqs(String(existing.min_window_requests));
      setPeakUsers(String(existing.peak_active_users));
      setIntervalMin(String(existing.interval_minutes));
      setPeakIntervalMin(String(existing.peak_interval_minutes));
      setRecheckMin(String(existing.recheck_minutes));
      setDailyTokens(String(existing.daily_token_limit));
      setDailyUSD((existing.daily_budget_cents / 100).toFixed(2));
    } else if (target?.mode === "new") {
      const nextType = target.targetType ?? "group";
      setPlanName("");
      setTargetType(nextType);
      setAccountID(target.accountID ? String(target.accountID) : "");
      setGroupID(target.groupID ? String(target.groupID) : "");
      setEnabled(true);
      setPublicVisible(nextType === "group");
      setActiveOnly(true);
      setEngine("lmfpd");
      setTemplateID("");
      setModel("gpt-5.4");
      setProtocol("responses");
      setEffort("low");
      setPreset("fast");
      setPatrolKey("");
      setWindowMin("15");
      setMinUsers(nextType === "account" ? "0" : "3");
      setMinReqs(nextType === "account" ? "1" : "15");
      setPeakUsers("15");
      setIntervalMin("30");
      setPeakIntervalMin("15");
      setRecheckMin("5");
      setDailyTokens("300000");
      setDailyUSD("2.00");
    }
  }, [existing, target]);

  useEffect(() => {
    if (target?.mode === "new" && targetType === "group" && !groupID && groups?.value?.[0]?.id) {
      setGroupID(String(groups.value[0].id));
    }
  }, [groupID, groups?.value, target?.mode, targetType]);

  const selectedGroup = groups?.value?.find(g => String(g.id) === groupID);
  const isEdit = target?.mode === "edit";

  return (
    <Overlay
      open={open}
      onClose={onClose}
      title={isEdit ? "编辑巡检计划" : "新增智能巡检计划"}
      footer={
        <InlineStack>
          {isEdit && (
            <Button
              variant="destructive"
              busy={delAct.busy}
              onClick={() => void delAct.run(async () => {
                await api(`/admin/patrol/policies/${target.policyID}`, empty, "DELETE");
                onSaved();
              })}
            >
              <Trash2 aria-hidden />删除计划
            </Button>
          )}
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form="patrol-policy-form" busy={saveAct.busy}>保存计划</Button>
        </InlineStack>
      }
    >
      <Form
        id="patrol-policy-form"
        busy={saveAct.busy}
        onSubmit={e => {
          e.preventDefault();
          void saveAct.run(async () => {
            const gid = targetType === "group" ? Number(groupID) : 0;
            const aid = targetType === "account" ? Number(accountID) : 0;
            if (targetType === "group" && (!Number.isInteger(gid) || gid < 1)) {
              throw new Error("请选择目标渠道分组");
            }
            if (targetType === "account" && (!Number.isInteger(aid) || aid < 1)) {
              throw new Error("请选择目标上游账号");
            }
            if (engine === "template" && !(Number(templateID) > 0)) {
              throw new Error("请选择自定义探针模板");
            }
            const parsedWindow = Number(windowMin);
            const parsedInterval = Number(intervalMin);
            const parsedPeakInterval = Number(peakIntervalMin);
            const parsedRecheck = Number(recheckMin);
            const parsedMinUsers = Number(minUsers);
            const parsedMinReqs = Number(minReqs);
            const parsedPeakUsers = Number(peakUsers);
            const parsedDailyTokens = Number(dailyTokens);
            const parsedDailyUSD = Number(dailyUSD);
            if (!Number.isInteger(parsedInterval) || parsedInterval < 1 || parsedInterval > 1440) {
              throw new Error("检测频率必须为 1–1440 的整数分钟");
            }
            if (!Number.isInteger(parsedWindow) || parsedWindow < 1 || parsedWindow > 1440) {
              throw new Error("在用判断时间窗必须为 1–1440 的整数分钟");
            }
            if (!Number.isInteger(parsedPeakInterval) || parsedPeakInterval < 1 || parsedPeakInterval > 1440) {
              throw new Error("高峰检测间隔必须为 1–1440 的整数分钟");
            }
            if (!Number.isInteger(parsedRecheck) || parsedRecheck < 1 || parsedRecheck > 240) {
              throw new Error("异常快速复核间隔必须为 1–240 的整数分钟");
            }
            if (!Number.isInteger(parsedMinUsers) || parsedMinUsers < 0) {
              throw new Error("最少活跃用户数必须为不小于 0 的整数");
            }
            if (!Number.isInteger(parsedMinReqs) || parsedMinReqs < (activeOnly && targetType === "account" ? 1 : 0)) {
              throw new Error(activeOnly && targetType === "account" ? "单号在用触发最少调用次数必须大于 0" : "最少请求数必须为不小于 0 的整数");
            }
            if (!Number.isInteger(parsedPeakUsers) || parsedPeakUsers < 1) {
              throw new Error("高峰活跃用户阈值必须为正整数");
            }
            if (!Number.isFinite(parsedDailyTokens) || parsedDailyTokens < 0) {
              throw new Error("单日最高 Token 熔断必须为不小于 0 的数字");
            }
            if (!Number.isFinite(parsedDailyUSD) || parsedDailyUSD < 0) {
              throw new Error("单日最高预算熔断必须为不小于 0 的数字");
            }
            const payload = {
              name: planName.trim(),
              target_type: targetType,
              group_id: gid,
              group_name: targetType === "group" ? (selectedGroup?.name ?? existing?.group_name ?? `渠道分组 ${gid}`) : "",
              account_id: aid,
              account_name: targetType === "account" ? (existing?.account_name || `上游账号 ${aid}`) : "",
              platform: selectedGroup?.platform ?? existing?.platform ?? "openai",
              rate_multiplier: selectedGroup?.rate_multiplier ?? existing?.rate_multiplier ?? 1,
              enabled,
              public_visible: targetType === "group" ? publicVisible : false,
              active_only: activeOnly,
              engine,
              ...(engine === "template" && Number(templateID) > 0 ? {template_id: Number(templateID)} : {}),
              model: model.trim(),
              protocol,
              effort,
              inspector_preset: preset,
              ...(patrolKey.trim() ? {patrol_api_key: patrolKey.trim()} : {}),
              window_minutes: parsedWindow,
              min_active_users: parsedMinUsers,
              min_window_requests: parsedMinReqs,
              peak_active_users: parsedPeakUsers,
              interval_minutes: parsedInterval,
              peak_interval_minutes: parsedPeakInterval,
              recheck_minutes: parsedRecheck,
              daily_token_limit: Math.round(parsedDailyTokens),
              daily_budget_cents: Math.round(parsedDailyUSD * 100),
            };
            if (isEdit) {
              await api(`/admin/patrol/policies/${target.policyID}`, patrolPolicySchema, "PUT", payload);
            } else {
              await api("/admin/patrol/policies", patrolPolicySchema, "POST", payload);
            }
            onSaved();
          });
        }}
      >
        <Stack>
          <FormSection title="计划目标与检测引擎（同一渠道或账号可建多条计划）">
            <Field label="计划名称（可选，留空自动按目标命名）">
              <Input value={planName} onChange={e => setPlanName(e.target.value)} placeholder="例如：主力通道 Opus 验真 / 备用号低峰测活" />
            </Field>
            <Field label="检测目标范围">
              <Segmented
                label="检测目标范围"
                value={targetType}
                onChange={next => {
                  setTargetType(next);
                  if (next === "account") {
                    setPublicVisible(false);
                    setMinUsers("0");
                    setMinReqs("1");
                  } else {
                    setMinUsers("3");
                    setMinReqs("15");
                  }
                }}
                options={[
                  ["group", "整个渠道 / 分组"],
                  ["account", "指定上游账号"],
                ] as const}
              />
            </Field>
            {targetType === "group" ? (
              <Field label="目标渠道分组"><GroupSelect variant="cards" value={groupID} onChange={setGroupID} clearable={false} /></Field>
            ) : (
              <Field label="目标上游账号"><AccountSelect value={accountID} onChange={setAccountID} /></Field>
            )}
            <Field label="巡检引擎">
              <Segmented
                label="巡检引擎"
                value={engine}
                onChange={setEngine}
                options={[
                  ["lmfpd", "LM 指纹"],
                  ["gpt-relay-inspector", "少点套路"],
                  ["custom", "内置糖果题"],
                  ["template", "自定义模板"],
                ] as const}
              />
            </Field>
            {engine === "template" && (
              <Field label="自定义探针模板">
                <Select value={templateID} onChange={e => setTemplateID(e.target.value)}>
                  <option value="">选择模板</option>
                  {(templates?.value ?? []).map((t: ProbeTemplate) => <option key={t.id} value={String(t.id)}>{t.name}</option>)}
                </Select>
              </Field>
            )}
            <FormGrid>
              <Field label="检测模型">
                <ModelSelect label="检测模型" value={model} onChange={setModel} placeholder="选择或输入检测模型" catalog={{options: defaultModelCatalog}} allowCustom />
              </Field>
              <Field label="网关协议">
                <Select value={protocol} onChange={e => setProtocol(e.target.value)}>
                  <option value="responses">OpenAI 响应接口</option>
                  <option value="chat_completions">对话补全</option>
                  <option value="messages">Anthropic 消息接口</option>
                </Select>
              </Field>
            </FormGrid>
            <FormGrid>
              <Field label="推理强度">
                <Select value={effort} onChange={e => setEffort(e.target.value)}>
                  <option value="">默认</option>
                  <option value="low">低</option>
                  <option value="medium">中</option>
                  <option value="high">高</option>
                </Select>
              </Field>
              {engine === "gpt-relay-inspector" && (
                <Field label="取证编排档位">
                  <Select value={preset} onChange={e => setPreset(e.target.value)}>
                    <option value="fast">极速快检</option>
                    <option value="full">19 针全维深测</option>
                  </Select>
                </Field>
              )}
            </FormGrid>
          </FormSection>

          <FormSection title="检测频率与在用门控（无需 Cron，无人使用自动免检）">
            <Field label="触发方式">
              <Segmented
                label="触发方式"
                value={activeOnly ? "active" : "fixed"}
                onChange={v => setActiveOnly(v === "active")}
                options={[
                  ["active", "仅在使用时检测（省 Token）"],
                  ["fixed", "始终按固定周期检测"],
                ] as const}
              />
            </Field>
            <Field label="检测频率">
              <InlineStack wrap density="compact">
                <QuickPills
                  label="常用检测频率"
                  value={intervalPresets.some(p => p.value === intervalMin) ? intervalMin : ""}
                  options={intervalPresets}
                  onChange={setIntervalMin}
                />
                <Input type="number" min={1} max={1440} value={intervalMin} onChange={e => setIntervalMin(e.target.value)} aria-label="自定义检测间隔分钟" />
              </InlineStack>
            </Field>
            {activeOnly && (
              <FormGrid>
                <Field label="判断「是否在使用」的时间窗（分钟）"><Input type="number" min={1} max={1440} value={windowMin} onChange={e => setWindowMin(e.target.value)} /></Field>
                {targetType === "group" ? (
                  <Field label="最少活跃用户数（或下方最少请求数）"><Input type="number" min={0} max={10000} value={minUsers} onChange={e => setMinUsers(e.target.value)} /></Field>
                ) : (
                  <Field label="窗口内最少调用次数（达标即触发）"><Input type="number" min={1} max={1000000} value={minReqs} onChange={e => setMinReqs(e.target.value)} /></Field>
                )}
              </FormGrid>
            )}
            {activeOnly && targetType === "group" && (
              <FormGrid>
                <Field label="或窗口内最少请求数"><Input type="number" min={0} max={1000000} value={minReqs} onChange={e => setMinReqs(e.target.value)} /></Field>
                <Field label="高峰自动加密（人数 / 间隔分钟）">
                  <InlineStack>
                    <Input type="number" min={1} value={peakUsers} onChange={e => setPeakUsers(e.target.value)} aria-label="高峰活跃用户阈值" />
                    <Input type="number" min={1} value={peakIntervalMin} onChange={e => setPeakIntervalMin(e.target.value)} aria-label="高峰间隔分钟" />
                  </InlineStack>
                </Field>
              </FormGrid>
            )}
            <FormGrid>
              <Field label="异常快速复核间隔（分钟）"><Input type="number" min={1} max={240} value={recheckMin} onChange={e => setRecheckMin(e.target.value)} /></Field>
              <Field label="单日最高预算熔断"><Input prefix="$" type="number" min={0} step="0.1" value={dailyUSD} onChange={e => setDailyUSD(e.target.value)} /></Field>
            </FormGrid>
            <Field label="单日最高 Token 熔断"><Input type="number" min={0} value={dailyTokens} onChange={e => setDailyTokens(e.target.value)} /></Field>
          </FormSection>

          <InsetGroup title="开关、可见性与无人值守凭据">
            <InsetRow label="启用此巡检计划"><Switch label="启用此巡检计划" checked={enabled} onChange={setEnabled} /></InsetRow>
            {targetType === "group" && (
              <InsetRow label="在公开首页及用户端展示此计划"><Switch label="公开展示此计划" checked={publicVisible} onChange={setPublicVisible} /></InsetRow>
            )}
            {targetType === "group" && (
              <InsetRow label="巡检专用受限 Key" hint={existing?.has_patrol_key ? "已绑定本计划限额巡检密钥" : "保存计划后可一键签发绑定本组且带日限额的专用密钥"}>
                {isEdit && (
                  <Button
                    size="xs"
                    variant="outline"
                    busy={mintAct.busy}
                    onClick={() => void mintAct.run(async () => {
                      await api(`/admin/patrol/policies/${target.policyID}/mint-key`, patrolPolicySchema, "POST", {});
                      setMintNotice("已自动创建并绑定本计划专用日限额巡检 Key");
                    })}
                  >
                    <KeyRound aria-hidden />一键签发绑定
                  </Button>
                )}
              </InsetRow>
            )}
          </InsetGroup>

          {targetType === "group" && (
            <Field label="或手动填入现有分组 Key（留空保持不变）">
              <PasswordInput toggleLabel="分组巡检密钥" autoComplete="off" value={patrolKey} onChange={e => setPatrolKey(e.target.value)} placeholder="sk-..." />
            </Field>
          )}

          {mintNotice && <Feedback tone="success">{mintNotice}</Feedback>}
          <ErrorLine value={saveAct.error ?? mintAct.error ?? delAct.error} />
        </Stack>
      </Form>
    </Overlay>
  );
}

export function ProbeTemplatesDialog({open, onClose}: {open: boolean; onClose: () => void}) {
  const [rev, bump] = useState(0);
  const list = useResource(() => api("/admin/patrol/templates", z.array(probeTemplateSchema)), "probe-templates", open, rev);
  const [name, setName] = useState("");
  const [protocol, setProtocol] = useState("chat_completions");
  const [sysPrompt, setSysPrompt] = useState("");
  const [userPrompt, setUserPrompt] = useState("");
  const [effort, setEffort] = useState("");
  const [matchKind, setMatchKind] = useState("exact_number");
  const [expected, setExpected] = useState("");
  const act = useAction();

  return (
    <Overlay
      open={open}
      onClose={onClose}
      title="自定义探针模板管理"
      busy={act.busy}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>关闭</Button>
          <Button type="submit" form="new-probe-tpl" busy={act.busy}>添加模板</Button>
        </>
      }
    >
      <Stack>
        <Resource state={list}>
          {items =>
            items.length === 0 ? (
              <EmptyState title="暂无自定义模板" description="可在下方录入私有糖果题、金丝雀指令或正则校验规则。" />
            ) : (
              <InsetGroup title="已有模板">
                {items.map(item => (
                  <InsetRow key={item.id} label={item.name} hint={`${protocolLabel(item.protocol)} · ${matchKindLabel(item.match_kind)}${item.expected ? `：${item.expected}` : ""}`}>
                    <Button
                      size="xs"
                      variant="destructive"
                      busy={act.busy}
                      onClick={() => void act.run(async () => {
                        await api(`/admin/patrol/templates/${item.id}`, empty, "DELETE");
                        bump(v => v + 1);
                      })}
                    >
                      删除
                    </Button>
                  </InsetRow>
                ))}
              </InsetGroup>
            )
          }
        </Resource>

        <Form
          id="new-probe-tpl"
          busy={act.busy}
          onSubmit={e => {
            e.preventDefault();
            void act.run(async () => {
              const cleanName = name.trim();
              const cleanPrompt = userPrompt.trim();
              const cleanExpected = expected.trim();
              if (!cleanName) throw new Error("请输入模板名称");
              if (!cleanPrompt) throw new Error("请输入测试题目或用户提示词");
              if (matchKind === "regex" && cleanExpected) {
                try {
                  new RegExp(cleanExpected);
                } catch {
                  throw new Error("期望匹配值为无效的正则表达式");
                }
              }
              await api("/admin/patrol/templates", probeTemplateSchema, "POST", {
                id: 0,
                name: cleanName,
                protocol,
                system_prompt: sysPrompt,
                user_prompt: cleanPrompt,
                effort,
                stream: true,
                max_tokens: 2048,
                match_kind: matchKind,
                expected: cleanExpected,
                min_reasoning_tokens: 0,
                max_ttft_ms: 0,
              });
              setName("");
              setSysPrompt("");
              setUserPrompt("");
              setExpected("");
              setEffort("");
              bump(v => v + 1);
            });
          }}
        >
          <FormSection title="新建自定义探针模板">
            <FormGrid>
              <Field label="模板名称"><Input value={name} onChange={e => setName(e.target.value)} placeholder="如：多步逻辑推理题 v2" required /></Field>
              <Field label="协议">
                <Select value={protocol} onChange={e => setProtocol(e.target.value)}>
                  <option value="chat_completions">对话补全</option>
                  <option value="responses">响应接口</option>
                  <option value="messages">消息接口</option>
                </Select>
              </Field>
            </FormGrid>
            <Field label="系统提示词（可选）"><Input value={sysPrompt} onChange={e => setSysPrompt(e.target.value)} placeholder="仅输出最终结果数字，不要解释" /></Field>
            <Field label="测试题目 / 用户提示词"><Textarea value={userPrompt} onChange={e => setUserPrompt(e.target.value)} required /></Field>
            <FormGrid>
              <Field label="判定方式">
                <Select value={matchKind} onChange={e => setMatchKind(e.target.value)}>
                  <option value="exact_number">精确数值匹配</option>
                  <option value="contains">包含指定文本</option>
                  <option value="regex">正则表达式匹配</option>
                  <option value="status_ok">仅校验流式正常返回</option>
                </Select>
              </Field>
              <Field label="期望命中值"><Input value={expected} onChange={e => setExpected(e.target.value)} placeholder="例如：21" /></Field>
            </FormGrid>
            <Field label="默认推理强度">
              <Select value={effort} onChange={e => setEffort(e.target.value)}>
                <option value="">不指定</option>
                <option value="low">低</option>
                <option value="medium">中</option>
                <option value="high">高</option>
              </Select>
            </Field>
            <ErrorLine value={act.error} />
          </FormSection>
        </Form>
      </Stack>
    </Overlay>
  );
}
