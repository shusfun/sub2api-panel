import {Button, DataTable, EmptyState, RowActions, Status, Toolbar, type Column} from "@/ui";
import {date} from "@/lib/format";
import type {FleetAccountDetail, FleetAccountModelItem} from "@/schemas/fleet-supply";

export function AccountModelsTab({
  detail,
  canWrite,
  busy,
  onSyncModels,
}: {
  detail: FleetAccountDetail;
  canWrite: boolean;
  busy: boolean;
  onSyncModels: (payload?: {mode?: "compare" | "sync" | "remove" | "allow"; model?: string}) => void;
}) {
  const columns: Column<FleetAccountModelItem>[] = [
    {
      id: "request_model",
      title: "用户请求的模型",
      grow: true,
      render: row => <span className="code-mono">{row.request_model}</span>,
    },
    {
      id: "upstream_model",
      title: "转发到上游的模型",
      render: row => row.upstream_model
        ? <span className="code-mono">{row.upstream_model}</span>
        : <span className="muted">—</span>,
    },
    {
      id: "status",
      title: "上游状态",
      render: row => {
        if (row.status === "ok") return <Status value="ok" label="上游在供" />;
        if (row.status === "gone") return <Status value="error" label="上游已下线 · 用户会遇到 404" />;
        return <Status value="warn" label="上游新上线 · 本地未放行" />;
      },
    },
    ...(canWrite ? [{
      id: "actions",
      title: "操作",
      align: "end" as const,
      render: (row: FleetAccountModelItem) => (
        <RowActions>
          {row.status === "gone" ? (
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => onSyncModels({mode: "remove", model: row.request_model})}
            >
              移除映射
            </Button>
          ) : row.status === "new" ? (
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => onSyncModels({mode: "allow", model: row.request_model})}
            >
              放行
            </Button>
          ) : (
            <span className="muted">—</span>
          )}
        </RowActions>
      ),
    }] : []),
  ];

  return (
    <div className="stack">
      <Toolbar>
        <span className="muted">
          对比上游 /v1/models 与本地映射 · 上次比对 {detail.models.last_compared_at ? date(detail.models.last_compared_at) : "未知"}
        </span>
        <div className="flex-1" />
        <Button size="sm" variant="outline" disabled={!canWrite || busy} onClick={() => onSyncModels({mode: "compare"})}>
          重新比对
        </Button>
        <Button size="sm" disabled={!canWrite || busy} onClick={() => onSyncModels({mode: "sync"})}>
          按上游同步映射
        </Button>
      </Toolbar>

      <div className="obs-panel obs-panel-flush">
        <DataTable
          columns={columns}
          rows={detail.models.items}
          rowID={row => `${row.request_model}:${row.upstream_model ?? "none"}`}
          label="模型映射比对"
          pinActions={canWrite}
          empty={<EmptyState title="暂无模型映射记录" description="点击「重新比对」由站点 Gate 读取上游模型清单。" />}
        />
      </div>
    </div>
  );
}
