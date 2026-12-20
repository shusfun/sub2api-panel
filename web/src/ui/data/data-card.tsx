import type {ReactNode} from "react";
import {cn} from "cn";
import type {Column} from "./data-table";
import {EmptyState, Skeleton} from "../patterns/feedback";

export type DataCardTone = "neutral" | "ok" | "warn" | "bad" | "accent" | "muted";

export type DataCardStat = {
  label: ReactNode;
  value: ReactNode;
  tone?: DataCardTone;
};

export type DataCardExtras = {
  leading?: ReactNode;
  chart?: ReactNode;
  chartLabel?: ReactNode;
  chartSummary?: ReactNode;
  tags?: ReactNode;
  actions?: ReactNode;
  selected?: boolean;
  onClick?: () => void;
  ariaLabel?: string;
};

/** 方向 A 等高卡片网格容器。 */
export function DataCardGrid({
  children,
  empty,
  loading = false,
  skeletonCount = 4,
  className,
  ariaLabel = "卡片列表",
}: {
  children: ReactNode;
  empty?: ReactNode;
  loading?: boolean;
  skeletonCount?: number;
  className?: string;
  ariaLabel?: string;
}) {
  if (loading) {
    return (
      <div className={cn("weir-dcard-grid", className)} aria-label={ariaLabel} aria-busy="true">
        {Array.from({length: skeletonCount}, (_, idx) => (
          <DataCardSkeleton key={idx} />
        ))}
      </div>
    );
  }
  const hasChildren = Array.isArray(children) ? children.length > 0 : Boolean(children);
  if (!hasChildren) {
    return <>{empty ?? <EmptyState title="暂无记录" />}</>;
  }
  return (
    <div className={cn("weir-dcard-grid", className)} aria-label={ariaLabel}>
      {children}
    </div>
  );
}

/** 方向 A 卡片骨架占位，与真实 DataCard 等高对齐。 */
export function DataCardSkeleton() {
  return (
    <div className="obs-card-skeleton" aria-hidden>
      <div className="obs-card-skeleton-head">
        <div className="obs-card-skeleton-titles">
          <Skeleton className="obs-skeleton-line-md" />
          <Skeleton className="obs-skeleton-line-sm" />
        </div>
        <Skeleton className="obs-skeleton-metric-label" />
      </div>
      <Skeleton className="obs-skeleton-hero" />
      <Skeleton className="obs-skeleton-well-lg" />
      <div className="obs-card-skeleton-metrics">
        <Skeleton className="obs-skeleton-line-sm" />
        <Skeleton className="obs-skeleton-line-sm" />
        <Skeleton className="obs-skeleton-line-sm" />
      </div>
    </div>
  );
}

/** 方向 A 标准数据卡片：标题区、状态、主副指标、图表槽、三格指标、底部标签与操作；同组等高对齐。 */
export function DataCard({
  title,
  subtitle,
  status,
  leading,
  metricLabel,
  metricValue,
  metricTone = "neutral",
  secondaryLabel,
  secondaryValue,
  secondaryTone = "neutral",
  chart,
  chartLabel,
  chartSummary,
  stats,
  tags,
  actions,
  selected = false,
  onClick,
  ariaLabel,
  className,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  status?: ReactNode;
  leading?: ReactNode;
  metricLabel?: ReactNode;
  metricValue?: ReactNode;
  metricTone?: DataCardTone;
  secondaryLabel?: ReactNode;
  secondaryValue?: ReactNode;
  secondaryTone?: DataCardTone;
  chart?: ReactNode;
  chartLabel?: ReactNode;
  chartSummary?: ReactNode;
  stats?: readonly DataCardStat[];
  tags?: ReactNode;
  actions?: ReactNode;
  selected?: boolean;
  onClick?: () => void;
  ariaLabel?: string;
  className?: string;
}) {
  const hasMain = metricValue !== undefined || secondaryValue !== undefined;
  const hasFooter = tags !== undefined || actions !== undefined;
  return (
    <article
      className={cn("weir-dcard", className)}
      data-clickable={onClick ? "true" : undefined}
      data-selected={selected ? "true" : undefined}
      tabIndex={onClick ? 0 : undefined}
      aria-label={ariaLabel}
      aria-selected={onClick ? selected : undefined}
      onClick={onClick}
      onKeyDown={onClick ? event => {
        if (event.target !== event.currentTarget || (event.key !== "Enter" && event.key !== " ")) return;
        event.preventDefault();
        onClick();
      } : undefined}
    >
      <header className="weir-dcard-head">
        {leading !== undefined && (
          <div className="weir-dcard-leading" onClick={e => e.stopPropagation()}>
            {leading}
          </div>
        )}
        <div className="weir-dcard-titles">
          <div className="weir-dcard-title">{title}</div>
          {subtitle !== undefined && <div className="weir-dcard-sub">{subtitle}</div>}
        </div>
        {status !== undefined && <div className="weir-dcard-status">{status}</div>}
      </header>

      {hasMain && (
        <div className="weir-dcard-main">
          <div className="weir-dcard-metric-primary">
            {metricLabel !== undefined && <span className="weir-dcard-k">{metricLabel}</span>}
            {metricValue !== undefined && (
              <span className="weir-dcard-v weir-digits" data-tone={metricTone}>
                {metricValue}
              </span>
            )}
          </div>
          {secondaryValue !== undefined && (
            <div className="weir-dcard-metric-secondary">
              {secondaryLabel !== undefined && <span className="weir-dcard-k">{secondaryLabel}</span>}
              <span className="weir-dcard-v2 weir-digits" data-tone={secondaryTone}>
                {secondaryValue}
              </span>
            </div>
          )}
        </div>
      )}

      {chart !== undefined && (
        <div className="weir-dcard-chart">
          {(chartLabel !== undefined || chartSummary !== undefined) && (
            <div className="weir-dcard-chart-head">
              <span>{chartLabel}</span>
              <span className="weir-digits">{chartSummary}</span>
            </div>
          )}
          {chart}
        </div>
      )}

      {stats && stats.length > 0 && (
        <div className="weir-dcard-stats">
          {stats.slice(0, 3).map((stat, idx) => (
            <div key={idx} className="weir-dcard-stat">
              <span className="weir-dcard-k">{stat.label}</span>
              <span className="weir-dcard-stat-v weir-digits" data-tone={stat.tone}>
                {stat.value}
              </span>
            </div>
          ))}
        </div>
      )}

      {hasFooter && (
        <footer className="weir-dcard-foot">
          {tags !== undefined && <div className="weir-dcard-tags">{tags}</div>}
          {actions !== undefined && (
            <div className="weir-dcard-actions" onClick={e => e.stopPropagation()}>
              {actions}
            </div>
          )}
        </footer>
      )}
    </article>
  );
}

