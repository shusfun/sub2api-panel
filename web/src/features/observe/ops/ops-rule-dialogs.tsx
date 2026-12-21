import {useEffect, useId, useState} from "react";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {cooldownRuleResultSchema, empty} from "@/schemas";
import {
  Button, ErrorLine, Field, Form, FormGrid, InlineStack, Input, Overlay,
  QuickPills, Segmented, Switch, Textarea, withSiteKey,
} from "@/ui";
import type {OpsErrorRow} from "./ops-inspector";

const durationPresets = [
  {value: "5", label: "5 分钟"},
  {value: "15", label: "15 分钟"},
  {value: "60", label: "1 小时"},
  {value: "360", label: "6 小时"},
  {value: "1440", label: "24 小时"},
] as const;

const scopeOptions = [
  ["account", "冷却整个账号"],
  ["model", "仅冷却当前模型"],
] as const;

const matchModeOptions = [
  ["any", "命中任一关键词"],
  ["all", "命中全部关键词"],
] as const;

function parseKeywords(raw: string): string[] {
  return raw
    .split(/[\n,]+/)
    .map(s => s.trim())
    .filter(Boolean);
}

export function OpsCooldownRuleDialog({
  siteKey,
  open,
  errorRow,
  suggestedKeywords,
  summary,
  onClose,
  onSaved,
}: {
  siteKey: string;
  open: boolean;
  errorRow?: OpsErrorRow;
  suggestedKeywords: readonly string[];
  summary: string;
  onClose: () => void;
  onSaved: (message: string) => void;
}) {
  const formID = useId();
  const save = useAction();
  const effectiveCode = errorRow?.upstream_status_code ?? errorRow?.status_code ?? 429;
  const [errorCode, setErrorCode] = useState(String(effectiveCode));
  const [keywordsText, setKeywordsText] = useState("");
  const [durationMinutes, setDurationMinutes] = useState("60");
  const [scope, setScope] = useState<"account" | "model">("account");
  const [description, setDescription] = useState("");
  const [pauseNow, setPauseNow] = useState(false);

  useEffect(() => {
    if (!open || !errorRow) return;
    const code = errorRow.upstream_status_code ?? errorRow.status_code;
    setErrorCode(String(code));
    setKeywordsText(suggestedKeywords[0] ?? "");
    setDurationMinutes(code === 401 || code === 403 ? "1440" : code === 429 ? "15" : "60");
    setScope(code === 401 || code === 403 ? "account" : "model");
    setDescription(`来自 OPS 报错 #${errorRow.id}（HTTP ${code}）`);
    setPauseNow(code === 401 || code === 403);
    save.clearError();
  }, [open, errorRow, suggestedKeywords]);

  if (!errorRow?.account_id) return null;

  const currentKeywords = parseKeywords(keywordsText);
  const toggleCandidate = (word: string) => {
    const exists = currentKeywords.some(k => k.toLowerCase() === word.toLowerCase());
    const next = exists
      ? currentKeywords.filter(k => k.toLowerCase() !== word.toLowerCase())
      : [...currentKeywords, word];
    setKeywordsText(next.join("\n"));
  };

  return (
    <Overlay
      open={open}
      onClose={onClose}
      title="按此错误添加账号自动冷却规则"
      busy={save.busy}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} variant="default" busy={save.busy} disabled={currentKeywords.length === 0}>
            保存冷却规则
          </Button>
        </>
      }
    >
      <Form
        id={formID}
        busy={save.busy}
        onSubmit={e => {
          e.preventDefault();
          void save.run(async () => {
            const code = Number(errorCode);
            const mins = Number(durationMinutes);
            const keywords = parseKeywords(keywordsText);
            if (!Number.isInteger(code) || code < 100 || code > 599) {
              throw new Error("匹配状态码必须为 100–599 的整数");
            }
            if (!Number.isInteger(mins) || mins < 1 || mins > 43200) {
              throw new Error("冷却时长必须为 1–43200 的整数分钟");
            }
            if (keywords.length === 0) {
              throw new Error("请至少填写一个报错匹配关键词");
            }
            const res = await api(withSiteKey(`/admin/accounts/${errorRow.account_id}/cooldown-rules`, siteKey), cooldownRuleResultSchema, "POST", {
              error_code: code,
              keywords,
              duration_minutes: mins,
              scope,
              description: description.trim(),
              pause_now: pauseNow,
            });
            onSaved(`已追加自动冷却规则（当前共 ${res.rules_count} 条）${res.paused ? "，并已暂停该账号调度" : ""}`);
            onClose();
          });
        }}
      >
        <p className="muted text-fine">
          目标账号：{errorRow.account_name || `上游账号 ${errorRow.account_id}`}
        </p>

        {summary && (
          <Field label="上游报错摘要">
            <div className="code-mono text-fine muted">{summary}</div>
          </Field>
        )}

        <FormGrid cols={2}>
          <Field label="匹配上游状态码">
            <Input type="number" required min={100} max={599} value={errorCode} onChange={e => setErrorCode(e.target.value)} />
          </Field>
          <Field label="冷却作用范围">
            <Segmented label="冷却作用范围" value={scope} options={scopeOptions} onChange={setScope} />
          </Field>
        </FormGrid>

        <Field label="触发冷却时长（分钟）">
          <InlineStack wrap density="compact">
            <QuickPills
              label="常用冷却时长"
              value={durationPresets.some(p => p.value === durationMinutes) ? durationMinutes : ""}
              options={durationPresets}
              onChange={setDurationMinutes}
            />
            <Input type="number" required min={1} max={43200} value={durationMinutes} onChange={e => setDurationMinutes(e.target.value)} aria-label="自定义冷却分钟数" />
          </InlineStack>
        </Field>

        {suggestedKeywords.length > 0 && (
          <Field label="一键提取报错关键词（点击添加或取消）">
            <InlineStack wrap density="compact">
              {suggestedKeywords.map(word => {
                const active = currentKeywords.some(k => k.toLowerCase() === word.toLowerCase());
                return (
                  <Button key={word} type="button" size="xs" variant={active ? "secondary" : "outline"} onClick={() => toggleCandidate(word)}>
                    {active ? `✓ ${word}` : `+ ${word}`}
                  </Button>
                );
              })}
            </InlineStack>
          </Field>
        )}

        <Field label="匹配关键词（每行一个，命中任意即触发冷却）">
          <Textarea
            rows={3}
            required
            value={keywordsText}
            onChange={e => setKeywordsText(e.target.value)}
            placeholder="例如：INSUFFICIENT_BALANCE 或 rate_limit_exceeded"
          />
        </Field>

        <Field label="备注说明">
          <Input value={description} onChange={e => setDescription(e.target.value)} placeholder="方便后续排查这条冷却规则的来源" />
        </Field>

        <Field label="立即止血">
          <Switch label="保存规则的同时立即暂停该账号参与调度" checked={pauseNow} onChange={setPauseNow} />
        </Field>

        <ErrorLine value={save.error} />
      </Form>
    </Overlay>
  );
}

