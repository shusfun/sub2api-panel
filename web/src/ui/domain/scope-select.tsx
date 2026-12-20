import {useEffect, useMemo, useRef, useState, type KeyboardEvent} from "react";
import {Popover} from "@base-ui/react/popover";
import {Check, Search, X} from "lucide-react";
import {cn} from "cn";
import {SelectChevronIcon} from "../icons/icons";
import {StatusDot, type TelemetryTone} from "../charts/telemetry";

export type SiteScope =
  | {kind: "all"}
  | {kind: "group"; id: string}
  | {kind: "site"; id: string};

export type ScopeHealth = "ok" | "warn" | "bad" | "off";

export type ScopeGroupOption = {
  id: string;
  name: string;
  count: number;
  health?: ScopeHealth;
};

export type ScopeSiteOption = {
  id: string;
  name: string;
  domain: string;
  health: ScopeHealth;
  tags?: readonly string[];
};

const HEALTH_TONE: Record<ScopeHealth, TelemetryTone> = {
  ok: "ok",
  warn: "warn",
  bad: "bad",
  off: "neutral",
};

function summarizeHealth(sites: readonly ScopeSiteOption[]): ScopeHealth {
  if (!sites.length) return "off";
  if (sites.some(s => s.health === "bad")) return "bad";
  if (sites.some(s => s.health === "off" || s.health === "warn")) return "warn";
  return "ok";
}

function isSameScope(a: SiteScope, b: SiteScope): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "all") return true;
  return a.id === (b as {id: string}).id;
}

