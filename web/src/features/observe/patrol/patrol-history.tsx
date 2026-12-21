import {useMemo, useState} from "react";
import type {z} from "zod";
import {compactTokens, date, entityLabel} from "@/lib/format";
import type {patrolAccountBreakdownSchema, patrolBarSchema} from "@/schemas";
import {
  Badge, Button, CopyButton, DataTable, EllipsisText, InlineStack, Pagination, Stack, type Column,
} from "@/ui";

type PatrolBar = z.infer<typeof patrolBarSchema>;
type AccountBreakdown = z.infer<typeof patrolAccountBreakdownSchema>;

const PAGE_SIZE = 15;

export function patrolVerdictBadge(verdict: string) {
  switch (verdict) {
    case "ok":
      return <Badge variant="soft" tone="ok">不降智</Badge>;
    case "degraded":
      return <Badge variant="soft" tone="bad">降智需关注</Badge>;
    case "failed":
      return <Badge variant="soft" tone="warn">检测失败</Badge>;
    case "skipped_idle":
      return <Badge variant="soft" tone="neutral">低峰免检</Badge>;
    default:
      return <Badge variant="soft" tone="neutral">待检测</Badge>;
  }
}

export function PatrolAccountBreakdownStrip({items}: {items: readonly AccountBreakdown[]}) {
  if (!items.length) return null;
  return (
    <div className="patrol-legend-bar">
      <div className="patrol-legend-items">
        <span className="text-fine muted">分上游站点降智统计：</span>
        {items.map(item => {
          const tone = item.degraded_runs > 0 ? "bad" : item.failed_runs > 0 ? "warn" : "ok";
          const rateText = item.healthy_rate != null ? `${item.healthy_rate.toFixed(0)}%` : "—";
          return (
            <Badge key={item.account_id} variant="soft" tone={tone}>
              <span>{entityLabel(item.account_name)}</span>
              <span className="weir-digits">
                {rateText} · 正常 {item.ok_runs} / 降智 {item.degraded_runs}
                {item.failed_runs > 0 ? ` / 失败 ${item.failed_runs}` : ""}
              </span>
            </Badge>
          );
        })}
      </div>
    </div>
  );
}

export function PatrolHistorySection({
  bars,
  onOpenDetail,
}: {
  bars: readonly PatrolBar[];
  onOpenDetail: (runID: number) => void;
}) {
  const [page, setPage] = useState(1);
  const [expandedRunID, setExpandedRunID] = useState<number>();

  const rows = useMemo(() => [...bars].reverse(), [bars]);
  const totalPages = Math.max(1, Math.ceil(rows.length / PAGE_SIZE));
  const safePage = Math.min(page, totalPages);
  const pageRows = useMemo(
    () => rows.slice((safePage - 1) * PAGE_SIZE, safePage * PAGE_SIZE),
    [rows, safePage],
  );
  const expanded = useMemo(
    () => rows.find(item => item.id === expandedRunID),
    [expandedRunID, rows],
  );

  const showRoutedAccount = true;

  const columns = useMemo<Column<PatrolBar>[]>(() => {
    const cols: Column<PatrolBar>[] = [
      {
        id: "time",
        title: "时间",
        width: "time",
        render: item => <span className="code-mono whitespace-nowrap weir-digits">{date(item.created_at)}</span>,
      },
    ];
    if (showRoutedAccount) {
      cols.push({
        id: "account",
        title: "命中上游站点",
        width: "primary",
        render: item => (
          <span className="text-fine">
            {item.routed_account_id ? entityLabel(item.routed_account_name) : (item.routed_account_name || "—")}
          </span>
        ),
      });
    }
    cols.push(
      {
        id: "verdict",
        title: "判定",
        width: "status",
        align: "center",
        render: item => patrolVerdictBadge(item.verdict),
      },
      {
        id: "duration",
        title: "耗时",
        width: "number",
        align: "number",
        render: item => (
          <span className="weir-digits">{item.duration_ms > 0 ? `${(item.duration_ms / 1000).toFixed(1)}s` : "—"}</span>
        ),
      },
      {
        id: "tokens",
        title: "Token",
        width: "number",
        align: "number",
        render: item => (
          <span className="weir-digits">{item.tokens > 0 ? compactTokens(item.tokens) : "—"}</span>
        ),
      },
      {
        id: "summary",
        title: "摘要",
        width: "text",
        grow: true,
        render: item => item.summary ? <EllipsisText text={item.summary} /> : <span className="muted">—</span>,
      },
      {
        id: "detail",
        title: "操作",
        width: "action",
        align: "end",
        render: item => (
          <Button
            size="xs"
            variant="ghost"
            onClick={e => {
              e.stopPropagation();
              onOpenDetail(item.id);
            }}
          >
            完整指标
          </Button>
        ),
      },
    );
    return cols;
  }, [onOpenDetail, showRoutedAccount]);

  return (
    <div className="patrol-history-panel">
      <DataTable
        label="巡检历史回答"
        rows={pageRows}
        rowID={item => item.id}
        activeRowID={expandedRunID}
        onRowClick={item => setExpandedRunID(prev => (prev === item.id ? undefined : item.id))}
        columns={columns}
      />

      {expanded && (
        <div className="patrol-history-item">
          <div className="patrol-history-head">
            <InlineStack wrap density="compact">
              {patrolVerdictBadge(expanded.verdict)}
              <span className="code-mono text-fine weir-digits">{date(expanded.created_at)}</span>
              {showRoutedAccount && expanded.routed_account_name && (
                <Badge variant="tag">{expanded.routed_account_name}</Badge>
              )}
              {expanded.model && <span className="text-fine code-mono">{expanded.model}</span>}
            </InlineStack>
            <InlineStack density="compact">
              {expanded.reply_excerpt && <CopyButton value={expanded.reply_excerpt} label="复制完整回答" size="icon-xs" />}
              <Button size="xs" variant="ghost" onClick={() => onOpenDetail(expanded.id)}>完整指标</Button>
              <Button size="xs" variant="ghost" onClick={() => setExpandedRunID(undefined)}>收起</Button>
            </InlineStack>
          </div>
          {expanded.summary && <div className="text-fine muted">{expanded.summary}</div>}
          {expanded.reply_excerpt ? (
            <pre className="patrol-reply-box">{expanded.reply_excerpt}</pre>
          ) : (
            <Stack><span className="text-fine muted">本次巡检未记录模型原文回答。</span></Stack>
          )}
        </div>
      )}

      {totalPages > 1 && (
        <Pagination
          number={safePage}
          more={safePage < totalPages}
          pages={totalPages}
          onChange={setPage}
          label="历史回答翻页"
        />
      )}
    </div>
  );
}
