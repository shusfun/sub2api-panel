import type {ReactNode} from "react";
import type {FleetPeriod} from "@/schemas/fleet-overview";
import type {FleetSiteHealth} from "@/schemas/fleet-sites";
import type {SiteScope} from "@/ui";

export const FLEET_PERIOD_OPTIONS: readonly (readonly [FleetPeriod, string])[] = [
  ["today", "今天"],
  ["7d", "7 天"],
  ["30d", "30 天"],
  ["month", "本月"],
];

export const FLEET_PERIOD_LABELS: Record<FleetPeriod, string> = {
  today: "今天",
  "7d": "近 7 天",
  "30d": "近 30 天",
  month: "本月",
};

export function greetingForHour(hour: number): string {
  if (hour < 11) return "早上好";
  if (hour < 13) return "中午好";
  if (hour < 18) return "下午好";
  return "晚上好";
}

export function formatCount(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "未知";
  if (Math.abs(value) >= 10_000) return `${(value / 10_000).toFixed(1)}万`;
  return Math.round(value).toLocaleString("en-US");
}

export function formatPct(value: number | null | undefined, digits = 1): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "未知";
  return `${value.toFixed(digits)}%`;
}

export function formatDelta(value: number | null | undefined): {label: string; tone: "ok" | "bad" | "neutral"} | undefined {
  if (value === null || value === undefined || !Number.isFinite(value)) return undefined;
  if (value > 0) return {label: `↑ ${value.toFixed(1)}%`, tone: "ok"};
  if (value < 0) return {label: `↓ ${Math.abs(value).toFixed(1)}%`, tone: "bad"};
  return {label: "0.0%", tone: "neutral"};
}

export function formatTimeAgo(iso: string | null | undefined): string {
  if (!iso || iso.trim().startsWith("0001-01-01")) return "未知";
  const time = Date.parse(iso);
  if (!Number.isFinite(time) || time <= 0) return "未知";
  const diffSec = Math.max(0, Math.floor((Date.now() - time) / 1000));
  if (diffSec < 15) return "刚刚";
  if (diffSec < 60) return `${diffSec} 秒前`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffHour = Math.floor(diffMin / 60);
  if (diffHour < 24) return `${diffHour} 小时前`;
  const diffDay = Math.floor(diffHour / 24);
  if (diffDay < 30) return `${diffDay} 天前`;
  return new Date(time).toLocaleDateString("zh-CN", {month: "2-digit", day: "2-digit"});
}

export function formatDurationMs(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || !Number.isFinite(ms) || ms < 0) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  return `${(ms / 1000).toFixed(1)} 秒`;
}

export function formatExpiry(iso: string | null | undefined): string {
  if (!iso) return "未知";
  const time = Date.parse(iso);
  if (!Number.isFinite(time)) return "未知";
  return new Date(time).toLocaleString("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function siteHealthMeta(health: FleetSiteHealth): {
  label: string;
  dot: "ok" | "warn" | "bad" | "neutral";
  badge: "ok" | "warn" | "bad" | "neutral";
} {
  switch (health) {
    case "ok":
      return {label: "正常", dot: "ok", badge: "ok"};
    case "warn":
      return {label: "需关注", dot: "warn", badge: "warn"};
    case "bad":
      return {label: "故障", dot: "bad", badge: "bad"};
    case "offline":
      return {label: "Gate 离线", dot: "neutral", badge: "neutral"};
  }
}

export function siteIssueLabel(
  health: FleetSiteHealth,
  issue: string | null | undefined,
  driftCount = 0,
): string | undefined {
  const trimmed = issue?.trim();
  if (!trimmed) return undefined;
  if (trimmed === siteHealthMeta(health).label) return undefined;
  if (driftCount > 0 && /配置.*偏差/.test(trimmed)) return undefined;
  return trimmed;
}

export function scopeQueryEntries(scope: SiteScope): Record<string, string | undefined> {
  if (scope.kind === "site") return {site: scope.id};
  if (scope.kind === "group") return {tag: scope.id};
  return {};
}

export function formatDiffValue(value: unknown): string {
  if (value === null || value === undefined || value === "") return "—";
  if (typeof value === "string") return value;
  return JSON.stringify(value);
}

export function buildFleetApiUrl(base: string, params: Record<string, string | number | boolean | null | undefined>): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && String(v) !== "") {
      sp.set(k, String(v));
    }
  }
  const qs = sp.toString();
  return qs ? `${base}?${qs}` : base;
}

export function FleetPageHeader({
  title,
  summary,
  actions,
}: {
  title: ReactNode;
  summary?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="fleet-page-head">
      <div className="fleet-page-titles">
        <h1>{title}</h1>
        {summary !== undefined && <p className="fleet-page-summary">{summary}</p>}
      </div>
      {actions !== undefined && <div className="fleet-page-actions">{actions}</div>}
    </header>
  );
}

export function FleetSectionHead({
  title,
  hint,
  actions,
}: {
  title: ReactNode;
  hint?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <div className="fleet-sec-head">
      <h2>{title}</h2>
      {hint !== undefined && <span className="fleet-sec-hint">{hint}</span>}
      <span className="fleet-spacer" />
      {actions}
    </div>
  );
}

export function roleDisplayName(role: string): string {
  switch (role) {
    case "owner":
      return "站长";
    case "operator":
      return "运营";
    case "viewer":
      return "只读";
    case "issuer":
      return "发码员";
    default:
      return role || "成员";
  }
}
