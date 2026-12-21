import {useEffect, useMemo, useState} from "react";
import {api} from "@/lib/http";
import {formatRateMicros, moneyMicros} from "@/lib/money";
import {invalidateResourceCache, useAction, useResource} from "@/lib/requests";
import {type CenterSessionInfo} from "@/schemas";
import {canActionAt} from "@/app/page-permissions";
import {
  fleetSiteDetailSchema, fleetSiteItemSchema,
  type FleetSiteDetail,
} from "@/schemas/fleet-sites";
import {fleetJobExecuteResponseSchema, fleetJobPlanResponseSchema} from "@/schemas/fleet-jobs";
import {fleetReleasesResponseSchema} from "@/schemas/fleet-upgrade";
import {buildScopedHref, navigatePath} from "@/app/route";
import {
  Badge, Button, EmptyState, ErrorLine, Feedback, Field, Form, FormGrid,
  Input, InsetGroup, InsetRow, MeterBar, Overlay, SaveBar, Status, StatusDot,
  StepUpDialog, Tabs, TagInput, toast, type TabItem,
} from "@/ui";
import {describeMissingCapabilities} from "../gate-capabilities";
import {formatCount, formatPct, formatTimeAgo, siteHealthMeta, siteIssueLabel} from "../shared";
import {compareVersions} from "../version";

type DetailTab = "overview" | "config" | "gate" | "upstreams";

function parseTab(raw: string | null): DetailTab {
  if (raw === "config" || raw === "gate" || raw === "upstreams") return raw;
  return "overview";
}

function SiteOverviewTab({
  detail,
  canWrite,
  canUpgrade,
  onSaved,
  onUpgrade,
}: {
  detail: FleetSiteDetail;
  canWrite: boolean;
  canUpgrade: boolean;
  onSaved: () => void;
  onUpgrade: () => void;
}) {
  const action = useAction();
  const [name, setName] = useState(detail.name);
  const [region, setRegion] = useState(detail.region);
  const [tags, setTags] = useState<string[]>(detail.tags);
  const releasesRes = useResource(
    () => api("/fleet/upgrades/releases", fleetReleasesResponseSchema),
    "fleet-upgrades-releases",
    detail.supported,
  );
  const releasesData = releasesRes?.value;
  const remoteUnavailable = releasesData?.remote_status === "unavailable";
  const remoteLatest = releasesData?.remote_status === "ok" && releasesData.latest ? releasesData.latest : null;
  const versionCmp = remoteLatest ? compareVersions(detail.version, remoteLatest) : null;
  const isUpgradable = detail.supported && !remoteUnavailable && (versionCmp !== null ? versionCmp < 0 : detail.upgrade_available === true);
  const isConfirmedLatest = detail.supported && !remoteUnavailable && (versionCmp !== null ? versionCmp >= 0 : detail.upgrade_available === false);

  useEffect(() => {
    setName(detail.name);
    setRegion(detail.region);
    setTags(detail.tags);
  }, [detail.site_key, detail.name, detail.region, detail.tags]);

  const tagsChanged = tags.length !== detail.tags.length || tags.some((t, i) => t !== detail.tags[i]);
  const dirtyCount = (name !== detail.name ? 1 : 0) + (region !== detail.region ? 1 : 0) + (tagsChanged ? 1 : 0);

  const reset = () => {
    setName(detail.name);
    setRegion(detail.region);
    setTags(detail.tags);
    action.clearError();
  };

  const save = () => void action.run(async () => {
    await api(`/fleet/sites/${encodeURIComponent(detail.site_key)}`, fleetSiteItemSchema, "PATCH", {
      name: name.trim(),
      region: region.trim(),
      tags,
    });
    invalidateResourceCache("fleet-sites");
    invalidateResourceCache(`fleet-site:${detail.site_key}`);
    toast("已更新站点信息");
    onSaved();
  });

  const meta = siteHealthMeta(detail.health);
  const issue = siteIssueLabel(detail.health, detail.issue);

  return (
    <div className="fleet-drawer-stack">
      <div className="fleet-status-line">
        <StatusDot tone={meta.dot} />
        <strong>{meta.label}</strong>
        {issue && <span className="muted">· {issue}</span>}
      </div>

      <div className="fleet-kv-grid weir-digits">
        <div className="fleet-kv-cell">
          <span className="fleet-kv-k">7 天毛利</span>
          <strong className={detail.profit_7d_micros < 0 ? "fleet-tone-bad" : "fleet-tone-ok"}>
            {moneyMicros(detail.profit_7d_micros)}
          </strong>
        </div>
        <div className="fleet-kv-cell">
          <span className="fleet-kv-k">7 天收入</span>
          <strong>{moneyMicros(detail.revenue_7d_micros)}</strong>
        </div>
        <div className="fleet-kv-cell">
          <span className="fleet-kv-k">7 天请求</span>
          <strong>{formatCount(detail.requests_7d)}</strong>
        </div>
        <div className="fleet-kv-cell">
          <span className="fleet-kv-k">错误率</span>
          <strong className={detail.error_rate_pct !== null && detail.error_rate_pct > 3 ? "fleet-tone-bad" : undefined}>
            {formatPct(detail.error_rate_pct)}
          </strong>
        </div>
      </div>

      <InsetGroup title="版本">
        <InsetRow label="Sub2API 版本" hint={!detail.supported ? "不在 Gate 读库支持范围内" : detail.version_source === "migrations_inferred" ? "来自迁移前缀回退推断，非公开设置权威值" : undefined}>
          <div className="fleet-inline-actions">
            <span className="code-mono">{detail.version || "未知"}</span>
            {detail.version_source === "migrations_inferred" && <Badge variant="soft" tone="warn">推断</Badge>}
            {!detail.supported ? (
              <Badge variant="soft" tone="bad">不支持</Badge>
            ) : isUpgradable ? (
              <>
                <Badge variant="soft" tone="info">可升级</Badge>
                {canUpgrade && (
                  <Button size="sm" variant="outline" onClick={onUpgrade}>单独升级</Button>
                )}
              </>
            ) : isConfirmedLatest ? (
              <span className="muted">已是最新</span>
            ) : releasesRes?.loading && !releasesData ? (
              <span className="muted">检查更新中…</span>
            ) : (
              <span className="muted">最新版本未知</span>
            )}
          </div>
        </InsetRow>
      </InsetGroup>

      <InsetGroup title="站点信息">
        <Form busy={action.busy} errors={action.fieldErrors} onSubmit={save}>
          <FormGrid>
            <Field label="站点名称" name="name">
              <Input value={name} disabled={!canWrite} onChange={e => setName(e.target.value)} required />
            </Field>
            <Field label="地域" name="region">
              <Input value={region} disabled={!canWrite} onChange={e => setRegion(e.target.value)} />
            </Field>
            <Field label="站点组标签" name="tags">
              <TagInput value={tags} disabled={!canWrite} onChange={setTags} placeholder="输入标签后回车" />
            </Field>
          </FormGrid>
          <ErrorLine value={action.error} />
          {canWrite && (
            <SaveBar
              dirty={dirtyCount > 0}
              dirtyCount={dirtyCount}
              busy={action.busy}
              onReset={reset}
            />
          )}
        </Form>
      </InsetGroup>
    </div>
  );
}

