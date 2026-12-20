import type {MutableRefObject} from "react";
import {Button, DataTable, EmptyState, Panel, Status, type Column, type DirtyTracker} from "@/ui";
import {durationText} from "@/lib/format";
import type {FleetAccountDetail, FleetAccountHealthTest} from "@/schemas/fleet-supply";

export function AccountProbeTab({
  detail,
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
  const columns: Column<FleetAccountHealthTest>[] = [
    {
      id: "checked_at",
      title: "时间",
      width: "time",
      render: row => <span className="code-mono">{row.checked_at}</span>,
    },
    {
      id: "status",
      title: "结果",
      width: "status",
      render: row => (
        <Status
          value={row.status === "bad" ? "error" : row.status}
          label={row.status === "ok" ? "通过" : row.status === "warn" ? "预警" : row.status || "未知"}
        />
      ),
    },
    {
      id: "latency_ms",
      title: "延迟",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{durationText(row.latency_ms)}</span>,
    },
  ];

  return (
    <div className="stack">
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
          rows={detail.health_tests}
          rowID={row => `${row.checked_at}-${row.status}`}
          label="最近测活记录"
          empty={<EmptyState title="暂无测活记录" description="点击「立即测活」从站点 Gate 出口发起一次探测。" />}
        />
      </Panel>
    </div>
  );
}
