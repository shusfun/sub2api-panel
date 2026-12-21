import {createContext, useContext, type ReactNode} from "react";
import {WifiOff} from "lucide-react";
import {date} from "@/lib/format";
import {navigatePath} from "@/lib/navigation";
import {EmptyState, PageSkeleton} from "../patterns/feedback";
import {Button} from "../primitives/button";
import {WorkspaceContent} from "../primitives/layout";
import type {SiteScope} from "./scope-select";

const SiteKeyContext = createContext("");

/** 站点 Gate 在线态最小结构（对应后端 /fleet/sites 视图字段）。 */
export type SiteGateStatus = {
  site_key: string;
  name: string;
  domain?: string;
  gate: {
    online: boolean;
    last_seen: string | null;
  };
};

export type SiteGateResolution =
  | {kind: "unselected"}
  | {kind: "loading"}
  | {kind: "offline"; site: SiteGateStatus}
  | {kind: "ready"; siteKey: string};

/** 统一判定单站级页面的拦截状态：未选站 / 站点列表加载中 / Gate 离线 / 可挂载。 */
export function resolveSiteGateState(
  siteKey: string,
  sites?: readonly SiteGateStatus[],
  sitesLoading = false,
): SiteGateResolution {
  if (!siteKey) return {kind: "unselected"};
  if (sites) {
    const matched = sites.find(item => item.site_key === siteKey);
    if (matched) {
      return matched.gate.online ? {kind: "ready", siteKey} : {kind: "offline", site: matched};
    }
    if (sitesLoading) return {kind: "loading"};
  } else if (sitesLoading) {
    return {kind: "loading"};
  }
  return {kind: "ready", siteKey};
}

/** 显式为子树注入目标站点 site_key 上下文（用于多站页面弹层内按所选站点加载分组/账号选择器）。 */
export function SiteKeyProvider({siteKey, children}: {siteKey: string; children: ReactNode}) {
  return <SiteKeyContext.Provider value={siteKey.trim()}>{children}</SiteKeyContext.Provider>;
}

/** 读取当前旧管理页所在的单站 site_key 上下文（仅 SiteScopeGate / SiteKeyProvider 内部非空）。 */
export function useSiteKey(): string {
  return useContext(SiteKeyContext);
}

/** 从全局站点范围中提取当前选中的单站 site_key；未选单站（全部 / 站点组）时返回空字符串。 */
export function singleSiteKey(scope?: SiteScope): string {
  return scope?.kind === "site" ? scope.id.trim() : "";
}

const RELATIVE_URL_ORIGIN = "http://panel.local";

function isAbsoluteURL(input: string): boolean {
  return /^[a-zA-Z][a-zA-Z\d+.-]*:\/\//.test(input);
}

/** 使用 URL / URLSearchParams 合并查询参数，避免重复拼接 `?` 或重复同名参数。 */
export function mergeQueryParams(path: string, params: Record<string, string | null | undefined> | URLSearchParams): string {
  if (!path) return path;
  const absolute = isAbsoluteURL(path);
  const url = absolute ? new URL(path) : new URL(path, RELATIVE_URL_ORIGIN);
  const entries = params instanceof URLSearchParams ? params.entries() : Object.entries(params);
  for (const [k, v] of entries) {
    if (v == null) url.searchParams.delete(k);
    else url.searchParams.set(k, v);
  }
  if (absolute) return url.toString();
  if (!path.startsWith("/")) {
    const clean = url.pathname.startsWith("/") ? url.pathname.slice(1) : url.pathname;
    return `${clean}${url.search}${url.hash}`;
  }
  return `${url.pathname}${url.search}${url.hash}`;
}

/** 为站点级请求路径附加或覆盖 site_key 查询参数；siteKey 为空或路径为空时原样返回。 */
export function withSiteKey(path: string, siteKey: string): string {
  const key = siteKey.trim();
  if (!key || !path) return path;
  return mergeQueryParams(path, {site_key: key});
}