function SiteConfigTab({
  detail,
  canBatch,
  onGoJobs,
}: {
  detail: FleetSiteDetail;
  canBatch: boolean;
  onGoJobs: () => void;
}) {
  const action = useAction();
  const [stepUpOpen, setStepUpOpen] = useState(false);

  const restoreFromTemplate = ({totp}: {totp: string}) => void action.run(async () => {
    const plan = await api("/fleet/jobs/plan", fleetJobPlanResponseSchema, "POST", {
      operation: "apply_template",
      params: {source: "site_drift_restore"},
      sites: [detail.site_key],
    });
    await api(`/fleet/jobs/${encodeURIComponent(plan.plan_id)}/execute`, fleetJobExecuteResponseSchema, "POST", {totp});
    setStepUpOpen(false);
    toast("已下发恢复模板指令");
  });

  if (!detail.drift.length) {
    return (
      <EmptyState
        title="与模板一致"
        description="Gate 最近一次巡检未发现本站配置与标准模板存在偏差。"
      />
    );
  }

  return (
    <div className="fleet-drawer-stack">
      <div className="fleet-diff">
        <div className="muted"># 发现 {detail.drift.length} 项配置偏差</div>
        {detail.drift.map((item, idx) => (
          <div key={`${item.field}-${idx}`} className="fleet-diff-entry">
            <div className="fleet-diff-field">{item.field}</div>
            <div className="fleet-diff-del">- 模板：{item.template_value}</div>
            <div className="fleet-diff-add">+ 实际：{item.actual_value}</div>
          </div>
        ))}
      </div>

      {canBatch && (
        <div className="fleet-inline-actions">
          <Button size="sm" onClick={() => setStepUpOpen(true)}>恢复为模板</Button>
          <Button size="sm" variant="outline" onClick={onGoJobs}>前往批量任务调整</Button>
        </div>
      )}

      <Feedback>「以此更新模板」请在系统模板页确认后全量发布，避免单站偏差覆盖其他站点。</Feedback>

      <StepUpDialog
        open={stepUpOpen}
        title="恢复为模板"
        description={`将由 ${detail.name} 的 Gate 恢复 ${detail.drift.length} 项偏差配置。`}
        actionLabel="下发"
        busy={action.busy}
        error={action.error}
        fieldErrors={action.fieldErrors}
        onClose={() => { setStepUpOpen(false); action.clearError(); }}
        onConfirm={restoreFromTemplate}
      />
    </div>
  );
}

