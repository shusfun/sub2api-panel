import {useState} from "react";
import {RotateCcw, ShieldAlert} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {empty, opsSettingsBundleSchema} from "@/schemas";
import {
  Button, ErrorLine, Feedback, Field, Form, FormActions, FormGrid, FormSection, InlineStack, Input,
  InsetGroup, InsetRow, Select, Switch, withSiteKey,
} from "@/ui";

export function OpsSettingsForm({
  siteKey,
  canWrite,
  bundle,
  savedNotice,
  onSaved,
}: {
  siteKey: string;
  canWrite: boolean;
  bundle: z.infer<typeof opsSettingsBundleSchema>;
  savedNotice: string;
  onSaved: () => void;
}) {
  const save = useAction();
  const [emailEnabled, setEmailEnabled] = useState(bundle.email.alert.enabled);
  const [recipients, setRecipients] = useState(bundle.email.alert.recipients.join(", "));
  const [slaMin, setSlaMin] = useState(String(bundle.thresholds.sla_percent_min ?? 99));
  const [ttftMax, setTtftMax] = useState(String(bundle.thresholds.ttft_p99_ms_max ?? 5000));
  const [reqErrMax, setReqErrMax] = useState(String(bundle.thresholds.request_error_rate_percent_max ?? 5));
  const [upErrMax, setUpErrMax] = useState(String(bundle.thresholds.upstream_error_rate_percent_max ?? 5));
  const [logLevel, setLogLevel] = useState(bundle.logging.level || "info");
  const [ignoreCanceled, setIgnoreCanceled] = useState(bundle.advanced.ignore_context_canceled);
  const [ignoreInvalidKey, setIgnoreInvalidKey] = useState(bundle.advanced.ignore_invalid_api_key_errors);
  const [ignoreNoBalance, setIgnoreNoBalance] = useState(bundle.advanced.ignore_insufficient_balance_errors);
  const [evalInterval, setEvalInterval] = useState(String(bundle.alert_runtime?.evaluation_interval_seconds ?? 30));
  const [distLockEnabled, setDistLockEnabled] = useState(bundle.alert_runtime?.distributed_lock.enabled ?? false);
  const [silencingEnabled, setSilencingEnabled] = useState(bundle.alert_runtime?.silencing.enabled ?? false);

  return (
    <Form
      busy={save.busy}
      onSubmit={() => {
        if (!canWrite) return;
        void save.run(async () => {
          const parseOptionalPct = (raw: string, label: string) => {
            const trimmed = raw.trim();
            if (!trimmed) return null;
            const num = Number(trimmed);
            if (!Number.isFinite(num) || num < 0 || num > 100) {
              throw new Error(`${label}必须为 0–100 的数字`);
            }
            return num;
          };
          const trimmedTtft = ttftMax.trim();
          let ttftVal: number | null = null;
          if (trimmedTtft) {
            const num = Number(trimmedTtft);
            if (!Number.isFinite(num) || num < 0) throw new Error("TTFT P99 上限必须为不小于 0 的数字");
            ttftVal = num;
          }
          const evalNum = Number(evalInterval);
          if (bundle.alert_runtime && (!Number.isInteger(evalNum) || evalNum < 5 || evalNum > 3600)) {
            throw new Error("告警评估间隔必须为 5–3600 的整数秒");
          }
          await api(withSiteKey("/admin/ops/settings", siteKey), empty, "PUT", {
            thresholds: {
              sla_percent_min: parseOptionalPct(slaMin, "最低 SLA 红线"),
              ttft_p99_ms_max: ttftVal,
              request_error_rate_percent_max: parseOptionalPct(reqErrMax, "请求错误率红线"),
              upstream_error_rate_percent_max: parseOptionalPct(upErrMax, "上游错误率红线"),
            },
            email: {
              ...bundle.email,
              alert: {
                ...bundle.email.alert,
                enabled: emailEnabled,
                recipients: recipients.split(/[,，\s]+/).map(s => s.trim()).filter(Boolean),
              },
            },
            logging: {...bundle.logging, level: logLevel},
            advanced: {
              ...bundle.advanced,
              ignore_context_canceled: ignoreCanceled,
              ignore_invalid_api_key_errors: ignoreInvalidKey,
              ignore_insufficient_balance_errors: ignoreNoBalance,
            },
            ...(bundle.alert_runtime ? {
              alert_runtime: {
                ...bundle.alert_runtime,
                evaluation_interval_seconds: evalNum,
                distributed_lock: {...bundle.alert_runtime.distributed_lock, enabled: distLockEnabled},
                silencing: {...bundle.alert_runtime.silencing, enabled: silencingEnabled},
              },
            } : {}),
          });
          onSaved();
        });
      }}
    >
      <div className="split-grid-2">
        <FormSection title="监控红线阈值与邮件告警">
          <InsetGroup>
            <InsetRow label="启用邮件告警通知" hint="达到规则阈值时自动向收件人发送通知">
              <Switch hideLabel label="启用邮件告警" checked={emailEnabled} disabled={!canWrite} onChange={setEmailEnabled} />
            </InsetRow>
          </InsetGroup>
          <Field label="告警收件邮箱（逗号分隔）">
            <Input value={recipients} disabled={!canWrite} onChange={e => setRecipients(e.target.value)} placeholder="ops@example.com" />
          </Field>
          <FormGrid>
            <Field label="最低 SLA 红线 (%)"><Input type="number" step="0.1" disabled={!canWrite} value={slaMin} onChange={e => setSlaMin(e.target.value)} /></Field>
            <Field label="TTFT P99 上限 (ms)"><Input type="number" disabled={!canWrite} value={ttftMax} onChange={e => setTtftMax(e.target.value)} /></Field>
            <Field label="请求错误率红线 (%)"><Input type="number" step="0.1" disabled={!canWrite} value={reqErrMax} onChange={e => setReqErrMax(e.target.value)} aria-label="请求错误率红线" /></Field>
            <Field label="上游错误率红线 (%)"><Input type="number" step="0.1" disabled={!canWrite} value={upErrMax} onChange={e => setUpErrMax(e.target.value)} aria-label="上游错误率红线" /></Field>
          </FormGrid>
        </FormSection>

        <FormSection title="运行时日志与噪音过滤">
          <Field label="运行时日志级别">
            <InlineStack density="compact">
              <div className="row-field">
                <Select value={logLevel} disabled={!canWrite} onChange={e => setLogLevel(e.target.value)}>
                  <option value="debug">调试</option>
                  <option value="info">信息</option>
                  <option value="warn">警告</option>
                  <option value="error">错误</option>
                </Select>
              </div>
              <Button
                size="sm"
                variant="outline"
                disabled={!canWrite}
                busy={save.busy}
                onClick={() => void save.run(async () => {
                  const res = await api(withSiteKey("/admin/ops/runtime/logging/reset", siteKey), z.object({level: z.string()}), "POST", {});
                  setLogLevel(res.level || "info");
                  onSaved();
                })}
              >
                <RotateCcw aria-hidden />重置默认
              </Button>
            </InlineStack>
          </Field>
          <InsetGroup>
            <InsetRow label="忽略客户端主动断开" hint="客户端取消请求不计入 SLA 故障统计">
              <Switch hideLabel label="忽略客户端取消" checked={ignoreCanceled} disabled={!canWrite} onChange={setIgnoreCanceled} />
            </InsetRow>
            <InsetRow label="忽略无效 API Key 请求" hint="401 鉴权拒绝不计入网关故障">
              <Switch hideLabel label="忽略无效 Key" checked={ignoreInvalidKey} disabled={!canWrite} onChange={setIgnoreInvalidKey} />
            </InsetRow>
            <InsetRow label="忽略用户余额不足拦截" hint="402/403 余额耗尽不触发渠道告警">
              <Switch hideLabel label="忽略余额不足" checked={ignoreNoBalance} disabled={!canWrite} onChange={setIgnoreNoBalance} />
            </InsetRow>
          </InsetGroup>
        </FormSection>
      </div>

      {bundle.alert_runtime && (
        <FormSection title="告警评估器运行时">
          <FormGrid>
            <Field label="评估周期（秒）">
              <Input type="number" min="5" max="3600" disabled={!canWrite} value={evalInterval} onChange={e => setEvalInterval(e.target.value)} />
            </Field>
          </FormGrid>
          <InsetGroup>
            <InsetRow label="启用分布式锁" hint={`锁键：${bundle.alert_runtime.distributed_lock.key || "默认"} · TTL ${bundle.alert_runtime.distributed_lock.ttl_seconds}s`}>
              <Switch hideLabel label="启用告警分布式锁" checked={distLockEnabled} disabled={!canWrite} onChange={setDistLockEnabled} />
            </InsetRow>
            <InsetRow label="启用告警静默">
              <Switch hideLabel label="启用告警静默" checked={silencingEnabled} disabled={!canWrite} onChange={setSilencingEnabled} />
            </InsetRow>
          </InsetGroup>
        </FormSection>
      )}

      <InsetGroup title="数据保留策略摘要">
        <InsetRow
          label="指标与错误日志保留期"
          hint={`错误日志保留 ${bundle.advanced.data_retention.error_log_retention_days} 天 · 分钟级指标保留 ${bundle.advanced.data_retention.minute_metrics_retention_days} 天 · 小时级指标保留 ${bundle.advanced.data_retention.hourly_metrics_retention_days} 天`}
        />
      </InsetGroup>

      <ErrorLine value={save.error} />
      {savedNotice && <Feedback tone="success">{savedNotice}</Feedback>}
      {canWrite && <FormActions><Button type="submit" busy={save.busy}><ShieldAlert aria-hidden />保存监控与告警设置</Button></FormActions>}
    </Form>
  );
}