/** 基于列表请求 URL 的查询参数构造实时流 URL，确保不出现重复 `?` 或重复 `site_key`。 */
export function buildLiveTableURL(livePath: string, sourceURL: string, siteKey: string): string {
  const source = isAbsoluteURL(sourceURL) ? new URL(sourceURL) : new URL(sourceURL, RELATIVE_URL_ORIGIN);
  const merged = mergeQueryParams(livePath, source.searchParams);
  return siteKey.trim() ? withSiteKey(merged, siteKey) : merged;
}

/** 非单站范围下统一的选站空态，确保页面在未选定具体站点时不发起站点级请求。 */
export function SiteScopeEmptyState({
  feature = "此功能",
  title = "请先选择一个站点",
  description,
}: {
  feature?: string;
  title?: string;
  description?: string;
}) {
  return (
    <EmptyState
      title={title}
      description={description ?? `${feature}作用于单个站点。请在顶部范围选择器中切换到具体站点后再查看或修改。`}
    />
  );
}

/** 单站 Gate 离线时的统一空态卡片，显示站点名、最后在线时间与去站点页的链接。 */
export function SiteOfflineEmptyState({
  site,
  onOpenSite,
}: {
  site: SiteGateStatus;
  onOpenSite?: (siteKey: string) => void;
}) {
  const displayName = site.name.trim() || site.domain?.trim() || site.site_key;
  const formattedLastSeen = date(site.gate.last_seen);
  const lastSeenText = formattedLastSeen === "—" ? "尚未记录到在线心跳" : `最后在线：${formattedLastSeen}`;
  const openSite = () => {
    if (onOpenSite) onOpenSite(site.site_key);
    else navigatePath(`/sites/${encodeURIComponent(site.site_key)}`);
  };
  return (
    <EmptyState
      icon={<WifiOff />}
      title={`${displayName} 的 Gate 当前离线`}
      description={`${lastSeenText}。请检查目标站点主机上的 Gate 进程与网络连接，恢复在线后此页面会自动可用。`}
      action={
        <Button variant="outline" size="sm" onClick={openSite}>
          前往站点详情
        </Button>
      }
    />
  );
}

/**
 * 统一拦截非单站范围与离线站点：
 * - 非单站（全部 / 站点组）时仅渲染选站空态，不挂载子内容（零请求）；
 * - 站点列表加载中且未确认该站在线状态时渲染骨架占位，不提前挂载子内容；
 * - 所选站点 Gate 离线时仅渲染一个离线空态卡片，不挂载子内容（零请求）；
 * - 单站在线时提供 siteKey 上下文并以 key={siteKey} 隔离/重置页面状态。
 */
export function SiteScopeGate({
  siteScope,
  feature,
  wrapEmpty = false,
  sites,
  sitesLoading = false,
  onOpenSite,
  children,
}: {
  siteScope?: SiteScope;
  feature: string;
  wrapEmpty?: boolean;
  sites?: readonly SiteGateStatus[];
  sitesLoading?: boolean;
  onOpenSite?: (siteKey: string) => void;
  children: (siteKey: string) => ReactNode;
}) {
  const siteKey = singleSiteKey(siteScope);
  const resolution = resolveSiteGateState(siteKey, sites, sitesLoading);
  const wrap = (node: ReactNode) => (wrapEmpty ? <WorkspaceContent>{node}</WorkspaceContent> : node);
  if (resolution.kind === "unselected") {
    return wrap(<SiteScopeEmptyState feature={feature} />);
  }
  if (resolution.kind === "loading") {
    return wrap(<PageSkeleton />);
  }
  if (resolution.kind === "offline") {
    return wrap(<SiteOfflineEmptyState site={resolution.site} onOpenSite={onOpenSite} />);
  }
  return (
    <SiteKeyContext.Provider key={resolution.siteKey} value={resolution.siteKey}>
      {children(resolution.siteKey)}
    </SiteKeyContext.Provider>
  );
}