function CollectorStatusValue({state, reason}: {state: FleetSiteDetail["gate"]["collector_state"]; reason: string}) {
  if (state === "active") return <Status value="ok" label="采集中" />;
  if (state === "unconfigured") {
    return (
      <span className="fleet-inline-actions">
        <Badge variant="soft" tone="warn">未配置读库</Badge>
        <span className="muted">{reason || "未配置官方只读数据库，用量、目录与支付汇总暂不上报"}</span>
      </span>
    );
  }
  if (state === "incompatible") {
    return (
      <span className="fleet-inline-actions">
        <Badge variant="soft" tone="bad">版本不兼容</Badge>
        <span className="muted">{reason || "当前站点版本不在支持范围内，已停止采集"}</span>
      </span>
    );
  }
  if (state === "error") {
    return (
      <span className="fleet-inline-actions">
        <Badge variant="soft" tone="bad">采集异常</Badge>
        <span className="muted">{reason || "读库连接或状态异常，已停止采集"}</span>
      </span>
    );
  }
  return <span className="muted">未知</span>;
}

function SiteGateTab({detail}: {detail: FleetSiteDetail}) {
  const missingLabels = describeMissingCapabilities(detail.gate.missing_capabilities);
  return (
    <InsetGroup title="Gate 与主机状态">
      <InsetRow label="连接状态">
        {detail.gate.online ? (
          <Status value="ok" label={`在线 · ${formatTimeAgo(detail.gate.last_seen)}`} />
        ) : (
          <Status value="failed" label={`离线 · 最后心跳 ${formatTimeAgo(detail.gate.last_seen)}`} />
        )}
      </InsetRow>
      <InsetRow label="Gate 版本">
        <span className="code-mono">{detail.gate.version || "未知"}</span>
      </InsetRow>
      <InsetRow label="读库采集">
        <CollectorStatusValue state={detail.gate.collector_state} reason={detail.gate.collector_reason} />
      </InsetRow>
      <InsetRow label="缺失能力">
        {missingLabels.length === 0 ? (
          <Status value="ok" label="全部可用" />
        ) : (
          <div className="fleet-drawer-stack">
            {missingLabels.map(label => (
              <Badge key={label} variant="soft" tone="warn">{label}</Badge>
            ))}
          </div>
        )}
      </InsetRow>
      <InsetRow label="只读库游标">
        <span className="weir-digits">
          {detail.gate.usage_cursor > 0
            ? `已同步至 ${detail.gate.usage_cursor.toLocaleString("en-US")} 条${detail.gate.db_cursor_at ? ` · ${formatTimeAgo(detail.gate.db_cursor_at)}` : ""}`
            : detail.gate.db_cursor_at
              ? formatTimeAgo(detail.gate.db_cursor_at)
              : "未知"}
        </span>
      </InsetRow>
      <InsetRow label="出口探测">
        <span>{detail.gate.exit_probe || "未知"}</span>
      </InsetRow>
      <InsetRow label="CPU 使用率">
        {detail.gate.host.cpu_pct === null ? <span className="muted">未知</span> : (
          <MeterBar value={detail.gate.host.cpu_pct} label={formatPct(detail.gate.host.cpu_pct, 0)} />
        )}
      </InsetRow>
      <InsetRow label="内存使用率">
        {detail.gate.host.mem_pct === null ? <span className="muted">未知</span> : (
          <MeterBar value={detail.gate.host.mem_pct} label={formatPct(detail.gate.host.mem_pct, 0)} />
        )}
      </InsetRow>
      <InsetRow label="磁盘使用率">
        {detail.gate.host.disk_pct === null ? <span className="muted">未知</span> : (
          <MeterBar value={detail.gate.host.disk_pct} label={formatPct(detail.gate.host.disk_pct, 0)} />
        )}
      </InsetRow>
    </InsetGroup>
  );
}

