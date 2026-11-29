import {useState} from "react";
import {z} from "zod";
import {api, streamProbe} from "@/lib/http";
import {ephemeralPassSchema, patrolPolicySchema, type ProbeReport} from "@/schemas";
import {navigateTo} from "@/app/route";
import {useResource} from "@/lib/requests";
import {
  Badge,
  Button,
  CopyButton,
  Feedback,
  Field,
  FormSection,
  InlineStack,
  Input,
  InsetGroup,
  InsetRow,
  ModelSelect,
  Resource,
  Segmented,
  Select,
  Textarea,
  type ModelCatalog,
} from "@/ui";

export function AccountProbeSection({
  accountID,
  models,
  busy,
  runAction,
}: {
  accountID: number;
  models: ModelCatalog;
  busy: boolean;
  runAction: (work: (trace: string) => Promise<void>) => Promise<void>;
}) {
  const [testModel, setTestModel] = useState("");
  const [testEngine, setTestEngine] = useState<"official" | "custom" | "lmfpd" | "gpt-relay-inspector">("official");
  const [testProtocol, setTestProtocol] = useState("responses");
  const [testEffort, setTestEffort] = useState("");
  const [testPreset, setTestPreset] = useState("fast");
  const [testSysPrompt, setTestSysPrompt] = useState("");
  const [testPrompt, setTestPrompt] = useState("");
  const [probeStatus, setProbeStatus] = useState("");
  const [probeStreamText, setProbeStreamText] = useState("");
  const [probeReport, setProbeReport] = useState<ProbeReport>();
  const [probePass, setProbePass] = useState<z.infer<typeof ephemeralPassSchema>>();

  return (
    <FormSection title="多引擎连通性与验真探测（沙箱隔离 · 测完即焚）">
      <Field label="检测引擎">
        <Segmented
          label="检测引擎"
          value={testEngine}
          onChange={setTestEngine}
          options={[
            ["official", "原生快检"],
            ["custom", "自定义输入"],
            ["lmfpd", "LM 指纹"],
            ["gpt-relay-inspector", "少点套路"],
          ] as const}
        />
      </Field>

      <Field label="测试模型">
        <ModelSelect label="测试模型" value={testModel} onChange={setTestModel} placeholder="留空使用平台默认模型" catalog={models} allowCustom />
      </Field>

      {testEngine !== "official" && (
        <InlineStack wrap>
          <Field label="网关协议">
            <Select value={testProtocol} onChange={e => setTestProtocol(e.target.value)}>
              <option value="responses">Responses</option>
              <option value="chat_completions">Chat Completions</option>
              <option value="messages">Anthropic Messages</option>
            </Select>
          </Field>
          <Field label="推理强度">
            <Select value={testEffort} onChange={e => setTestEffort(e.target.value)}>
              <option value="">默认</option>
              <option value="low">Low</option>
              <option value="medium">Medium</option>
              <option value="high">High</option>
            </Select>
          </Field>
          {testEngine === "gpt-relay-inspector" && (
            <Field label="取证档位">
              <Select value={testPreset} onChange={e => setTestPreset(e.target.value)}>
                <option value="fast">极速快检</option>
                <option value="full">19 针深测</option>
              </Select>
            </Field>
          )}
        </InlineStack>
      )}

      {testEngine === "custom" && (
        <>
          <Field label="System 提示词（可选）">
            <Input value={testSysPrompt} onChange={e => setTestSysPrompt(e.target.value)} placeholder="如：只回答最终数字，不要输出多余文字" />
          </Field>
          <Field label="自定义输入内容（留空默认跑糖果推理题）">
            <Textarea value={testPrompt} onChange={e => setTestPrompt(e.target.value)} placeholder="突破官方固定测试词，经单号临时隔离沙箱实测真实响应…" />
          </Field>
        </>
      )}

      <InlineStack wrap>
        <Button
          size="sm"
          busy={busy}
          onClick={() =>
            void runAction(async () => {
              setProbeReport(undefined);
              setProbeStreamText("");
              setProbeStatus("正在发起探测…");
              const rep = await streamProbe(
                `/admin/accounts/${accountID}/probe`,
                {
                  engine: testEngine,
                  model: testModel.trim(),
                  protocol: testProtocol,
                  effort: testEffort,
                  preset: testPreset,
                  system_prompt: testSysPrompt,
                  prompt: testPrompt,
                },
                {
                  onStatus: setProbeStatus,
                  onDelta: chunk => setProbeStreamText(prev => (prev.length < 2400 ? prev + chunk : prev)),
                },
              );
              setProbeStatus("");
              setProbeReport(rep);
            })
          }
        >
          开始探测
        </Button>
        <Button
          size="sm"
          variant="outline"
          busy={busy}
          onClick={() =>
            void runAction(async () => {
              const pass = await api(`/admin/accounts/${accountID}/probe-pass`, ephemeralPassSchema, "POST", {});
              setProbePass(pass);
            })
          }
        >
          签发 10 分钟外部验号通行证
        </Button>
      </InlineStack>

      {probeStatus && <Feedback>{probeStatus}</Feedback>}

      {probeReport && (
        <InsetGroup title="探测结论">
          <InsetRow label="判定状态">
            <Badge variant="soft" tone={probeReport.verdict === "ok" ? "ok" : probeReport.verdict === "degraded" ? "warn" : "bad"}>
              {probeReport.verdict === "ok" ? "正常通过" : probeReport.verdict === "degraded" ? "降智或特征偏差" : "探测失败"}
            </Badge>
          </InsetRow>
          <InsetRow label="耗时与首字">
            <span className="weir-digits">{`${(probeReport.duration_ms / 1000).toFixed(2)}s · 首字 ${probeReport.ttft_ms}ms`}</span>
          </InsetRow>
          {(probeReport.input_tokens > 0 || probeReport.output_tokens > 0) && (
            <InsetRow label="Token 消耗">
              <span className="weir-digits">{`输入 ${probeReport.input_tokens} · 输出 ${probeReport.output_tokens}${probeReport.reasoning_tokens > 0 ? `（推理 ${probeReport.reasoning_tokens}）` : ""}`}</span>
            </InsetRow>
          )}
          {probeReport.predicted_model && (
            <InsetRow label="指纹识别模型">
              <span>{`${probeReport.predicted_model}${probeReport.confidence ? `（${(probeReport.confidence * 100).toFixed(1)}%）` : ""}`}</span>
            </InsetRow>
          )}
          <InsetRow label="结论摘要">
            <span>{probeReport.summary}</span>
          </InsetRow>
        </InsetGroup>
      )}

      {(probeReport?.reply || probeStreamText) && (
        <div className="patrol-reply-box">{probeReport?.reply || probeStreamText}</div>
      )}

      {probePass && (
        <InsetGroup title={`一次性外部验号通行证（限额 ${probePass.quota_usd} · 到期自动销毁）`}>
          <InsetRow label="网关 Base URL" hint={probePass.base_url}>
            <CopyButton value={probePass.base_url} label="复制地址" />
          </InsetRow>
          <InsetRow label="短效探测 Key">
            <CopyButton value={probePass.api_key} label="复制临时密钥" />
          </InsetRow>
          <InsetRow label="外部公信力复核">
            <InlineStack wrap>
              <Button size="xs" variant="outline" onClick={() => window.open(probePass.inspector_url, "_blank", "noopener,noreferrer")}>
                打开少点套路
              </Button>
              <Button size="xs" variant="outline" onClick={() => window.open(probePass.ikale_url, "_blank", "noopener,noreferrer")}>
                打开 LM Detector
              </Button>
            </InlineStack>
          </InsetRow>
        </InsetGroup>
      )}
    </FormSection>
  );
}

