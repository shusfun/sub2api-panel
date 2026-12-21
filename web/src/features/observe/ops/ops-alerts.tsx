import {useId, useState} from "react";
import {Plus, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {empty, opsAlertEventSchema, opsAlertRuleSchema, opsSettingsBundleSchema} from "@/schemas";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, CollapsibleSection, ConfirmDialog, DataTable, EmptyState, ErrorLine,
  Field, FilterSlot, Form, FormGrid, InlineStack, Input, InsetGroup, InsetRow,
  Overlay, Panel, PlatformSelect, QuickPills, Resource, RowActions, Select, SiteScopeEmptyState, Stack, Status, Switch,
  withSiteKey,
} from "@/ui";
import {OpsSettingsForm} from "./ops-settings-form";

type AlertRule = z.infer<typeof opsAlertRuleSchema>;
type AlertEvent = z.infer<typeof opsAlertEventSchema>;

const metricTypeOptions = [
  ["success_rate", "整体可用率 SLA (%)"],
  ["error_rate", "客户端请求错误率 (%)"],
  ["upstream_error_rate", "上游渠道错误率 (%)"],
  ["cpu_usage_percent", "CPU 使用率 (%)"],
  ["memory_usage_percent", "内存使用率 (%)"],
  ["concurrency_queue_depth", "并发排队深度"],
  ["group_available_accounts", "分组可用账号数"],
  ["group_available_ratio", "分组可用账号比例 (%)"],
  ["group_rate_limit_ratio", "分组限流账号比例 (%)"],
  ["account_rate_limited_count", "限流上游账号数"],
  ["account_error_count", "异常上游账号数"],
  ["account_error_ratio", "账号异常比例 (%)"],
  ["account_temp_unscheduled_count", "暂不可调度账号数"],
  ["overload_account_count", "过载上游账号数"],
  ["proxy_expired_count", "已过期代理数"],
  ["proxy_expiring_soon_count", "即将过期代理数"],
] as const;

const percentMetricSet = new Set([
  "success_rate",
  "error_rate",
  "upstream_error_rate",
  "cpu_usage_percent",
  "memory_usage_percent",
  "group_available_ratio",
  "group_rate_limit_ratio",
  "account_error_ratio",
]);

const metricLabelMap: Record<string, string> = Object.fromEntries(metricTypeOptions);

const operatorLabelMap: Record<string, string> = {
  ">": "大于",
  ">=": "不低于",
  "<": "低于",
  "<=": "不超过",
  "==": "等于",
  "!=": "不等于",
};

const severityOptions = [
  ["P0", "P0 · 紧急"],
  ["P1", "P1 · 严重"],
  ["P2", "P2 · 预警"],
  ["P3", "P3 · 提示"],
] as const;

const severityLabelMap: Record<string, string> = Object.fromEntries(severityOptions);

function severityTone(sev: string): "bad" | "warn" | "info" {
  if (sev === "P0" || sev === "P1") return "bad";
  if (sev === "P2") return "warn";
  return "info";
}

const silencePresets = [
  {value: "30", label: "30 分钟"},
  {value: "60", label: "1 小时"},
  {value: "240", label: "4 小时"},
  {value: "1440", label: "24 小时"},
] as const;

const ruleTemplates = [
  {key: "error", label: "请求错误率过高", rule: {name: "请求错误率过高", description: "", metric_type: "error_rate", operator: ">", threshold: 5, window_minutes: 5, sustained_minutes: 1, severity: "P2", cooldown_minutes: 30, notify_email: true}},
  {key: "upstream", label: "上游渠道错误率过高", rule: {name: "上游渠道错误率过高", description: "", metric_type: "upstream_error_rate", operator: ">", threshold: 10, window_minutes: 5, sustained_minutes: 1, severity: "P1", cooldown_minutes: 30, notify_email: true}},
  {key: "sla", label: "可用率 SLA 低于 99%", rule: {name: "可用率 SLA 低于 99%", description: "", metric_type: "success_rate", operator: "<", threshold: 99, window_minutes: 60, sustained_minutes: 1, severity: "P1", cooldown_minutes: 60, notify_email: true}},
  {key: "queue", label: "并发排队堆积", rule: {name: "并发排队堆积", description: "", metric_type: "concurrency_queue_depth", operator: ">", threshold: 20, window_minutes: 5, sustained_minutes: 2, severity: "P2", cooldown_minutes: 30, notify_email: false}},
] as const;

