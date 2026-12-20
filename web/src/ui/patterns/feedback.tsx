import {Component, type ErrorInfo, type ReactNode} from "react";
import {AlertTriangle, Inbox, ShieldAlert} from "lucide-react";
import {cn} from "cn";
import {Button} from "../primitives/button";

export function Feedback({children, tone = "neutral"}: {children: ReactNode; tone?: "neutral" | "error" | "success"}) {
  return <p className="feedback" data-tone={tone} role={tone === "error" ? "alert" : "status"}>{children}</p>;
}

export function ErrorLine({value}: {value: string}) {
  return value ? <Feedback tone="error">{value}</Feedback> : null;
}

export function Skeleton({className, height}: {className?: string; height?: number | string}) {
  return <div className={cn("obs-skeleton", className)} style={height !== undefined ? {height} : undefined} aria-hidden />;
}

export function StatsSkeleton({count = 5}: {count?: number}) {
  return (
    <div className="obs-metrics-grid" role="status" aria-label="正在加载指标">
      {Array.from({length: count}, (_, i) => (
        <div key={i} className="obs-metric">
          <Skeleton className="obs-skeleton-metric-label" />
          <Skeleton className="obs-skeleton-metric-value" />
          <Skeleton className="obs-skeleton-metric-detail" />
        </div>
      ))}
    </div>
  );
}

export function ChartSkeleton({height = "var(--weir-skeleton-chart)"}: {height?: number | string}) {
  return (
    <div className="obs-panel" role="status" aria-label="正在加载图表">
      <div className="obs-panel-body">
        <div className="obs-skeleton-chart-head">
          <Skeleton className="obs-skeleton-chart-title" />
          <Skeleton className="obs-skeleton-chart-legend" />
        </div>
        <Skeleton height={height} className="w-full" />
      </div>
    </div>
  );
}

export function TableSkeleton({rows = 5}: {rows?: number}) {
  return (
    <div className="obs-table-skeleton" role="status" aria-label="正在加载列表">
      <Skeleton className="obs-skeleton-table-head" />
      {Array.from({length: rows}, (_, i) => <Skeleton key={i} className="obs-skeleton-table-row" />)}
    </div>
  );
}

export function CardGridSkeleton({count = 6}: {count?: number}) {
  return (
    <div className="obs-card-grid-skeleton" role="status" aria-label="正在加载卡片列表">
      {Array.from({length: count}, (_, i) => (
        <div key={i} className="obs-card-skeleton">
          <div className="obs-card-skeleton-head">
            <Skeleton className="obs-skeleton-avatar" />
            <div className="obs-card-skeleton-titles">
              <Skeleton className="obs-skeleton-line-md" />
              <Skeleton className="obs-skeleton-line-sm" />
            </div>
          </div>
          <Skeleton className="obs-skeleton-hero" />
          <Skeleton className="obs-skeleton-well" />
          <div className="obs-card-skeleton-metrics">
            <Skeleton className="obs-skeleton-line-sm" />
            <Skeleton className="obs-skeleton-line-sm" />
            <Skeleton className="obs-skeleton-line-sm" />
          </div>
        </div>
      ))}
    </div>
  );
}

export function DetailSkeleton() {
  return (
    <div className="obs-detail-skeleton" role="status" aria-label="正在加载详情">
      <div className="obs-detail-skeleton-head">
        <Skeleton className="obs-skeleton-title-lg" />
        <Skeleton className="obs-skeleton-action" />
      </div>
      <div className="obs-detail-skeleton-grid">
        <div className="obs-detail-skeleton-nav">
          <Skeleton className="obs-skeleton-nav-item" />
          <Skeleton className="obs-skeleton-nav-item" />
          <Skeleton className="obs-skeleton-nav-item" />
          <Skeleton className="obs-skeleton-nav-item" />
        </div>
        <div className="obs-detail-skeleton-card">
          <Skeleton className="obs-skeleton-line-md" />
          <div className="obs-detail-skeleton-fields">
            <Skeleton className="obs-skeleton-input" />
            <Skeleton className="obs-skeleton-input" />
            <Skeleton className="obs-skeleton-input" />
            <Skeleton className="obs-skeleton-input" />
          </div>
          <Skeleton className="obs-skeleton-well-lg" />
        </div>
        <div className="obs-detail-skeleton-aside">
          <div className="obs-detail-skeleton-card">
            <Skeleton className="obs-skeleton-line-md" />
            <Skeleton className="obs-skeleton-line-full" />
            <Skeleton className="obs-skeleton-line-full" />
            <Skeleton className="obs-skeleton-line-full" />
          </div>
        </div>
      </div>
    </div>
  );
}

export function GroupCardsSkeleton({count = 3}: {count?: number}) {
  return (
    <div className="group-card-grid" role="status" aria-label="正在加载分组">
      {Array.from({length: count}, (_, i) => (
        <div key={i} className="obs-group-card-skeleton">
          <Skeleton className="obs-skeleton-line-md" />
          <Skeleton className="obs-skeleton-line-sm" />
        </div>
      ))}
    </div>
  );
}

export function DashboardSkeleton() {
  return (
    <div className="obs-dashboard-skeleton" role="status" aria-label="正在加载监控大盘">
      <div className="obs-verdict-skeleton">
        <Skeleton className="obs-skeleton-dot" />
        <Skeleton className="obs-skeleton-title-lg" />
        <Skeleton className="obs-skeleton-action" />
      </div>
      <StatsSkeleton count={5} />
      <div className="obs-charts-skeleton-grid">
        <ChartSkeleton height={221} />
        <ChartSkeleton height={221} />
      </div>
      <div className="obs-charts-skeleton-grid">
        <ChartSkeleton height={161} />
        <ChartSkeleton height={161} />
      </div>
    </div>
  );
}