function SiteUpstreamsTab({
  detail,
  onManage,
}: {
  detail: FleetSiteDetail;
  onManage: () => void;
}) {
  return (
    <div className="fleet-drawer-stack">
      <div className="fleet-sec-head">
        <h3>本站上游账号</h3>
        <span className="fleet-spacer" />
        <Button variant="ghost" size="sm" onClick={onManage}>管理本站上游 →</Button>
      </div>
      {!detail.accounts_summary.length ? (
        <EmptyState title="暂无上游账号摘要" />
      ) : (
        <InsetGroup>
          {detail.accounts_summary.map(acc => {
            const mismatch = !acc.official && acc.upstream_rate_micros !== null && acc.upstream_rate_micros !== acc.rate_micros;
            return (
              <InsetRow
                key={acc.account_id}
                label={acc.name}
                hint={acc.official ? "官号" : undefined}
              >
                {mismatch ? (
                  <Badge variant="soft" tone="warn">
                    倍率 {formatRateMicros(acc.rate_micros)} · 上游 {formatRateMicros(acc.upstream_rate_micros)}
                  </Badge>
                ) : (
                  <span className="weir-digits muted">{formatRateMicros(acc.rate_micros)}</span>
                )}
              </InsetRow>
            );
          })}
        </InsetGroup>
      )}
    </div>
  );
}

export function SiteDetailDrawer({
  siteKey,
  session,
  params,
  onTabChange,
  onClose,
  onRefreshList,
}: {
  siteKey?: string;
  session: CenterSessionInfo;
  params: URLSearchParams;
  onTabChange: (tab: DetailTab) => void;
  onClose: () => void;
  onRefreshList: () => void;
}) {
  const [revision, setRevision] = useState(0);
  const tab = parseTab(params.get("tab"));
  const detailRes = useResource(
    () => api(`/fleet/sites/${encodeURIComponent(siteKey!)}`, fleetSiteDetailSchema),
    `fleet-site:${siteKey ?? ""}`,
    Boolean(siteKey),
    revision,
  );
  const detail = detailRes?.value;

  const canWrite = Boolean(siteKey) && canActionAt(session, "site.write", siteKey!);
  const canBatch = Boolean(siteKey) && canActionAt(session, "batch.execute", siteKey!);
  const canUpgrade = canActionAt(session, "upgrade.execute", "");

  const tabs = useMemo<TabItem<DetailTab>[]>(() => [
    {value: "overview", label: "概览"},
    {
      value: "config",
      label: "配置",
      badge: detail && detail.drift.length > 0 ? <Badge variant="soft" tone="warn">{detail.drift.length}</Badge> : undefined,
    },
    {value: "gate", label: "Gate"},
    {value: "upstreams", label: "本站上游"},
  ], [detail]);

  if (!siteKey) return null;

  return (
    <Overlay
      open
      drawer
      title={detail ? detail.name : "站点详情"}
      onClose={onClose}
    >
      {detailRes?.error && !detail ? (
        <ErrorLine value={detailRes.error} />
      ) : !detail ? (
        <Feedback>正在加载站点详情…</Feedback>
      ) : (
        <div className="fleet-drawer-stack">
          <div className="muted">
            {[detail.domain, detail.region, detail.deploy].filter(Boolean).join(" · ") || "—"}
          </div>
          <Tabs label="站点详情页签" value={tab} items={tabs} onChange={onTabChange} />
          {tab === "overview" && (
            <SiteOverviewTab
              detail={detail}
              canWrite={canWrite}
              canUpgrade={canUpgrade}
              onSaved={() => { setRevision(r => r + 1); onRefreshList(); }}
              onUpgrade={() => navigatePath(buildScopedHref("upgrade", params, {site: detail.site_key}))}
            />
          )}
          {tab === "config" && (
            <SiteConfigTab
              detail={detail}
              canBatch={canBatch}
              onGoJobs={() => navigatePath(buildScopedHref("jobs", params, {op: "apply_template", site: detail.site_key}))}
            />
          )}
          {tab === "gate" && <SiteGateTab detail={detail} />}
          {tab === "upstreams" && (
            <SiteUpstreamsTab
              detail={detail}
              onManage={() => navigatePath(`/supply?view=accounts&site=${encodeURIComponent(detail.site_key)}`)}
            />
          )}
        </div>
      )}
    </Overlay>
  );
}
