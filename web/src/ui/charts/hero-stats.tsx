import type {ReactNode} from "react";
import {cn} from "cn";
import {Badge} from "../primitives/badge";
import {Skeleton} from "../patterns/feedback";
import {Sparkline, type MiniChartTone} from "./mini-charts";

export type HeroStatItem = {
  id: string;
  label: ReactNode;
  value: ReactNode | null | undefined;
  delta?: {label: ReactNode; tone?: "ok" | "warn" | "bad" | "info" | "neutral"};
  hint?: ReactNode;
  trend?: readonly number[];
  trendTone?: MiniChartTone;
  tone?: "neutral" | "ok" | "warn" | "bad" | "accent";
  onClick?: () => void;
};

/** 方向 A 大号英雄指标带：主指标 45px 表格数字居中聚焦，其余指标细竖线分隔。 */
export function HeroStats({
  items,
  loading = false,
  ariaLabel = "核心经营指标",
  className,
}: {
  items: readonly HeroStatItem[];
  loading?: boolean;
  ariaLabel?: string;
  className?: string;
}) {
  if (loading) {
    return (
      <ul className={cn("weir-hero-stats", className)} aria-label={ariaLabel} aria-busy="true">
        {Array.from({length: Math.max(4, items.length || 4)}, (_, idx) => (
          <li key={idx}>
            <div className="weir-hero-cell" data-primary={idx === 0 || undefined}>
              <Skeleton className="obs-skeleton-metric-label" />
              <Skeleton className="obs-skeleton-metric-value" />
              <Skeleton className="obs-skeleton-metric-detail" />
            </div>
          </li>
        ))}
      </ul>
    );
  }
  if (!items.length) return null;
  return (
    <ul className={cn("weir-hero-stats", className)} aria-label={ariaLabel}>
      {items.map((item, idx) => {
        const primary = idx === 0;
        const body = (
          <>
            <span className="weir-hero-k">{item.label}</span>
            <span className="weir-hero-v weir-digits">
              {item.value === null || item.value === undefined ? "未知" : item.value}
            </span>
            {(item.delta || item.hint !== undefined) && (
              <span className="weir-hero-s">
                {item.delta && (
                  <Badge variant="soft" tone={item.delta.tone ?? "neutral"}>
                    {item.delta.label}
                  </Badge>
                )}
                {item.hint !== undefined && <span>{item.hint}</span>}
              </span>
            )}
            {item.trend && item.trend.length >= 2 && (
              <Sparkline
                className="weir-hero-spark"
                values={item.trend}
                width={primary ? 241 : 121}
                height={primary ? 33 : 25}
                tone={item.trendTone ?? (item.tone === "ok" ? "ok" : item.tone === "bad" ? "bad" : item.tone === "warn" ? "warn" : "accent")}
              />
            )}
          </>
        );
        return (
          <li key={item.id}>
            {item.onClick ? (
              <button
                type="button"
                className="weir-hero-cell"
                data-primary={primary || undefined}
                data-tone={item.tone}
                data-clickable="true"
                onClick={item.onClick}
              >
                {body}
              </button>
            ) : (
              <div className="weir-hero-cell" data-primary={primary || undefined} data-tone={item.tone}>
                {body}
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
