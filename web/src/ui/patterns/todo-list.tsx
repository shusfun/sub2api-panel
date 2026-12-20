import type {ReactNode} from "react";
import {cn} from "cn";
import {Badge} from "../primitives/badge";
import {Button} from "../primitives/button";
import {EmptyState, Skeleton} from "../patterns/feedback";

export type TodoTone = "bad" | "warn" | "accent" | "ok" | "neutral";

export type TodoItem = {
  id: string;
  tone: TodoTone;
  title: ReactNode;
  description?: ReactNode;
  tags?: readonly string[];
  actionLabel?: string;
  onAction?: () => void;
};

/** 「需要你处理」待办清单：左侧严重度色条、说明、涉及站点标签与主操作。 */
export function TodoList({
  items,
  loading = false,
  maxTags = 3,
  emptyTitle = "当前没有需要处理的事项",
  emptyDescription = "所有站点运行平稳，没有发现异常、偏差或待办升级。",
  ariaLabel = "待处理事项",
  className,
}: {
  items: readonly TodoItem[];
  loading?: boolean;
  maxTags?: number;
  emptyTitle?: string;
  emptyDescription?: string;
  ariaLabel?: string;
  className?: string;
}) {
  if (loading) {
    return (
      <div className={cn("weir-todo", className)} aria-label={ariaLabel} aria-busy="true">
        {Array.from({length: 3}, (_, idx) => (
          <div key={idx} className="weir-todo-row" data-tone="neutral">
            <span className="weir-todo-bar" aria-hidden />
            <div className="weir-todo-copy">
              <Skeleton className="obs-skeleton-line-md" />
              <Skeleton className="obs-skeleton-line-sm" />
            </div>
            <Skeleton className="obs-skeleton-metric-label" />
            <Skeleton className="obs-skeleton-pill" />
          </div>
        ))}
      </div>
    );
  }
  if (!items.length) {
    return (
      <div className={cn("weir-todo", className)}>
        <EmptyState title={emptyTitle} description={emptyDescription} />
      </div>
    );
  }
  return (
    <ul className={cn("weir-todo", className)} aria-label={ariaLabel}>
      {items.map(item => {
        const visibleTags = item.tags?.slice(0, maxTags) ?? [];
        const overflow = Math.max(0, (item.tags?.length ?? 0) - visibleTags.length);
        return (
          <li key={item.id} className="weir-todo-row" data-tone={item.tone}>
            <span className="weir-todo-bar" aria-hidden />
            <div className="weir-todo-copy">
              <div className="weir-todo-title">{item.title}</div>
              {item.description !== undefined && <div className="weir-todo-desc">{item.description}</div>}
            </div>
            <div className="weir-todo-tags">
              {visibleTags.map(tag => (
                <Badge key={tag} variant="soft" tone="neutral">{tag}</Badge>
              ))}
              {overflow > 0 && <Badge variant="soft" tone="neutral">+{overflow}</Badge>}
            </div>
            {item.actionLabel && item.onAction && (
              <div className="weir-todo-action">
                <Button
                  size="sm"
                  variant={item.tone === "bad" ? "default" : "outline"}
                  onClick={item.onAction}
                >
                  {item.actionLabel}
                </Button>
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