function formatRuleCondition(row: AlertRule) {
  const metric = metricLabelMap[row.metric_type] ?? row.metric_type;
  const op = operatorLabelMap[row.operator] ?? row.operator;
  const unit = percentMetricSet.has(row.metric_type) ? "%" : "";
  return `${metric}${op} ${row.threshold}${unit}（窗口 ${row.window_minutes} 分钟）`;
}

export function OpsAlertsAndSettings({siteKey, revision, onChanged}: {siteKey: string; revision: number; onChanged: () => void}) {
  const formID = useId();
  const silenceFormID = useId();
  const access = usePageAccess("ops", siteKey);
  const canWrite = access.can("write");
  const rules = useResource(() => api(withSiteKey("/admin/ops/alert-rules", siteKey), z.array(opsAlertRuleSchema)), `ops-rules:${siteKey}`, Boolean(siteKey), revision);
  const events = useResource(() => api(withSiteKey("/admin/ops/alert-events", siteKey), z.array(opsAlertEventSchema)), `ops-events-all:${siteKey}`, Boolean(siteKey), revision);
  const settings = useResource(() => api(withSiteKey("/admin/ops/settings", siteKey), opsSettingsBundleSchema), `ops-settings:${siteKey}`, Boolean(siteKey), revision);

  const [ruleModal, setRuleModal] = useState<{mode: "create"} | {mode: "edit"; rule: AlertRule}>();
  const [detailEventID, setDetailEventID] = useState<number>();
  const [silenceEvent, setSilenceEvent] = useState<AlertEvent>();
  const [silenceMinutes, setSilenceMinutes] = useState("60");
  const [silencePlatform, setSilencePlatform] = useState("");
  const [silenceReason, setSilenceReason] = useState("");
  const [notifyEmail, setNotifyEmail] = useState(true);
  const [deletingRule, setDeletingRule] = useState<AlertRule>();
  const [savedNotice, setSavedNotice] = useState("");
  const action = useAction();
  const removal = useAction();

  const eventDetail = useResource(
    () => api(withSiteKey(`/admin/ops/alert-events/${detailEventID}`, siteKey), opsAlertEventSchema),
    detailEventID ? `ops-event-detail:${siteKey}:${detailEventID}` : "ops-event-detail:none",
    Boolean(siteKey && detailEventID),
  );

  if (!siteKey) {
    return (
      <SiteScopeEmptyState
        feature="告警与策略"
        description="告警规则、告警事件与运行时策略按单站配置。请在顶部范围选择器中切换到具体站点。"
      />
    );
  }

  return (
    <Stack>
      <Panel title="近期告警事件" padded={false}>
        <Resource state={events}>
          {rows => (
            <DataTable
              label="告警事件"
              rows={rows}
              rowID={row => row.id}
              empty={<EmptyState title="近期没有告警触发" description="所有监控指标均处于阈值安全范围内。" />}
              onRowClick={row => setDetailEventID(row.id)}
              columns={[
                {id: "time", title: "时间", width: "time", render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.fired_at)}</span>},
                {
                  id: "title",
                  title: "事件",
                  width: "primary",
                  grow: true,
                  render: row => (
                    <div>
                      <InlineStack density="compact">
                        <Badge variant="soft" tone={severityTone(row.severity)}>{severityLabelMap[row.severity] ?? row.severity}</Badge>
                        <strong>{row.title || `规则 ${row.rule_id}`}</strong>
                      </InlineStack>
                      {row.description && <div className="muted text-fine preserve-lines">{row.description}</div>}
                    </div>
                  ),
                },
                {id: "state", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
                {
                  id: "act",
                  title: "",
                  width: "action",
                  align: "end",
                  render: row =>
                    row.status === "firing" && canWrite ? (
                      <RowActions>
                        <Button size="xs" variant="outline" busy={action.busy} onClick={() => void action.run(async () => {
                          await api(withSiteKey(`/admin/ops/alert-events/${row.id}/status`, siteKey), empty, "PUT", {status: "manual_resolved"});
                          onChanged();
                        })}>标记恢复</Button>
                        <Button size="xs" variant="ghost" busy={action.busy} onClick={() => {
                          action.clearError();
                          setSilenceMinutes("60");
                          setSilencePlatform("");
                          setSilenceReason("控制台临时静默");
                          setSilenceEvent(row);
                        }}>静默</Button>
                      </RowActions>
                    ) : null,
                },
              ]}
            />
          )}
        </Resource>
      </Panel>

      <Panel
        title="告警规则"
        padded={false}
        actions={
          canWrite ? (
            <InlineStack density="compact">
              <FilterSlot>
                <Select value="" aria-label="从模板创建规则" onChange={e => {
                  const tpl = ruleTemplates.find(t => t.key === e.target.value);
                  if (tpl) void action.run(async () => { await api(withSiteKey("/admin/ops/alert-rules", siteKey), opsAlertRuleSchema, "POST", {...tpl.rule, enabled: false}); onChanged(); });
                }}>
                  <option value="">从模板创建</option>
                  {ruleTemplates.map(t => <option key={t.key} value={t.key}>{t.label}</option>)}
                </Select>
              </FilterSlot>
              <Button size="sm" className="whitespace-nowrap" onClick={() => { action.clearError(); setNotifyEmail(true); setRuleModal({mode: "create"}); }}><Plus aria-hidden />新建规则</Button>
            </InlineStack>
          ) : undefined
        }
      >
        <Resource state={rules}>
          {rows => (
            <DataTable
              label="告警规则"
              rows={rows}
              rowID={row => row.id ?? row.name}
              empty={<EmptyState title="尚未配置告警规则" action={canWrite ? <Button size="sm" onClick={() => { setNotifyEmail(true); setRuleModal({mode: "create"}); }}><Plus aria-hidden />创建第一条规则</Button> : undefined} />}
              columns={[
                {
                  id: "name",
                  title: "规则名称",
                  width: "text",
                  render: row => <strong>{row.name}</strong>,
                },
                {
                  id: "condition",
                  title: "触发条件与描述",
                  width: "primary",
                  grow: true,
                  render: row => (
                    <div>
                      <div className="text-fine weir-digits">{formatRuleCondition(row)}</div>
                      {row.description && <div className="muted text-fine preserve-lines">{row.description}</div>}
                    </div>
                  ),
                },
                {id: "sev", title: "级别", width: "status", align: "center", render: row => <Badge variant="soft" tone={severityTone(row.severity)}>{severityLabelMap[row.severity] ?? row.severity}</Badge>},
                {
                  id: "on",
                  title: "启用",
                  width: "short",
                  align: "center",
                  render: row => (
                    <Switch
                      hideLabel
                      label={`启用规则 ${row.name}`}
                      checked={row.enabled}
                      disabled={!canWrite}
                      onChange={checked => {
                        if (!row.id) return;
                        void action.run(async () => {
                          await api(withSiteKey(`/admin/ops/alert-rules/${row.id}`, siteKey), opsAlertRuleSchema, "PUT", {...row, enabled: checked});
                          onChanged();
                        });
                      }}
                    />
                  ),
                },
                {
                  id: "ops",
                  title: "操作",
                  width: "action",
                  align: "end",
                  render: row => canWrite ? (
                    <RowActions>
                      <Button size="xs" variant="ghost" onClick={() => { setNotifyEmail(row.notify_email); setRuleModal({mode: "edit", rule: row}); }}>编辑</Button>
                      <Button size="xs" variant="ghost" busy={action.busy} onClick={() => void action.run(async () => {
                        await api(withSiteKey("/admin/ops/alert-rules", siteKey), opsAlertRuleSchema, "POST", {
                          name: `${row.name}（副本）`.slice(0, 100), description: row.description ?? "", enabled: false, metric_type: row.metric_type, operator: row.operator,
                          threshold: row.threshold, window_minutes: row.window_minutes, sustained_minutes: row.sustained_minutes, severity: row.severity,
                          cooldown_minutes: row.cooldown_minutes, notify_email: row.notify_email,
                        });
                        onChanged();
                      })}>复制</Button>
                      <Button size="icon-xs" variant="ghost" title="删除规则" aria-label={`删除 ${row.name}`} onClick={() => setDeletingRule(row)}><Trash2 /></Button>
                    </RowActions>
                  ) : null,
                },
              ]}
            />
          )}
        </Resource>
      </Panel>

      <Resource state={settings}>
        {bundle => (
          <CollapsibleSection
            title="运行策略、阈值与通知设置"
            summary={`SLA 红线 ${bundle.thresholds.sla_percent_min ?? 99}% · 邮件告警${bundle.email.alert.enabled ? "已开启" : "已关闭"}`}
          >
            <OpsSettingsForm key={`${siteKey}-${revision}`} siteKey={siteKey} canWrite={canWrite} bundle={bundle} savedNotice={savedNotice} onSaved={() => { setSavedNotice("运行策略与通知设置已保存"); onChanged(); }} />
          </CollapsibleSection>
        )}
      </Resource>

      <Overlay
        open={detailEventID !== undefined}
        title="告警事件详情"
        onClose={() => setDetailEventID(undefined)}
        footer={<Button variant="outline" onClick={() => setDetailEventID(undefined)}>关闭</Button>}
      >
        <Resource state={eventDetail}>
          {ev => (
            <InsetGroup>
              <InsetRow label="事件标题" hint={ev.title || `规则 ${ev.rule_id}`} />
              <InsetRow label="严重级别"><Badge variant="soft" tone={severityTone(ev.severity)}>{severityLabelMap[ev.severity] ?? ev.severity}</Badge></InsetRow>
              <InsetRow label="状态"><Status value={ev.status} /></InsetRow>
              <InsetRow label="触发时间"><span className="code-mono text-fine">{date(ev.fired_at)}</span></InsetRow>
              {ev.resolved_at && <InsetRow label="恢复时间"><span className="code-mono text-fine">{date(ev.resolved_at)}</span></InsetRow>}
              <InsetRow label="触发值 / 阈值"><span className="weir-digits text-fine">{ev.metric_value ?? "—"} / {ev.threshold_value ?? "—"}</span></InsetRow>
              <InsetRow label="邮件通知"><span className="text-fine">{ev.email_sent ? "已发送" : "未发送"}</span></InsetRow>
              {ev.description && <InsetRow label="描述" vertical><div className="text-fine preserve-lines">{ev.description}</div></InsetRow>}
            </InsetGroup>
          )}
        </Resource>
      </Overlay>

      <Overlay
        open={!!ruleModal}
        title={ruleModal?.mode === "edit" ? "编辑告警规则" : "新建告警规则"}
        onClose={() => setRuleModal(undefined)}
        busy={action.busy}
        footer={<><Button variant="outline" onClick={() => setRuleModal(undefined)}>取消</Button><Button type="submit" form={formID} busy={action.busy}>保存规则</Button></>}
      >
        {ruleModal && (
          <Form
            id={formID}
            busy={action.busy}
            onSubmit={event => {
              const fd = new FormData(event.currentTarget);
              const payload = {
                name: String(fd.get("name") ?? "").trim(),
                description: String(fd.get("description") ?? "").trim(),
                enabled: ruleModal.mode === "edit" ? ruleModal.rule.enabled : true,
                metric_type: String(fd.get("metric_type") ?? "error_rate"),
                operator: String(fd.get("operator") ?? ">"),
                threshold: Number(fd.get("threshold")),
                window_minutes: Number(fd.get("window_minutes")),
                sustained_minutes: Number(fd.get("sustained_minutes") ?? 1),
                severity: String(fd.get("severity") ?? "P2"),
                cooldown_minutes: Number(fd.get("cooldown_minutes")),
                notify_email: notifyEmail,
              };
              void action.run(async () => {
                if (!payload.name) throw new Error("请输入规则名称");
                if (!Number.isFinite(payload.threshold) || payload.threshold < 0) throw new Error("触发阈值必须为不小于 0 的数字");
                if (percentMetricSet.has(payload.metric_type) && payload.threshold > 100) throw new Error("百分比指标阈值不能超过 100%");
                if (![1, 5, 60].includes(payload.window_minutes)) {
                  throw new Error("统计窗口必须为 1、5 或 60 分钟");
                }
                if (!Number.isInteger(payload.sustained_minutes) || payload.sustained_minutes < 1 || payload.sustained_minutes > 1440) {
                  throw new Error("持续时长必须为 1–1440 的整数分钟");
                }
                if (!Number.isInteger(payload.cooldown_minutes) || payload.cooldown_minutes < 0 || payload.cooldown_minutes > 1440) {
                  throw new Error("冷却时间必须为 0–1440 的整数分钟");
                }
                if (ruleModal.mode === "edit" && ruleModal.rule.id) await api(withSiteKey(`/admin/ops/alert-rules/${ruleModal.rule.id}`, siteKey), opsAlertRuleSchema, "PUT", payload);
                else await api(withSiteKey("/admin/ops/alert-rules", siteKey), opsAlertRuleSchema, "POST", payload);
                setRuleModal(undefined);
                onChanged();
              });
            }}
          >
            <Field label="规则名称"><Input name="name" required maxLength={100} defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.name : ""} /></Field>
            <FormGrid>
              <Field label="监控指标"><Select name="metric_type" defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.metric_type : "error_rate"}>{metricTypeOptions.map(([val, text]) => <option key={val} value={val}>{text}</option>)}</Select></Field>
              <Field label="严重级别"><Select name="severity" defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.severity : "P2"}>{severityOptions.map(([val, label]) => <option key={val} value={val}>{label}</option>)}</Select></Field>
              <Field label="比较符"><Select name="operator" defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.operator : ">"}><option value=">">&gt;</option><option value=">=">&gt;=</option><option value="<">&lt;</option><option value="<=">&lt;=</option><option value="==">==</option><option value="!=">!=</option></Select></Field>
              <Field label="触发阈值"><Input name="threshold" type="number" min="0" step="0.1" required defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.threshold : 5} /></Field>
              <Field label="统计窗口（分钟）"><Select name="window_minutes" defaultValue={String(ruleModal.mode === "edit" ? ruleModal.rule.window_minutes : 5)}><option value="1">1 分钟</option><option value="5">5 分钟</option><option value="60">60 分钟</option></Select></Field>
              <Field label="持续时长（分钟）"><Input name="sustained_minutes" type="number" min="1" max="1440" required defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.sustained_minutes : 1} /></Field>
              <Field label="冷却时间（分钟）"><Input name="cooldown_minutes" type="number" min="0" max="1440" required defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.cooldown_minutes : 30} /></Field>
            </FormGrid>
            <Field label="补充说明"><Input name="description" maxLength={200} defaultValue={ruleModal.mode === "edit" ? ruleModal.rule.description : ""} /></Field>
            <InsetGroup><InsetRow label="触发时发送邮件通知"><Switch hideLabel label="发送邮件通知" checked={notifyEmail} onChange={setNotifyEmail} /></InsetRow></InsetGroup>
            <ErrorLine value={action.error} />
          </Form>
        )}
      </Overlay>

      <Overlay
        open={!!silenceEvent}
        title="配置告警静默"
        onClose={() => setSilenceEvent(undefined)}
        busy={action.busy}
        footer={<><Button variant="outline" onClick={() => setSilenceEvent(undefined)}>取消</Button><Button type="submit" form={silenceFormID} busy={action.busy}>确认静默</Button></>}
      >
        {silenceEvent && (
          <Form
            id={silenceFormID}
            busy={action.busy}
            onSubmit={() => {
              const mins = Math.max(1, Number(silenceMinutes) || 60);
              const until = new Date(Date.now() + mins * 60_000).toISOString();
              void action.run(async () => {
                await api(withSiteKey("/admin/ops/alert-silences", siteKey), empty, "POST", {
                  rule_id: silenceEvent.rule_id,
                  platform: silencePlatform,
                  until,
                  reason: silenceReason.trim() || `控制台静默 ${mins} 分钟`,
                });
                setSilenceEvent(undefined);
                onChanged();
              });
            }}
          >
            <InsetGroup>
              <InsetRow label="目标规则" hint={silenceEvent.title || `规则 ${silenceEvent.rule_id}`} />
            </InsetGroup>
            <Field label="快捷时长">
              <QuickPills
                label="静默时长预设"
                options={silencePresets}
                value={silencePresets.some(p => p.value === silenceMinutes) ? silenceMinutes : ""}
                onChange={setSilenceMinutes}
              />
            </Field>
            <FormGrid>
              <Field label="自定义时长（分钟）">
                <Input type="number" min="1" max="43200" required value={silenceMinutes} onChange={e => setSilenceMinutes(e.target.value)} />
              </Field>
            </FormGrid>
            <Field label="限定平台（可选）">
              <PlatformSelect variant="cards" value={silencePlatform} onChange={setSilencePlatform} />
            </Field>
            <Field label="静默原因">
              <Input maxLength={200} value={silenceReason} onChange={e => setSilenceReason(e.target.value)} placeholder="例如：上游维护期间临时静默" />
            </Field>
            <ErrorLine value={action.error} />
          </Form>
        )}
      </Overlay>

      <ConfirmDialog
        open={!!deletingRule}
        title="删除告警规则"
        description={`确定删除规则「${deletingRule?.name ?? ""}」吗？`}
        confirm="删除"
        busy={removal.busy}
        error={removal.error}
        onClose={() => setDeletingRule(undefined)}
        onConfirm={() => {
          if (!deletingRule?.id) return;
          void removal.run(async () => {
            await api(withSiteKey(`/admin/ops/alert-rules/${deletingRule.id}`, siteKey), empty, "DELETE");
            setDeletingRule(undefined);
            onChanged();
          });
        }}
      />
    </Stack>
  );
}