export function CardsPageSkeleton({count = 6}: {count?: number}) {
  return (
    <div className="obs-page-skeleton" role="status" aria-label="正在加载卡片页面">
      <div className="obs-page-skeleton-bar">
        <Skeleton className="obs-skeleton-pill" />
        <Skeleton className="obs-skeleton-pill" />
        <Skeleton className="obs-skeleton-pill" />
        <Skeleton className="obs-skeleton-action" />
      </div>
      <CardGridSkeleton count={count} />
    </div>
  );
}

export function FormSkeleton() {
  return (
    <div className="obs-detail-skeleton-card" role="status" aria-label="正在加载配置表单">
      <Skeleton className="obs-skeleton-line-md" />
      <div className="obs-detail-skeleton-fields">
        <Skeleton className="obs-skeleton-input" />
        <Skeleton className="obs-skeleton-input" />
        <Skeleton className="obs-skeleton-input" />
        <Skeleton className="obs-skeleton-input" />
      </div>
      <Skeleton className="obs-skeleton-well" />
      <Skeleton className="obs-skeleton-well" />
    </div>
  );
}

export function SettingsSkeleton() {
  return (
    <div className="obs-settings-skeleton" role="status" aria-label="正在加载设置">
      <div className="obs-settings-skeleton-nav">
        <Skeleton className="obs-skeleton-nav-item" />
        <Skeleton className="obs-skeleton-nav-item" />
        <Skeleton className="obs-skeleton-nav-item" />
        <Skeleton className="obs-skeleton-nav-item" />
        <Skeleton className="obs-skeleton-nav-item" />
      </div>
      <div className="obs-settings-skeleton-main">
        <FormSkeleton />
        <FormSkeleton />
      </div>
    </div>
  );
}

export function PageSkeleton() {
  return (
    <div className="obs-page-skeleton" role="status" aria-label="正在加载工作台">
      <div className="obs-page-skeleton-bar">
        <Skeleton className="obs-skeleton-pill" />
        <Skeleton className="obs-skeleton-pill" />
        <Skeleton className="obs-skeleton-action" />
      </div>
      <TableSkeleton rows={6} />
    </div>
  );
}

export function EmptyState({
  title = "暂无匹配数据",
  description,
  action,
  icon,
}: {
  title?: string;
  description?: string;
  action?: ReactNode;
  icon?: ReactNode;
}) {
  return (
    <div className="obs-empty" role="status">
      <div className="obs-empty-icon" aria-hidden>{icon ?? <Inbox />}</div>
      <div className="obs-empty-title">{title}</div>
      {description && <p className="obs-empty-desc">{description}</p>}
      {action && <div className="obs-empty-action">{action}</div>}
    </div>
  );
}

/** 统一的无权限空态，用于受权限保护但当前账号无权访问的页面。 */
export function NoPermissionState({
  title = "无权限访问此页面",
  description = "当前账号缺少访问此页面所需的权限。如需操作，请联系站长调整授权。",
  action,
}: {
  title?: string;
  description?: string;
  action?: ReactNode;
}) {
  return (
    <EmptyState
      icon={<ShieldAlert />}
      title={title}
      description={description}
      action={action}
    />
  );
}

export function Resource<T>({state, fallback, notFound, children}: {
  state?: {value?: T; error?: string; status?: number; loading?: boolean; stale?: boolean};
  fallback?: ReactNode;
  notFound?: ReactNode;
  children: (value: T, meta: {stale: boolean; loading: boolean}) => ReactNode;
}) {
  if (state?.status === 404 && state?.value === undefined) return notFound ?? <EmptyState title={state.error || "找不到该记录"} />;
  if (state?.error && state?.value === undefined) return <ErrorLine value={state.error} />;
  if (state?.value === undefined) return fallback ?? <TableSkeleton rows={3} />;
  return <>
    {state.error && <ErrorLine value={state.error} />}
    {children(state.value, {stale: !!state.stale, loading: !!state.loading})}
  </>;
}

type BoundaryProps = {
  resetKey?: string | number;
  children: ReactNode;
};

type BoundaryState = {
  failed: boolean;
  resetKey?: string | number;
};

export class WorkspaceErrorBoundary extends Component<BoundaryProps, BoundaryState> {
  state: BoundaryState = {failed: false, resetKey: this.props.resetKey};

  static getDerivedStateFromError(): Partial<BoundaryState> {
    return {failed: true};
  }

  static getDerivedStateFromProps(props: BoundaryProps, state: BoundaryState): Partial<BoundaryState> | null {
    if (props.resetKey !== state.resetKey) {
      return {failed: false, resetKey: props.resetKey};
    }
    return null;
  }

  componentDidCatch(_error: Error, _info: ErrorInfo) {
    // 保留侧栏与顶栏外壳，不将原始堆栈暴露给终端用户。
  }

  render() {
    if (this.state.failed) {
      return (
        <EmptyState
          icon={<AlertTriangle />}
          title="当前视图加载遇到异常"
          description="可能是热更新或异步资源已更新，点击下方按钮即可恢复。"
          action={
            <Button variant="outline" size="sm" onClick={() => this.setState({failed: false})}>
              重新加载视图
            </Button>
          }
        />
      );
    }
    return this.props.children;
  }
}
