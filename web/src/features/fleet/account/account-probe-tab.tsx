import type {MutableRefObject} from "react";
import {Button, DataTable, EmptyState, FormGrid, FormSection, InsetGroup, InsetRow, Panel, Select, Status, type Column, type DirtyTracker} from "@/ui";
import {durationText} from "@/lib/format";
import type {FleetAccountDetail, FleetAccountProbeRecord} from "@/schemas/fleet-supply";
import {formatCount, formatPct} from "../supply/supply-helpers";
import {DirtyField} from "./command-status";

const DEFAULT_CYCLES = ["每 5 分钟", "每 10 分钟", "每 30 分钟", "只在有流量时"];

export function AccountProbeTab({
  detail,
  tracker,
  draftRef,
  canWrite,
  busy,
  onRunProbe,
}: {
  detail: FleetAccountDetail;
  tracker: DirtyTracker;
  draftRef: MutableRefObject<Record<string, string | boolean>>;
  canWrite: boolean;
  busy: boolean;
  onRunProbe: () => void;
}) {
  const probe = detail.probe;
  const origModel = probe.model ?? "";
  const origInterval = probe.interval ?? DEFAULT_CYCLES[1];
  const modelOptions = [...new Set([origModel, ...probe.model_options].filter(Boolean))];
  const intervalOptions = [...new Set([origInterval, ...(probe.interval_options.length ? probe.interval_options : DEFAULT_CYCLES)])];

  const columns: Column<FleetAccountProbeRecord>[] = [
    {
      id: "time",
      title: "时间",
      render: row => <span className="code-mono">{row.time}</span>,
    },
    {
      id: "status",
      title: "结果",
      render: row => (
        <Status
          value={row.status === "bad" ? "error" : row.status}
          label={row.status_text || (row.status === "ok" ? "通过" : row.status === "warn" ? "预警" : "失败")}
        />
      ),
    },
    {
      id: "ttft",
      title: "首字延迟",
      align: "number",
      render: row => <span className="weir-digits">{durationText(row.ttft_ms)}</span>,
    },
    {
      id: "total",
      title: "总耗时",
      align: "number",
      render: row => <span className="weir-digits">{durationText(row.total_ms)}</span>,
    },
    {
      id: "exit",
      title: "出口",
      grow: true,
      render: row => <span className="muted">{row.exit_label || detail.site_region || "Gate 出口"}</span>,
    },
  ];

  return (
    <div className="stack">
      <FormSection title="测活" description="定期发一次真实请求确认上游可用。">
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="probe_model" label="测活模型">
            <Select
              name="probe_model"
              defaultValue={origModel}
              disabled={!canWrite || busy || modelOptions.length === 0}
              onChange={e => {
                draftRef.current.probe_model = e.target.value;
                tracker.set("probe_model", e.target.value, origModel);
              }}
            >
              {modelOptions.length === 0 ? (
                <option value="">未知</option>
              ) : modelOptions.map(model => (
                <option key={model} value={model}>{model}</option>
              ))}
            </Select>
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="probe_interval" label="周期">
            <Select
              name="probe_interval"
              defaultValue={origInterval}
              disabled={!canWrite || busy}
              onChange={e => {
                draftRef.current.probe_interval = e.target.value;
                tracker.set("probe_interval", e.target.value, origInterval);
              }}
            >
              {intervalOptions.map(opt => (
                <option key={opt} value={opt}>{opt}</option>
              ))}
            </Select>
          </DirtyField>
        </FormGrid>
      </FormSection>

      <Panel
        title="最近测活"
        padded={false}
        actions={
          canWrite ? (
            <Button size="sm" disabled={busy} onClick={onRunProbe}>
              立即测活
            </Button>
          ) : undefined
        }
      >
        <DataTable
          columns={columns}
          rows={probe.recent}
          rowID={row => row.id ?? `${row.time}-${row.status_text}`}
          label="最近测活记录"
          empty={<EmptyState title="暂无测活记录" description="点击「立即测活」从站点 Gate 出口发起一次探测。" />}
        />
      </Panel>

      <InsetGroup title="降智巡检">
        {probe.patrol_plans.length === 0 ? (
          <InsetRow label="没有巡检计划覆盖这个账号" hint="可在观察模块中创建巡检计划并关联此账号。" />
        ) : (
          probe.patrol_plans.map(plan => (
            <InsetRow
              key={plan.name}
              label={`被巡检计划「${plan.name}」覆盖`}
              hint={plan.sample_count !== null ? `最近 ${formatCount(plan.sample_count)} 次采样` : undefined}
            >
              <span className="weir-digits">
                不降智 {plan.ok_rate_pct === null ? "未知" : formatPct(plan.ok_rate_pct, 1)}
              </span>
            </InsetRow>
          ))
        )}
      </InsetGroup>
    </div>
  );
}
