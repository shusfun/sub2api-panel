import {useCallback, useMemo} from "react";
import {entityHref, getNavigationMode, navigatePath, withQuery, type EntityKind, type RouteParams} from "@/lib/navigation";
import {useLocation} from "@/lib/use-location";
import {fleetSegmentID} from "@/schemas/fleet-id";
import type {FleetPeriod} from "@/schemas/fleet-overview";
import type {SiteScope} from "@/ui";
import {resolveStandaloneAdminPath} from "./admin-page-map";
import {
  CENTER_PUBLIC_PATHS,
  CENTER_WORKSPACE_PATHS,
  LEGACY_ENTITY_ID,
  customSlugFromPath,
  type FleetPageID,
  type LegacyWorkspaceID,
  type PublicPageID,
  type WorkspaceID,
} from "./route-tables";

export {entityHref, navigatePath, type EntityKind};
export * from "./route-tables";

const FLEET_PAGES: readonly FleetPageID[] = [
  "overview", "sites", "users", "supply", "account", "jobs", "upgrade", "system",
];

const LEGACY_PAGES: readonly LegacyWorkspaceID[] = [
  "patrol", "usage", "accounts", "groups", "proxies", "codes",
  "plugins", "settings", "manage-announcements", "audit-logs", "risk-control",
  "backups", "payment-orders", "subscriptions", "channels", "upstream-rules",
  "affiliates", "site-settings", "ops",
];

const ALL_PAGES: readonly WorkspaceID[] = [...FLEET_PAGES, ...LEGACY_PAGES];

const legacyEntityRoutes = new Set<WorkspaceID>(["accounts", "groups", "proxies"]);

function safeDecode(raw: string): string | undefined {
  try {
    const decoded = decodeURIComponent(raw);
    return fleetSegmentID.test(decoded) ? decoded : undefined;
  } catch {
    return undefined;
  }
}

export function customPageSlug(path = location.pathname) {
  return customSlugFromPath(path);
}

export function resolvePublicRoute(pathname = location.pathname, search = location.search): {
  page: PublicPageID | "workspace" | "missing" | "ui-gallery";
  params: URLSearchParams;
} {
  if (pathname === "/_ui") return {page: "ui-gallery", params: new URLSearchParams(search)};
  const page = (Object.keys(CENTER_PUBLIC_PATHS) as PublicPageID[]).find(id => CENTER_PUBLIC_PATHS[id] === pathname);
  return {
    page: page ?? ((matchWorkspace(pathname) || customPageSlug(pathname)) ? "workspace" : "missing"),
    params: new URLSearchParams(search),
  };
}

export function navigatePublic(page: PublicPageID, params?: RouteParams) {
  navigatePath(withQuery(CENTER_PUBLIC_PATHS[page], params));
}

export type MatchedRoute = {
  page: WorkspaceID;
  siteKey?: string;
  accountId?: string;
  userId?: string;
  legacyId?: string;
};

function matchWorkspace(path: string): MatchedRoute | undefined {
  if (path === "/" || path === "") return {page: "overview"};

  if (path === "/sites") return {page: "sites"};
  if (path.startsWith("/sites/")) {
    const raw = path.slice("/sites/".length);
    if (!raw.includes("/")) {
      const siteKey = safeDecode(raw);
      if (siteKey) return {page: "sites", siteKey};
    }
    return undefined;
  }

  if (path === "/users") return {page: "users"};
  if (path.startsWith("/users/")) {
    const rest = path.slice("/users/".length).split("/");
    if (rest.length === 2) {
      const siteKey = safeDecode(rest[0]);
      const rawUid = safeDecode(rest[1]);
      if (siteKey && rawUid && LEGACY_ENTITY_ID.test(rawUid) && Number.isSafeInteger(Number(rawUid))) {
        return {page: "users", siteKey, userId: rawUid};
      }
    }
    return undefined;
  }

  if (path === "/supply/accounts" || path.startsWith("/supply/accounts/")) {
    const rest = path.slice("/supply/accounts/".length).split("/");
    if (rest.length === 2) {
      const siteKey = safeDecode(rest[0]);
      const accountId = safeDecode(rest[1]);
      if (siteKey && accountId) return {page: "account", siteKey, accountId};
    }
    return undefined;
  }

  for (const page of ALL_PAGES) {
    if (page === "overview" || page === "sites" || page === "account") continue;
    const base = CENTER_WORKSPACE_PATHS[page];
    if (path === base) return {page};
    if (!legacyEntityRoutes.has(page) || !path.startsWith(base + "/")) continue;
    const id = path.slice(base.length + 1);
    if (LEGACY_ENTITY_ID.test(id) && Number.isSafeInteger(Number(id))) return {page, legacyId: id};
  }
  return undefined;
}

function readRoute(url: string) {
  const {pathname, search} = new URL(url, location.origin);
  const match = matchWorkspace(pathname);
  const page: WorkspaceID = match?.page ?? "overview";
  const params = new URLSearchParams(search);
  const siteKey = match?.siteKey;
  const accountId = match?.accountId;
  const userId = match?.userId;
  if (match?.legacyId) {
    params.set(page === "accounts" ? "detail" : "inspect", match.legacyId);
  }
  return {page, siteKey, accountId, userId, params, queryString: params.toString(), forbidden: false};
}

export function readSiteScope(params: URLSearchParams): SiteScope {
  const site = params.get("site")?.trim();
  if (site) return {kind: "site", id: site};
  const tag = params.get("tag")?.trim();
  if (tag) return {kind: "group", id: tag};
  return {kind: "all"};
}