/** 从同一份 `Column<Row>[]` 定义自动提取卡片槽位，保证表格与卡片字段口径完全一致。 */
export function buildCardFromColumns<Row>(
  row: Row,
  columns: readonly Column<Row>[],
  extras?: DataCardExtras,
) {
  let title: ReactNode = null;
  let subtitle: ReactNode | undefined;
  let status: ReactNode | undefined;
  let metricLabel: ReactNode | undefined;
  let metricValue: ReactNode | undefined;
  let metricTone: DataCardTone | undefined;
  let secondaryLabel: ReactNode | undefined;
  let secondaryValue: ReactNode | undefined;
  let secondaryTone: DataCardTone | undefined;
  const stats: DataCardStat[] = [];
  const tags: ReactNode[] = [];
  const actions: ReactNode[] = [];

  for (const col of columns) {
    const slot = col.card?.slot;
    if (!slot) continue;
    const content = col.card?.render ? col.card.render(row) : col.render(row);
    const label = col.card?.label ?? col.title;
    const tone = col.card?.tone?.(row);
    switch (slot) {
      case "title": title = content; break;
      case "subtitle": subtitle = content; break;
      case "status": status = content; break;
      case "metric":
        metricLabel = label;
        metricValue = content;
        metricTone = tone;
        break;
      case "secondary":
        secondaryLabel = label;
        secondaryValue = content;
        secondaryTone = tone;
        break;
      case "stat":
        stats.push({label, value: content, tone});
        break;
      case "tag":
        tags.push(<span key={col.id}>{content}</span>);
        break;
      case "action":
        actions.push(<span key={col.id}>{content}</span>);
        break;
    }
  }

  return {
    title,
    subtitle,
    status,
    metricLabel,
    metricValue,
    metricTone,
    secondaryLabel,
    secondaryValue,
    secondaryTone,
    stats: stats.length ? stats : undefined,
    tags: extras?.tags ?? (tags.length ? tags : undefined),
    actions: extras?.actions ?? (actions.length ? actions : undefined),
    leading: extras?.leading,
    chart: extras?.chart,
    chartLabel: extras?.chartLabel,
    chartSummary: extras?.chartSummary,
    selected: extras?.selected,
    onClick: extras?.onClick,
    ariaLabel: extras?.ariaLabel,
  };
}

/** 直接使用表格列定义 `Column<Row>[]` 渲染的卡片。 */
export function MappedDataCard<Row>({
  row,
  columns,
  extras,
  className,
}: {
  row: Row;
  columns: readonly Column<Row>[];
  extras?: DataCardExtras;
  className?: string;
}) {
  const props = buildCardFromColumns(row, columns, extras);
  return <DataCard {...props} className={className} />;
}