export function OpsPassthroughRuleDialog({
  siteKey,
  open,
  errorRow,
  suggestedKeywords,
  onClose,
  onSaved,
}: {
  siteKey: string;
  open: boolean;
  errorRow?: OpsErrorRow;
  suggestedKeywords: readonly string[];
  onClose: () => void;
  onSaved: (message: string) => void;
}) {
  const formID = useId();
  const save = useAction();
  const [name, setName] = useState("");
  const [errorCode, setErrorCode] = useState("429");
  const [keywordsText, setKeywordsText] = useState("");
  const [matchMode, setMatchMode] = useState<"any" | "all">("any");
  const [passthroughCode, setPassthroughCode] = useState(true);
  const [passthroughBody, setPassthroughBody] = useState(true);
  const [skipMonitoring, setSkipMonitoring] = useState(false);

  useEffect(() => {
    if (!open || !errorRow) return;
    const code = errorRow.upstream_status_code ?? errorRow.status_code;
    setName(`${errorRow.platform || "upstream"}-${code}-透传`);
    setErrorCode(String(code));
    setKeywordsText(suggestedKeywords[0] ?? "");
    setMatchMode("any");
    setPassthroughCode(true);
    setPassthroughBody(true);
    setSkipMonitoring(code === 400 || code === 422);
    save.clearError();
  }, [open, errorRow, suggestedKeywords]);

  if (!errorRow) return null;

  const currentKeywords = parseKeywords(keywordsText);
  const toggleCandidate = (word: string) => {
    const exists = currentKeywords.some(k => k.toLowerCase() === word.toLowerCase());
    const next = exists
      ? currentKeywords.filter(k => k.toLowerCase() !== word.toLowerCase())
      : [...currentKeywords, word];
    setKeywordsText(next.join("\n"));
  };

  return (
    <Overlay
      open={open}
      onClose={onClose}
      title="转为全局错误透传规则"
      busy={save.busy}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} variant="default" busy={save.busy}>创建透传规则</Button>
        </>
      }
    >
      <Form
        id={formID}
        busy={save.busy}
        onSubmit={e => {
          e.preventDefault();
          void save.run(async () => {
            const code = Number(errorCode);
            if (!name.trim()) {
              throw new Error("请输入透传规则名称");
            }
            if (!Number.isInteger(code) || code < 100 || code > 599) {
              throw new Error("匹配状态码必须为 100–599 的整数");
            }
            await api(withSiteKey("/admin/error-passthrough-rules", siteKey), empty, "POST", {
              name: name.trim(),
              enabled: true,
              priority: 100,
              error_codes: [code],
              keywords: parseKeywords(keywordsText),
              match_mode: matchMode,
              platforms: errorRow.platform ? [errorRow.platform] : [],
              passthrough_code: passthroughCode,
              response_code: null,
              passthrough_body: passthroughBody,
              custom_message: null,
              skip_monitoring: skipMonitoring,
              description: `来自 OPS 报错 #${errorRow.id}`,
            });
            onSaved(`已创建透传规则「${name.trim()}」`);
            onClose();
          });
        }}
      >
        <p className="muted text-fine">
          平台：{errorRow.platform || "全部"} · 创建后可在「上游规则」统一管理
        </p>

        <FormGrid cols={2}>
          <Field label="规则名称">
            <Input required value={name} onChange={e => setName(e.target.value)} />
          </Field>
          <Field label="匹配上游状态码">
            <Input type="number" required min={100} max={599} value={errorCode} onChange={e => setErrorCode(e.target.value)} />
          </Field>
        </FormGrid>

        {suggestedKeywords.length > 0 && (
          <Field label="一键提取报错关键词">
            <InlineStack wrap density="compact">
              {suggestedKeywords.map(word => {
                const active = currentKeywords.some(k => k.toLowerCase() === word.toLowerCase());
                return (
                  <Button key={word} type="button" size="xs" variant={active ? "secondary" : "outline"} onClick={() => toggleCandidate(word)}>
                    {active ? `✓ ${word}` : `+ ${word}`}
                  </Button>
                );
              })}
            </InlineStack>
          </Field>
        )}

        <Field label="匹配关键词（可选，每行一个）">
          <Textarea rows={3} value={keywordsText} onChange={e => setKeywordsText(e.target.value)} placeholder="留空则按状态码直接匹配" />
        </Field>

        <Field label="关键词匹配方式">
          <Segmented label="关键词匹配方式" value={matchMode} options={matchModeOptions} onChange={setMatchMode} />
        </Field>

        <FormGrid cols={3}>
          <Field label="透传状态码">
            <Switch label="原样返回状态码" checked={passthroughCode} onChange={setPassthroughCode} />
          </Field>
          <Field label="透传响应体">
            <Switch label="原样返回报错内容" checked={passthroughBody} onChange={setPassthroughBody} />
          </Field>
          <Field label="跳过告警统计">
            <Switch label="不计入 OPS 异常率" checked={skipMonitoring} onChange={setSkipMonitoring} />
          </Field>
        </FormGrid>

        <ErrorLine value={save.error} />
      </Form>
    </Overlay>
  );
}