export function readFleetPeriod(params: URLSearchParams): FleetPeriod {
  const raw = params.get("period");
  if (raw === "today" || raw === "7d" || raw === "30d" || raw === "month") return raw;
  return "7d";
}

export function buildScopeParams(scope: SiteScope, period?: FleetPeriod): RouteParams {
  const next: RouteParams = {};
  if (scope.kind === "site") next.site = scope.id;
  else if (scope.kind === "group") next.tag = scope.id;
  if (period && period !== "7d") next.period = period;
  return next;
}

export function buildHref(
  page: WorkspaceID,
  params?: RouteParams,
  options?: {siteKey?: string; accountId?: string; userId?: string},
): string {
  const query = {...params};
  const standalone = getNavigationMode() === "standalone";
  if (!standalone && page === "sites" && options?.siteKey) {
    return withQuery(`/sites/${encodeURIComponent(options.siteKey)}`, query);
  }
  if (!standalone && page === "users" && options?.siteKey && options?.userId) {
    return withQuery(`/users/${encodeURIComponent(options.siteKey)}/${encodeURIComponent(options.userId)}`, query);
  }
  if (standalone && page === "users" && options?.userId) {
    delete query.site;
    delete query.tag;
    return withQuery(`/admin/users/${encodeURIComponent(options.userId)}`, query);
  }
  if (!standalone && page === "account" && options?.siteKey && options?.accountId) {
    return withQuery(`/supply/accounts/${encodeURIComponent(options.siteKey)}/${encodeURIComponent(options.accountId)}`, query);
  }
  const entityParam = page === "accounts" ? "detail" : "inspect";
  const id = String(query[entityParam] ?? "");
  let path = standalone ? resolveStandaloneAdminPath(page, query) : CENTER_WORKSPACE_PATHS[page];
  if (standalone) {
    delete query.site;
    delete query.tag;
    if (page === "affiliates" && (query.view === "invites" || query.view === "rebates" || query.view === "transfers")) {
      delete query.view;
    }
  }
  if (legacyEntityRoutes.has(page) && LEGACY_ENTITY_ID.test(id) && Number.isSafeInteger(Number(id))) {
    path += "/" + id;
    delete query[entityParam];
  }
  return withQuery(path, query);
}

export function buildScopedHref(page: WorkspaceID, currentParams: URLSearchParams, extra?: RouteParams, options?: {siteKey?: string; accountId?: string; userId?: string}): string {
  const merged: RouteParams = {};
  const scope = readSiteScope(currentParams);
  if (scope.kind === "site") merged.site = scope.id;
  else if (scope.kind === "group") merged.tag = scope.id;
  const period = currentParams.get("period");
  if (period && (period === "today" || period === "30d" || period === "month")) {
    merged.period = period;
  }
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (v === undefined || v === null || String(v) === "") delete merged[k];
      else merged[k] = v;
    }
  }
  return buildHref(page, merged, options);
}

export function navigateTo(page: WorkspaceID, params?: RouteParams, replace = false) {
  navigatePath(buildHref(page, params), replace);
}

export function navigateSiteDetail(siteKey: string, currentParams: URLSearchParams, tab?: string, replace = false) {
  const extra: RouteParams = {};
  if (tab && tab !== "overview") extra.tab = tab;
  navigatePath(buildScopedHref("sites", currentParams, extra, {siteKey}), replace);
}

export function interceptWorkspaceLinks(event: MouseEvent) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  const anchor = event.target instanceof Element ? event.target.closest("a[href]") : null;
  if (!(anchor instanceof HTMLAnchorElement) || anchor.target || anchor.hasAttribute("download")) return;
  const url = new URL(anchor.href);
  if (url.origin !== location.origin || url.hash) return;
  if (!matchWorkspace(url.pathname) && !customPageSlug(url.pathname) && url.pathname !== CENTER_PUBLIC_PATHS.login) return;
  event.preventDefault();
  navigatePath(url.pathname + url.search);
}

export function interceptStandaloneLinks(event: MouseEvent) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  const anchor = event.target instanceof Element ? event.target.closest("a[href]") : null;
  if (!(anchor instanceof HTMLAnchorElement) || anchor.target || anchor.hasAttribute("download")) return;
  const url = new URL(anchor.href);
  if (url.origin !== location.origin || url.hash) return;
  event.preventDefault();
  navigatePath(url.pathname + url.search);
}

export function useRoute() {
  const locationKey = useLocation();
  const state = useMemo(() => readRoute(locationKey), [locationKey]);

  const setParams = useCallback((updates: Record<string, string | number | undefined | null>, replace = true) => {
    const current = readRoute(location.pathname + location.search);
    const merged: Record<string, string> = {};
    current.params.forEach((v, k) => { merged[k] = v; });
    for (const [k, v] of Object.entries(updates)) {
      if (v === undefined || v === null || String(v) === "") {
        delete merged[k];
      } else {
        merged[k] = String(v);
      }
    }
    navigatePath(buildHref(current.page, merged, {siteKey: current.siteKey, accountId: current.accountId, userId: current.userId}), replace);
  }, []);

  const setScope = useCallback((next: SiteScope) => {
    setParams({
      site: next.kind === "site" ? next.id : undefined,
      tag: next.kind === "group" ? next.id : undefined,
    }, true);
  }, [setParams]);

  const setPeriod = useCallback((next: FleetPeriod) => {
    setParams({period: next === "7d" ? undefined : next}, true);
  }, [setParams]);

  return {...state, setParams, setScope, setPeriod};
}
