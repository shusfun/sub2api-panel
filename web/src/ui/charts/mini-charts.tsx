import {cn} from "cn";

export type MiniChartTone = "accent" | "ok" | "warn" | "bad" | "neutral";

const TONE_COLOR: Record<MiniChartTone, string> = {
  accent: "var(--weir-accent)",
  ok: "var(--weir-ok)",
  warn: "var(--weir-warn)",
  bad: "var(--weir-bad)",
  neutral: "var(--weir-ink-4)",
};

function sanitizeSeries(values: readonly number[]): number[] {
  return values.filter(v => typeof v === "number" && Number.isFinite(v));
}

export function buildSparkPoints(
  values: readonly number[],
  width: number,
  height: number,
  pad: number,
  anchorZero = false,
): {line: string; area: string} | null {
  const clean = sanitizeSeries(values);
  if (clean.length < 2) return null;
  const lower = anchorZero ? Math.min(0, ...clean) : Math.min(...clean);
  const rawUpper = Math.max(...clean);
  const upper = anchorZero ? Math.max(lower + 1, rawUpper) : rawUpper;
  const span = upper - lower || 1;
  const step = (width - pad * 2) / (clean.length - 1);
  const coords = clean.map((value, index) => {
    const x = pad + index * step;
    const y = upper === lower
      ? height / 2
      : height - pad - ((value - lower) / span) * (height - pad * 2);
    return [x, y] as const;
  });
  const line = coords.map(([x, y], index) => `${index === 0 ? "M" : "L"}${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
  const area = `${line} L${(width - pad).toFixed(1)},${height} L${pad},${height} Z`;
  return {line, area};
}

/** 轻量单线迷你趋势图（支持可选面积填充与零基准锚定）。 */
export function Sparkline({
  values,
  width = 81,
  height = 25,
  tone = "accent",
  color,
  showArea = false,
  anchorZero = false,
  ariaLabel,
  className,
}: {
  values: readonly number[];
  width?: number;
  height?: number;
  tone?: MiniChartTone;
  color?: string;
  showArea?: boolean;
  anchorZero?: boolean;
  ariaLabel?: string;
  className?: string;
}) {
  const path = buildSparkPoints(values, width, height, 3, anchorZero);
  if (!path) return null;
  const stroke = color ?? "currentColor";
  return (
    <svg
      className={cn("weir-sparkline", className)}
      data-tone={tone}
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role={ariaLabel ? "img" : undefined}
      aria-label={ariaLabel}
      aria-hidden={ariaLabel ? undefined : true}
    >
      {showArea && <path d={path.area} fill={stroke} fillOpacity="0.13" />}
      <path d={path.line} fill="none" stroke={stroke} strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

/** 收入面积 + 成本虚线对照图（对齐方向 A 原型 areaChart）。 */
export function AreaTrend({
  primary,
  secondary,
  height = 61,
  primaryTone = "accent",
  secondaryTone = "warn",
  emptyText = "暂无趋势数据",
  ariaLabel = "收入与成本趋势",
  className,
}: {
  primary: readonly number[];
  secondary?: readonly number[];
  height?: number;
  primaryTone?: MiniChartTone;
  secondaryTone?: MiniChartTone;
  emptyText?: string;
  ariaLabel?: string;
  className?: string;
}) {
  const W = 277;
  const cleanPrimary = sanitizeSeries(primary);
  const cleanSecondary = secondary ? sanitizeSeries(secondary) : [];
  const allValues = [...cleanPrimary, ...cleanSecondary];
  const hasAny = cleanPrimary.length >= 2 && allValues.some(v => v > 0);
  if (!hasAny) {
    return (
      <div className={cn("weir-mini-chart-empty", className)} style={{height}} role="img" aria-label={ariaLabel}>
        {cleanPrimary.length >= 2 ? "当前时段无流水" : emptyText}
      </div>
    );
  }
  const max = Math.max(...allValues) * 1.12 || 1;
  const toPoints = (series: readonly number[]) => {
    const n = Math.max(2, series.length);
    return series
      .map((v, i) => `${((i / (n - 1)) * W).toFixed(1)},${(height - 3 - (Math.max(0, v) / max) * (height - 9)).toFixed(1)}`)
      .join(" ");
  };
  const top = toPoints(cleanPrimary);
  const pColor = TONE_COLOR[primaryTone];
  const sColor = TONE_COLOR[secondaryTone];
  return (
    <svg
      className={cn("weir-area-trend", className)}
      style={{height}}
      viewBox={`0 0 ${W} ${height}`}
      preserveAspectRatio="none"
      role="img"
      aria-label={ariaLabel}
    >
      <polygon points={`0,${height} ${top} ${W},${height}`} fill={pColor} opacity="0.1" />
      <polyline points={top} fill="none" stroke={pColor} strokeWidth="1.75" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
      {cleanSecondary.length >= 2 && (
        <polyline
          points={toPoints(cleanSecondary)}
          fill="none"
          stroke={sColor}
          strokeWidth="1.5"
          strokeDasharray="3 3"
          vectorEffect="non-scaling-stroke"
          strokeLinejoin="round"
        />
      )}
    </svg>
  );
}

/** 24 小时 / 7 天轻量柱状图（对齐方向 A 原型 barChart）。 */
export function MiniBars({
  values,
  height = 45,
  tone = "accent",
  highlightLast = true,
  emptyText = "没有流量",
  ariaLabel = "时段分布柱状图",
  className,
}: {
  values: readonly number[];
  height?: number;
  tone?: MiniChartTone;
  highlightLast?: boolean;
  emptyText?: string;
  ariaLabel?: string;
  className?: string;
}) {
  const clean = sanitizeSeries(values).map(v => Math.max(0, v));
  const max = clean.length ? Math.max(...clean) : 0;
  if (!clean.length || max <= 0) {
    return (
      <div className={cn("weir-mini-chart-empty", className)} style={{height}} role="img" aria-label={ariaLabel}>
        {emptyText}
      </div>
    );
  }
  const W = 277;
  const bw = W / clean.length;
  const fill = TONE_COLOR[tone];
  return (
    <svg
      className={cn("weir-mini-bars", className)}
      style={{height}}
      viewBox={`0 0 ${W} ${height}`}
      preserveAspectRatio="none"
      role="img"
      aria-label={ariaLabel}
    >
      {clean.map((v, i) => {
        const barH = (v / max) * (height - 3);
        const isLast = i === clean.length - 1;
        return (
          <rect
            key={i}
            x={i * bw + 1}
            y={height - barH}
            width={Math.max(1, bw - 2)}
            height={barH}
            rx="1.5"
            fill={fill}
            opacity={highlightLast && isLast ? 1 : 0.55}
          />
        );
      })}
    </svg>
  );
}
