import {useMemo, useState} from "react";
import type {FleetSiteItem} from "@/schemas/fleet-sites";
import type {FleetJobDetail, FleetJobPlanResponse} from "@/schemas/fleet-jobs";
import {
  Badge, Button, ChoiceCards, DataTable, EmptyState, Feedback,
  Segmented, StatusDot, type Column,
} from "@/ui";
import {formatDiffValue, formatDurationMs, siteHealthMeta} from "../shared";
import {JOB_ITEM_STATUS_META, JOB_OPERATIONS} from "./job-constants";

type SiteSelectionFilter = "suggested" | "all" | "attention";

export function OperationStep({
  operation,
  canBatch,
  onChange,
  onNext,
}: {
  operation: string;
  canBatch: boolean;
  onChange: (next: string) => void;
  onNext: () => void;
}) {
  const options = useMemo(
    () => JOB_OPERATIONS.map(item => (canBatch ? item : {...item, disabled: true})),
    [canBatch],
  );

  return (
    <div className="fleet-wizard-panel">
      <ChoiceCards
        label="选择批量操作"
        columns={3}
        value={operation}
        options={options}
        onChange={next => {
          if (canBatch) onChange(next);
        }}
      />
      <div className="fleet-wizard-foot">
        {!canBatch && <Badge variant="soft" tone="neutral">只读账号无法发起批量任务</Badge>}
        <Button disabled={!canBatch} onClick={() => { if (canBatch) onNext(); }}>下一步：选择站点</Button>
      </div>
    </div>
  );
}

export function SitesStep({
  sites,
  selectedIds,
  loading,
  planning,
  canPlan,
  canSelectSite,
  onChangeSelected,
  onBack,
  onPlan,
}: {
  sites: readonly FleetSiteItem[];
  selectedIds: readonly string[];
  loading: boolean;
  planning: boolean;
  canPlan: boolean;
  canSelectSite: (siteKey: string) => boolean;
  onChangeSelected: (ids: string[]) => void;
  onBack: () => void;
  onPlan: () => void;
}) {
  const [mode, setMode] = useState<SiteSelectionFilter>("suggested");

  const visibleSites = useMemo(() => {
    if (mode === "all") return sites;
    if (mode === "attention") return sites.filter(s => s.health !== "ok");
    const suggested = sites.filter(s => s.drift_count > 0 || s.health !== "ok" || s.upgrade_available === true);
    return suggested.length ? suggested : sites;
  }, [mode, sites]);
  const canSelectRow = (row: FleetSiteItem) => canSelectSite(row.site_key);
  const canSelectAny = visibleSites.some(canSelectRow);

  const columns = useMemo<Column<FleetSiteItem>[]>(() => [
    {
      id: "site",
      title: "站点",
      width: "primary",
      grow: true,
      render: row => (
        <div className="fleet-cell-stack">
          <span className="fleet-cell-name">{row.name}</span>
          <span className="fleet-cell-sub">{row.domain || "—"}</span>
        </div>
      ),
    },
    {
      id: "health",
      title: "状态",
      width: "status",
      render: row => {
        const meta = siteHealthMeta(row.health);
        return (
          <span className="fleet-status-cell">
            <StatusDot tone={meta.dot} />
            <span>{meta.label}</span>
          </span>
        );
      },
    },
    {
      id: "version",
      title: "版本",
      width: "short",
      render: row => <span className="code-mono">{row.version || "未知"}</span>,
    },
    {
      id: "drift",
      title: "配置偏差",
      width: "status",
      render: row => (
        row.drift_count > 0
          ? <Badge variant="soft" tone="warn">{row.drift_count} 项偏差</Badge>
          : <span className="muted">无明显偏差</span>
      ),
    },
  ], []);

  return (
    <div className="fleet-wizard-panel">
      <div className="fleet-inline-actions">
        <Segmented
          label="站点范围筛选"
          value={mode}
          options={[
            ["suggested", "建议范围"],
            ["all", "全部站点"],
            ["attention", "需关注"],
          ]}
          onChange={setMode}
        />
        <span className="muted weir-digits">
          已选 {selectedIds.length} 个站点 · Gate 离线的站点将在恢复后自动补执行
        </span>
      </div>

      <div className="fleet-card fleet-card-flush">
        <DataTable
          label="选择目标站点"
          columns={columns}
          rows={visibleSites}
          rowID={row => row.site_key}
          stale={loading}
          selection={canSelectAny ? {
            selected: selectedIds,
            onChange: onChangeSelected,
            canSelectRow,
          } : undefined}
          empty={<EmptyState title="当前筛选没有站点" description="请切换为「全部站点」查看所有已纳管站点。" />}
        />
      </div>

      <div className="fleet-wizard-foot">
        <Button variant="outline" onClick={onBack}>上一步</Button>
        {selectedIds.length > 0 && !canPlan && (
          <Badge variant="soft" tone="neutral">所选包含无批量执行权限的站点</Badge>
        )}
        <Button busy={planning} disabled={!selectedIds.length || !canPlan} onClick={onPlan}>
          下一步：预览差异
        </Button>
      </div>
    </div>
  );
}

