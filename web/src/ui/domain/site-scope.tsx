import {createContext, useContext, type ReactNode} from "react";
import {EmptyState} from "../patterns/feedback";
import {WorkspaceContent} from "../primitives/layout";
import type {SiteScope} from "./scope-select";

const SiteKeyContext = createContext("");

/** 读取当前旧管理页所在的单站 site_key 上下文（仅 SiteScopeGate 内部非空）。 */
export function useSiteKey(): string {
  return useContext(SiteKeyContext);
}

/** 从全局站点范围中提取当前选中的单站 site_key；未选单站（全部 / 站点组）时返回空字符串。 */
export function singleSiteKey(scope?: SiteScope): string {
  return scope?.kind === "site" ? scope.id.trim() : "";
}

/** 为站点级请求路径附加或覆盖 site_key 查询参数；siteKey 为空时原样返回。 */
export function withSiteKey(path: string, siteKey: string): string {
  const key = siteKey.trim();
  if (!key) return path;
  const qIndex = path.indexOf("?");
  if (qIndex === -1) return `${path}?site_key=${encodeURIComponent(key)}`;
  const base = path.slice(0, qIndex);
  const params = new URLSearchParams(path.slice(qIndex + 1));
  params.set("site_key", key);
  return `${base}?${params.toString()}`;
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

/**
 * 统一拦截非单站范围：
 * - 非单站（全部 / 站点组）时仅渲染选站空态，不挂载子内容（零请求）；
 * - 单站时提供 siteKey 上下文并以 key={siteKey} 隔离/重置页面状态。
 */
export function SiteScopeGate({
  siteScope,
  feature,
  wrapEmpty = false,
  children,
}: {
  siteScope?: SiteScope;
  feature: string;
  wrapEmpty?: boolean;
  children: (siteKey: string) => ReactNode;
}) {
  const siteKey = singleSiteKey(siteScope);
  if (!siteKey) {
    return wrapEmpty ? (
      <WorkspaceContent>
        <SiteScopeEmptyState feature={feature} />
      </WorkspaceContent>
    ) : (
      <SiteScopeEmptyState feature={feature} />
    );
  }
  return (
    <SiteKeyContext.Provider key={siteKey} value={siteKey}>
      {children(siteKey)}
    </SiteKeyContext.Provider>
  );
}
