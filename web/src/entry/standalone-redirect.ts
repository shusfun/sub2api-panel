import type {SessionInfo, StandaloneConfig} from "../schemas";
import {
  STANDALONE_ADMIN_PATHS,
  STANDALONE_USER_PATHS,
  type StandaloneRouteMatch,
} from "../app/route-tables";
import {
  canViewPublicRoute,
  resolvePostAuthDestination,
  sanitizeInternalRedirect,
} from "../features/standalone/auth/logic";

const AUTH_ONLY_PAGES: ReadonlySet<StandaloneRouteMatch["page"]> = new Set([
  "login",
  "register",
  "email-verify",
  "forgot-password",
  "reset-password",
  "setup",
  "auth-callback",
  "auth-oauth-callback",
  "auth-linuxdo-callback",
  "auth-wechat-callback",
  "auth-dingtalk-callback",
  "auth-dingtalk-email-completion",
  "auth-oidc-callback",
]);

export function resolveStandaloneRedirect({
  matched,
  active,
  config,
  pathname,
  search,
  hash,
}: {
  matched: StandaloneRouteMatch | undefined;
  active: SessionInfo | null | undefined;
  config: StandaloneConfig;
  pathname: string;
  search: string;
  hash: string;
}): string | undefined {
  if (!matched || active === undefined) return undefined;
  const standaloneSession = active && active.mode === "standalone" ? active : null;
  if (matched.page === "root") {
    if (standaloneSession) {
      if (standaloneSession.official_role === "admin") {
        return STANDALONE_ADMIN_PATHS["admin-dashboard"];
      }
      return config.backend_mode_enabled ? STANDALONE_USER_PATHS.dashboard : "/home";
    }
    if (active === null) {
      return config.backend_mode_enabled ? "/login" : "/home";
    }
  }
  if (matched.redirectTo) {
    return matched.redirectTo + search + hash;
  }
  if (standaloneSession) {
    if (AUTH_ONLY_PAGES.has(matched.page)) {
      const redirectParam = new URLSearchParams(search).get("redirect");
      return resolvePostAuthDestination(standaloneSession.official_role, redirectParam);
    }
    if (matched.page === "home") {
      const homeAccess = canViewPublicRoute("home", config, true, standaloneSession.official_role);
      if (!homeAccess.allowed && homeAccess.reason === "backend_mode_redirect") {
        return STANDALONE_USER_PATHS.dashboard;
      }
    }
    return undefined;
  }
  if (active === null) {
    if (matched.page === "home") {
      const homeAccess = canViewPublicRoute("home", config, false);
      if (!homeAccess.allowed && homeAccess.reason === "backend_mode_redirect") {
        return "/login";
      }
    }
    if (matched.area === "user" || matched.area === "admin") {
      const safeBack = sanitizeInternalRedirect(pathname + search);
      return safeBack ? `/login?redirect=${encodeURIComponent(safeBack)}` : "/login";
    }
  }
  return undefined;
}
