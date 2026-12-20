import {startTransition, useCallback, useEffect, useMemo, useState} from "react";
import {entityHref, navigatePath, withQuery, type EntityKind, type RouteParams} from "@/lib/navigation";
import {fleetSegmentID} from "@/schemas/fleet-id";
import type {FleetPeriod} from "@/schemas/fleet-overview";
import type {SiteScope} from "@/ui";

export {entityHref, navigatePath, type EntityKind};

export type FleetPageID =
  | "overview"
  | "sites"
  | "users"
  | "supply"
  | "account"
  | "jobs"
  | "upgrade"
  | "system";

export type LegacyWorkspaceID =
  | "patrol"
  | "usage"
  | "accounts"
  | "groups"
  | "proxies"
  | "codes"
  | "plugins"
  | "settings"
  | "manage-announcements"
  | "audit-logs"
  | "risk-control"
  | "backups"
  | "payment-orders"
  | "subscriptions"
  | "channels"
  | "upstream-rules"
  | "affiliates"
  | "site-settings";

export type WorkspaceID = FleetPageID | LegacyWorkspaceID;

export type PublicPageID = "login";

const FLEET_PAGES: readonly FleetPageID[] = [
  "overview", "sites", "users", "supply", "account", "jobs", "upgrade", "system",
];

const LEGACY_PAGES: readonly LegacyWorkspaceID[] = [
  "patrol", "usage", "accounts", "groups", "proxies", "codes",
  "plugins", "settings", "manage-announcements", "audit-logs", "risk-control",
  "backups", "payment-orders", "subscriptions", "channels", "upstream-rules",
  "affiliates", "site-settings",
];

const ALL_PAGES: readonly WorkspaceID[] = [...FLEET_PAGES, ...LEGACY_PAGES];

const publicPaths: Record<PublicPageID, string> = {
  login: "/login",
};

const workspacePaths: Record<WorkspaceID, string> = {
  overview: "/",
  sites: "/sites",
  users: "/users",
  supply: "/supply",
  account: "/supply/accounts",
  jobs: "/jobs",
  upgrade: "/upgrade",
  system: "/system",
  patrol: "/channels/status",
  usage: "/usage",
  accounts: "/admin/accounts",
  groups: "/admin/groups",
  proxies: "/admin/proxies",
  codes: "/admin/redeem",
  plugins: "/admin/plugins",
  settings: "/settings",
  "manage-announcements": "/admin/announcements",
  "audit-logs": "/admin/audit-logs",
  "risk-control": "/admin/risk-control",
  backups: "/admin/backups",
  "payment-orders": "/admin/orders",
  subscriptions: "/admin/subscriptions",
  channels: "/admin/channels",
  "upstream-rules": "/admin/upstream-rules",
  affiliates: "/admin/affiliates",
  "site-settings": "/admin/settings",
};

const legacyEntityRoutes = new Set<WorkspaceID>(["accounts", "groups", "proxies"]);
const legacyEntityID = /^[1-9][0-9]{0,15}$/;

function safeDecode(raw: string): string | undefined {
  try {
    const decoded = decodeURIComponent(raw);
    return fleetSegmentID.test(decoded) ? decoded : undefined;
  } catch {
    return undefined;
  }
}

export function customPageSlug(path = location.pathname) {
  return /^\/custom\/([a-zA-Z0-9][a-zA-Z0-9_-]{0,79})$/.exec(path)?.[1];
}

export function resolvePublicRoute(): {
  page: PublicPageID | "workspace" | "missing" | "ui-gallery";
  params: URLSearchParams;
} {
  if (location.pathname === "/_ui") return {page: "ui-gallery", params: new URLSearchParams(location.search)};
  const page = (Object.keys(publicPaths) as PublicPageID[]).find(id => publicPaths[id] === location.pathname);
  return {
    page: page ?? ((matchWorkspace(location.pathname) || customPageSlug()) ? "workspace" : "missing"),
    params: new URLSearchParams(location.search),
  };
}

export function navigatePublic(page: PublicPageID, params?: RouteParams) {
  navigatePath(withQuery(publicPaths[page], params));
}

export type MatchedRoute = {
  page: WorkspaceID;
  siteKey?: string;
  accountId?: string;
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
    const base = workspacePaths[page];
    if (path === base) return {page};
    if (!legacyEntityRoutes.has(page) || !path.startsWith(base + "/")) continue;
    const id = path.slice(base.length + 1);
    if (legacyEntityID.test(id) && Number.isSafeInteger(Number(id))) return {page, legacyId: id};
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
  if (match?.legacyId) {
    params.set(page === "accounts" ? "detail" : "inspect", match.legacyId);
  }
  return {page, siteKey, accountId, params, queryString: params.toString(), forbidden: false};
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
  options?: {siteKey?: string; accountId?: string},
): string {
  const query = {...params};
  if (page === "sites" && options?.siteKey) {
    return withQuery(`/sites/${encodeURIComponent(options.siteKey)}`, query);
  }
  if (page === "account" && options?.siteKey && options?.accountId) {
    return withQuery(`/supply/accounts/${encodeURIComponent(options.siteKey)}/${encodeURIComponent(options.accountId)}`, query);
  }
  const entityParam = page === "accounts" ? "detail" : "inspect";
  const id = String(query[entityParam] ?? "");
  let path = workspacePaths[page];
  if (legacyEntityRoutes.has(page) && legacyEntityID.test(id) && Number.isSafeInteger(Number(id))) {
    path += "/" + id;
    delete query[entityParam];
  }
  return withQuery(path, query);
}

export function buildScopedHref(page: WorkspaceID, currentParams: URLSearchParams, extra?: RouteParams, options?: {siteKey?: string; accountId?: string}): string {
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
  if (url.origin !== location.origin || url.hash || (!matchWorkspace(url.pathname) && !customPageSlug(url.pathname))) return;
  event.preventDefault();
  navigatePath(url.pathname + url.search);
}

export function useRoute() {
  const [url, setURL] = useState(() => location.pathname + location.search);
  useEffect(() => {
    const sync = () => startTransition(() => setURL(location.pathname + location.search));
    window.addEventListener("popstate", sync);
    return () => window.removeEventListener("popstate", sync);
  }, []);
  const state = useMemo(() => readRoute(url), [url]);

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
    navigatePath(buildHref(current.page, merged, {siteKey: current.siteKey, accountId: current.accountId}), replace);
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
