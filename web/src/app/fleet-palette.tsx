import {useEffect, useMemo, useRef, useState} from "react";
import {Dialog} from "@base-ui/react/dialog";
import {
  ArrowUpFromLine, BarChart3, Layers3, LayoutGrid, ListChecks, Search,
  Server, Settings, UsersRound, X,
} from "lucide-react";
import type {FleetSiteItem} from "@/schemas/fleet-sites";
import {Button, Input, StatusDot} from "@/ui";
import {siteHealthMeta} from "@/features/fleet/shared";
import {buildScopedHref, navigatePath} from "./route";

type PaletteItem = {
  id: string;
  section: string;
  label: string;
  meta?: string;
  icon: typeof BarChart3;
  dotTone?: "ok" | "warn" | "bad" | "neutral";
  run: () => void;
};

export function FleetCommandPalette({
  open,
  onClose,
  sites,
  params,
  canBatch,
  canUpgrade,
}: {
  open: boolean;
  onClose: () => void;
  sites: readonly FleetSiteItem[];
  params: URLSearchParams;
  canBatch: boolean;
  canUpgrade: boolean;
}) {
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setIndex(0);
    const frame = requestAnimationFrame(() => inputRef.current?.focus());
    return () => cancelAnimationFrame(frame);
  }, [open]);

  const items = useMemo<PaletteItem[]>(() => {
    const go = (href: string) => {
      navigatePath(href);
      onClose();
    };
    const kw = query.trim().toLowerCase();

    const nav: PaletteItem[] = [
      {id: "nav-overview", section: "导航", label: "总览", meta: "经营毛利 · 待办 · 排行 · 健康", icon: BarChart3, run: () => go(buildScopedHref("overview", params))},
      {id: "nav-sites", section: "导航", label: "站点", meta: "双视图 · 配置偏差 · 配对新站点", icon: LayoutGrid, run: () => go(buildScopedHref("sites", params))},
      {id: "nav-users", section: "导航", label: "用户", meta: "跨站用户目录与批量操作", icon: UsersRound, run: () => go(buildScopedHref("users", params))},
      {id: "nav-supply", section: "导航", label: "货源", meta: "供应商 · 上游账号 · 分组", icon: Layers3, run: () => go(buildScopedHref("supply", params))},
      {id: "nav-jobs", section: "导航", label: "批量任务", meta: "选操作 → 选站点 → 预览差异 → 执行", icon: ListChecks, run: () => go(buildScopedHref("jobs", params))},
      {id: "nav-upgrade", section: "导航", label: "升级", meta: "版本分布 · 灰度与分批升级", icon: ArrowUpFromLine, run: () => go(buildScopedHref("upgrade", params))},
      {id: "nav-system", section: "导航", label: "系统", meta: "运维工具 · 审计 · 设置", icon: Settings, run: () => go(buildScopedHref("system", params))},
    ];

    const quick: PaletteItem[] = [];
    if (canBatch) {
      quick.push({
        id: "act-sync-rate",
        section: "快捷操作",
        label: "批量同步账号倍率",
        meta: "前往批量任务向导",
        icon: ListChecks,
        run: () => go(buildScopedHref("jobs", params, {op: "sync_rates"})),
      });
      quick.push({
        id: "act-apply-tpl",
        section: "快捷操作",
        label: "下发配置模板",
        meta: "前往批量任务向导",
        icon: ListChecks,
        run: () => go(buildScopedHref("jobs", params, {op: "apply_template"})),
      });
    }
    if (canUpgrade) {
      quick.push({
        id: "act-upgrade",
        section: "快捷操作",
        label: "编排站点升级",
        meta: "灰度单站与分批推进",
        icon: ArrowUpFromLine,
        run: () => go(buildScopedHref("upgrade", params)),
      });
    }

    const filteredNav = kw
      ? nav.filter(i => i.label.toLowerCase().includes(kw) || (i.meta?.toLowerCase().includes(kw) ?? false))
      : nav;
    const filteredQuick = kw
      ? quick.filter(i => i.label.toLowerCase().includes(kw) || (i.meta?.toLowerCase().includes(kw) ?? false))
      : quick;

    const matchedSites: PaletteItem[] = sites
      .filter(s => !kw || s.name.toLowerCase().includes(kw) || s.domain.toLowerCase().includes(kw) || s.region.toLowerCase().includes(kw) || s.tags.some(t => t.toLowerCase().includes(kw)))
      .slice(0, 8)
      .map(s => {
        const meta = siteHealthMeta(s.health);
        return {
          id: `site-${s.site_key}`,
          section: "站点",
          label: s.name,
          meta: `${s.domain} · ${s.version}`,
          icon: Server,
          dotTone: meta.dot,
          run: () => go(buildScopedHref("sites", params, undefined, {siteKey: s.site_key})),
        };
      });

    return [...filteredNav, ...matchedSites, ...filteredQuick];
  }, [canBatch, canUpgrade, onClose, params, query, sites]);

  useEffect(() => {
    setIndex(0);
  }, [items.length]);

  return (
    <Dialog.Root open={open} onOpenChange={next => { if (!next) onClose(); }}>
      <Dialog.Portal>
        <Dialog.Backdrop className="overlay-backdrop" />
        <Dialog.Popup className="swift-palette" aria-label="快速搜索与跳转">
          <div className="swift-palette-search">
            <Search aria-hidden />
            <Input
              ref={inputRef}
              value={query}
              placeholder="搜索站点、域名或跳转页面…"
              aria-label="搜索站点、域名或跳转页面"
              onChange={e => setQuery(e.target.value)}
              onKeyDown={e => {
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setIndex(prev => (items.length ? (prev + 1) % items.length : 0));
                } else if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setIndex(prev => (items.length ? (prev - 1 + items.length) % items.length : 0));
                } else if (e.key === "Enter" && items[index]) {
                  e.preventDefault();
                  items[index].run();
                }
              }}
            />
            {query && (
              <Button variant="ghost" size="icon-xs" aria-label="清空搜索" onClick={() => setQuery("")}>
                <X aria-hidden />
              </Button>
            )}
          </div>
          <div className="swift-palette-list" role="listbox" aria-label="搜索结果">
            {items.map((item, idx) => {
              const Icon = item.icon;
              const prevSection = idx > 0 ? items[idx - 1].section : "";
              return (
                <div key={item.id}>
                  {item.section !== prevSection && <div className="swift-palette-section">{item.section}</div>}
                  <Button
                    variant="ghost"
                    size="sm"
                    role="option"
                    aria-selected={idx === index}
                    data-active={idx === index || undefined}
                    className="swift-palette-item"
                    onMouseEnter={() => setIndex(idx)}
                    onClick={item.run}
                  >
                    {item.dotTone ? <StatusDot tone={item.dotTone} /> : <Icon aria-hidden />}
                    <span className="swift-palette-label">{item.label}</span>
                    {item.meta && <span className="swift-palette-meta">{item.meta}</span>}
                  </Button>
                </div>
              );
            })}
            {!items.length && <div className="obs-popover-empty">没有匹配的站点或操作</div>}
          </div>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