/** 全局站点范围选择器：支持「全部站点 / 站点组 / 单站」，带健康点与即时搜索。 */
export function ScopeSelect({
  value,
  sites,
  groups = [],
  onChange,
  allLabel = "全部站点",
  searchPlaceholder = "搜索站点、域名或标签…",
  emptyText = "未找到匹配站点",
  loading = false,
  className,
}: {
  value: SiteScope;
  sites: readonly ScopeSiteOption[];
  groups?: readonly ScopeGroupOption[];
  onChange: (next: SiteScope) => void;
  allLabel?: string;
  searchPlaceholder?: string;
  emptyText?: string;
  loading?: boolean;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    const frame = requestAnimationFrame(() => inputRef.current?.focus());
    return () => cancelAnimationFrame(frame);
  }, [open]);

  const keyword = query.trim().toLowerCase();

  const filteredGroups = useMemo(
    () => (keyword ? groups.filter(g => g.name.toLowerCase().includes(keyword)) : groups),
    [groups, keyword],
  );

  const filteredSites = useMemo(
    () =>
      keyword
        ? sites.filter(
            s =>
              s.name.toLowerCase().includes(keyword) ||
              s.domain.toLowerCase().includes(keyword) ||
              (s.tags?.some(t => t.toLowerCase().includes(keyword)) ?? false),
          )
        : sites,
    [sites, keyword],
  );

  const current = useMemo(() => {
    if (value.kind === "group") {
      const grp = groups.find(g => g.id === value.id);
      return {
        label: grp?.name ?? value.id,
        sub: grp ? `${grp.count} 个` : "站点组",
        tone: HEALTH_TONE[grp?.health ?? "ok"],
      };
    }
    if (value.kind === "site") {
      const site = sites.find(s => s.id === value.id);
      const label = site?.name ?? value.id;
      const rawSub = site?.domain ?? "单站";
      const sub = rawSub.trim().toLowerCase() === label.trim().toLowerCase() ? "" : rawSub;
      return {
        label,
        sub,
        tone: HEALTH_TONE[site?.health ?? "off"],
      };
    }
    return {
      label: allLabel,
      sub: loading ? "加载中…" : `${sites.length} 个`,
      tone: HEALTH_TONE[summarizeHealth(sites)],
    };
  }, [allLabel, groups, loading, sites, value]);

  const choose = (next: SiteScope) => {
    onChange(next);
    setOpen(false);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
      return;
    }
    if (event.nativeEvent.isComposing) return;
    const items = Array.from(listRef.current?.querySelectorAll<HTMLButtonElement>('[role="option"]') ?? []);
    if (!items.length) return;
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    const idx = items.findIndex(el => el === document.activeElement);
    if (event.key === "ArrowUp" && idx === 0 && inputRef.current) {
      inputRef.current.focus();
    } else if (idx < 0) {
      items[event.key === "ArrowUp" ? items.length - 1 : 0].focus();
    } else {
      items[Math.max(0, Math.min(items.length - 1, idx + (event.key === "ArrowDown" ? 1 : -1)))].focus();
    }
  };

  const hasResults = !keyword || filteredGroups.length > 0 || filteredSites.length > 0;

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        aria-label={`切换站点范围，当前：${current.label}`}
        className={cn("weir-scope-trigger", className)}
      >
        <StatusDot tone={current.tone} />
        <span className="weir-scope-trigger-label">{current.label}</span>
        {current.sub && <span className="weir-scope-trigger-sub weir-digits">{current.sub}</span>}
        <span className="weir-scope-chevron" aria-hidden>
          <SelectChevronIcon open={open} />
        </span>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner sideOffset={7} align="start" className="weir-scope-positioner">
          <Popover.Popup className="weir-scope-popup" onKeyDown={handleKeyDown}>
            <div className="obs-popover-search">
              <Search aria-hidden />
              <input
                ref={inputRef}
                type="text"
                value={query}
                onChange={e => setQuery(e.target.value)}
                placeholder={searchPlaceholder}
                aria-label={searchPlaceholder}
              />
              {query && (
                <button
                  type="button"
                  className="obs-popover-search-clear"
                  aria-label="清空搜索"
                  onClick={() => setQuery("")}
                >
                  <X aria-hidden />
                </button>
              )}
            </div>
            <div ref={listRef} className="weir-scope-list" role="listbox" aria-label="站点范围">
              {!keyword && (
                <button
                  type="button"
                  role="option"
                  aria-selected={value.kind === "all"}
                  data-selected={value.kind === "all" || undefined}
                  className="weir-scope-item"
                  onClick={() => choose({kind: "all"})}
                >
                  <StatusDot tone={HEALTH_TONE[summarizeHealth(sites)]} />
                  <span className="weir-scope-item-main">{allLabel}</span>
                  <span className="weir-scope-item-meta weir-digits">{sites.length}</span>
                  {value.kind === "all" && <Check className="weir-scope-check" aria-hidden />}
                </button>
              )}

              {filteredGroups.length > 0 && (
                <>
                  <div className="weir-scope-group-label">站点组</div>
                  {filteredGroups.map(group => {
                    const scope: SiteScope = {kind: "group", id: group.id};
                    const selected = isSameScope(value, scope);
                    return (
                      <button
                        key={group.id}
                        type="button"
                        role="option"
                        aria-selected={selected}
                        data-selected={selected || undefined}
                        className="weir-scope-item"
                        onClick={() => choose(scope)}
                      >
                        <StatusDot tone={HEALTH_TONE[group.health ?? "ok"]} />
                        <span className="weir-scope-item-main">{group.name}</span>
                        <span className="weir-scope-item-meta weir-digits">{group.count}</span>
                        {selected && <Check className="weir-scope-check" aria-hidden />}
                      </button>
                    );
                  })}
                </>
              )}

              {filteredSites.length > 0 && (
                <>
                  <div className="weir-scope-group-label">单个站点</div>
                  {filteredSites.map(site => {
                    const scope: SiteScope = {kind: "site", id: site.id};
                    const selected = isSameScope(value, scope);
                    return (
                      <button
                        key={site.id}
                        type="button"
                        role="option"
                        aria-selected={selected}
                        data-selected={selected || undefined}
                        className="weir-scope-item"
                        onClick={() => choose(scope)}
                      >
                        <StatusDot tone={HEALTH_TONE[site.health]} />
                        <span className="weir-scope-item-main">{site.name}</span>
                        {site.domain && site.domain.trim().toLowerCase() !== site.name.trim().toLowerCase() && (
                          <span className="weir-scope-item-meta">{site.domain}</span>
                        )}
                        {selected && <Check className="weir-scope-check" aria-hidden />}
                      </button>
                    );
                  })}
                </>
              )}

              {!hasResults && <div className="obs-popover-empty" role="status">{emptyText}</div>}
              {loading && !sites.length && <div className="obs-popover-empty" role="status">正在加载站点…</div>}
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