function formatPlanInterval(mins: number) {
  if (mins >= 1440) return `每 ${Math.round(mins / 1440)} 天`;
  if (mins >= 60 && mins % 60 === 0) return `每 ${mins / 60} 小时`;
  return `每 ${mins} 分钟`;
}

export function AccountScheduledTests({accountID}: {accountID: number}) {
  const path = `/admin/patrol/policies?account_id=${accountID}`;
  const plans = useResource(() => api(path, z.array(patrolPolicySchema)), path, true);

  return (
    <InsetGroup
      title="关联的智能巡检计划"
      actions={
        <Button size="xs" variant="outline" onClick={() => navigateTo("patrol", {new_account: accountID})}>
          前往统一计划中心新增 →
        </Button>
      }
    >
      <Resource state={plans}>
        {items => (
          <>
            {items.length === 0 ? (
              <InsetRow
                label="暂未单独配置账号巡检计划"
                hint="定时测活已统一收口至「渠道健康 → 智能巡检计划」，支持按渠道或单账号建多条计划，并按在用活跃度自动免检省 Token。"
              />
            ) : (
              items.map(plan => (
                <InsetRow
                  key={plan.id}
                  label={plan.name || plan.model || `计划 #${plan.id}`}
                  hint={`${formatPlanInterval(plan.interval_minutes)} · ${plan.active_only ? "仅在使用时检测（无人用免检）" : "固定周期检测"}`}
                >
                  <InlineStack density="compact">
                    <Badge variant="soft" tone={plan.enabled ? "ok" : "neutral"}>{plan.enabled ? "已启用" : "已暂停"}</Badge>
                    <Button size="xs" variant="ghost" onClick={() => navigateTo("patrol", {edit: plan.id})}>
                      去编辑 →
                    </Button>
                  </InlineStack>
                </InsetRow>
              ))
            )}
          </>
        )}
      </Resource>
    </InsetGroup>
  );
}
