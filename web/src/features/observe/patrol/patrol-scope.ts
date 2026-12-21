// Pure helpers for site-scoped patrol requests and permission checks.
// Zero React or DOM imports so Node unit tests verify behavior directly.
import {getPageAccess} from "../../../app/page-permissions";
import type {SessionInfo} from "../../../schemas/auth";

export type PatrolSiteScope =
  | {readonly kind: "all"}
  | {readonly kind: "group"; readonly id: string}
  | {readonly kind: "site"; readonly id: string};

export type PatrolSiteOption = {
  readonly site_key: string;
  readonly name: string;
};

const RELATIVE_URL_ORIGIN = "http://panel.local";

function setQueryParam(path: string, key: string, value: string): string {
  if (!path) return path;
  const trimmed = value.trim();
  const url = new URL(path, RELATIVE_URL_ORIGIN);
  if (trimmed) url.searchParams.set(key, trimmed);
  else url.searchParams.delete(key);
  if (!path.startsWith("/")) {
    const clean = url.pathname.startsWith("/") ? url.pathname.slice(1) : url.pathname;
    return `${clean}${url.search}${url.hash}`;
  }
  return `${url.pathname}${url.search}${url.hash}`;
}

export function patrolSingleSiteKey(scope?: PatrolSiteScope, fixedSiteKey?: string): string {
  const fixed = fixedSiteKey?.trim() ?? "";
  if (fixed) return fixed;
  if (scope?.kind === "site") return scope.id.trim();
  return "";
}

export function buildPatrolPath(path: string, scope?: PatrolSiteScope, fixedSiteKey?: string): string {
  const single = patrolSingleSiteKey(scope, fixedSiteKey);
  if (single) {
    return setQueryParam(path, "site_key", single);
  }
  if (scope?.kind === "group" && scope.id.trim()) {
    return setQueryParam(path, "tag", scope.id.trim());
  }
  return path;
}

export function canWritePatrolAtSite(session: SessionInfo | null | undefined, siteKey: string): boolean {
  const key = siteKey.trim();
  if (!session || !key) return false;
  return getPageAccess(session, "patrol", key).can("write");
}

export function listWritablePatrolSites(
  session: SessionInfo | null | undefined,
  sites: readonly PatrolSiteOption[],
): PatrolSiteOption[] {
  if (!session) return [];
  return sites.filter(site => canWritePatrolAtSite(session, site.site_key));
}

export function formatPatrolSiteLabel(siteKey: string, siteName?: string, sites?: readonly PatrolSiteOption[]): string {
  const cleanName = siteName?.trim();
  if (cleanName) return cleanName;
  const matched = sites?.find(s => s.site_key === siteKey);
  if (matched?.name?.trim()) return matched.name.trim();
  return siteKey || "未知站点";
}