export function PreviewStep({
  plan,
  canExecute,
  stepUpEnabled,
  onBack,
  onExecute,
}: {
  plan: FleetJobPlanResponse;
  canExecute: boolean;
  stepUpEnabled: boolean;
  onBack: () => void;
  onExecute: () => void;
}) {
  const actionableCount = plan.items.filter(item => !item.skip_reason && item.changes.length > 0).length;

  return (
    <div className="fleet-wizard-panel">
      {!plan.items.length ? (
        <EmptyState title="计划中没有可预览的站点" description="请返回上一步重新选择站点。" />
      ) : (
        <div className="fleet-diff-grid">
          {plan.items.map(item => (
            <div key={item.site_key} className="fleet-card fleet-card-pad">
              <div className="fleet-sec-head">
                <strong>{item.site_name}</strong>
                <span className="fleet-spacer" />
                {item.skip_reason ? (
                  <Badge variant="soft" tone="neutral">跳过</Badge>
                ) : (
                  <Badge variant="soft" tone="warn">{item.changes.length} 项变更</Badge>
                )}
              </div>
              {item.skip_reason ? (
                <p className="muted">{item.skip_reason}</p>
              ) : !item.changes.length ? (
                <p className="muted">无需要变更的字段。</p>
              ) : (
                <div className="fleet-diff">
                  {item.changes.map((chg, idx) => (
                    <div key={`${chg.field}-${idx}`} className="fleet-diff-entry">
                      <div className="fleet-diff-field">{chg.field}</div>
                      <div className="fleet-diff-del">- {formatDiffValue(chg.from)}</div>
                      <div className="fleet-diff-add">+ {formatDiffValue(chg.to)}</div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          ))}
        </div>
      )}

      <Feedback>
        共预览 {plan.items.length} 个站点，其中 {actionableCount} 个存在待执行变更。
        {stepUpEnabled ? "执行前需要完成两步验证动态码校验。" : "确认后将提交各站 Gate 分批执行。"}
      </Feedback>

      <div className="fleet-wizard-foot">
        <Button variant="outline" onClick={onBack}>上一步</Button>
        {canExecute ? (
          <Button disabled={actionableCount === 0} onClick={onExecute}>
            {stepUpEnabled ? "验证并执行" : "确认并执行"}
          </Button>
        ) : (
          <Badge variant="soft" tone="neutral">无批量执行权限</Badge>
        )}
      </div>
    </div>
  );
}

export function ExecuteStep({
  detail,
  loading,
  retryingSiteId,
  canRetrySite,
  onRetry,
  onNewJob,
}: {
  detail?: FleetJobDetail;
  loading: boolean;
  retryingSiteId?: string;
  canRetrySite: (siteKey: string) => boolean;
  onRetry: (siteId: string) => void;
  onNewJob: () => void;
}) {
  const columns = useMemo<Column<FleetJobDetail["items"][number]>[]>(() => [
    {
      id: "site",
      title: "站点",
      width: "primary",
      grow: true,
      render: row => <span className="fleet-cell-name">{row.site_name}</span>,
    },
    {
      id: "status",
      title: "结果",
      width: "status",
      render: row => {
        const meta = JOB_ITEM_STATUS_META[row.status] ?? {label: row.status, tone: "neutral" as const};
        return (
          <span className="fleet-status-cell">
            <Badge variant="soft" tone={meta.tone}>{meta.label}</Badge>
            {row.error && <span className="fleet-cell-sub fleet-tone-bad">{row.error}</span>}
          </span>
        );
      },
    },
    {
      id: "duration",
      title: "耗时",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits muted">{formatDurationMs(row.duration_ms)}</span>,
    },
    {
      id: "action",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        row.status === "failed" && canRetrySite(row.site_key) ? (
          <Button
            size="sm"
            variant="outline"
            busy={retryingSiteId === row.site_key}
            onClick={() => onRetry(row.site_key)}
          >
            重试
          </Button>
        ) : null
      ),
    },
  ], [canRetrySite, onRetry, retryingSiteId]);

  return (
    <div className="fleet-wizard-panel">
      <div className="fleet-card fleet-card-flush">
        <DataTable
          label="批量任务执行明细"
          columns={columns}
          rows={detail?.items ?? []}
          rowID={row => row.site_key}
          stale={loading}
          empty={<EmptyState title={loading ? "正在读取任务执行状态…" : "暂无执行明细"} />}
        />
      </div>
      <div className="fleet-wizard-foot">
        <Button variant="outline" onClick={onNewJob}>新建任务</Button>
      </div>
    </div>
  );
}
