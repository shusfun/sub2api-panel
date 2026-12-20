import {canOperatorAny, canOperatorAt, type SessionInfo} from "../schemas/auth";
import type {LegacyWorkspaceID} from "./route-tables";

export type PagePermissionRule =
  | {readonly kind: "public"}
  | {readonly kind: "global"; readonly action: string; readonly description: string}
  | {readonly kind: "any"; readonly actions: readonly string[]; readonly description: string}
  | {readonly kind: "site"; readonly actions: readonly string[]; readonly description: string};

/**
 * Page access rules matched against backend handler checks
 * (internal/server/* CheckAccess / CanAny / ResolveSiteID).
 *
 * - Standalone sessions: official admin acts as site owner (ADR 0015), non-admin is denied.
 * - Center sessions:
 *   - "public": any authenticated operator may view.
 *   - "global": requires canOperatorAt(session, action, "").
 *   - "any": requires at least one action via canOperatorAny(session, action).
 *   - "site": when a specific siteKey is selected, requires at least one action
 *     via canOperatorAt(session, action, siteKey); when no site is selected yet
 *     (all/group scope), requires at least one action via canOperatorAny so users
 *     without any grant see NoPermissionState immediately instead of SiteScopeGate.
 */
export const PAGE_PERMISSIONS: Readonly<Record<LegacyWorkspaceID, PagePermissionRule>> = {
  patrol: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少渠道健康查看权限（pool.read）。如需查阅，请联系站长调整授权。",
  },
  usage: {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少用量分析查看权限（site.read）。如需查阅，请联系站长调整授权。",
  },
  accounts: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少上游账号查看权限（pool.read）。如需查阅，请联系站长调整授权。",
  },
  groups: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少调度分组查看权限（pool.read）。如需查阅，请联系站长调整授权。",
  },
  proxies: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少代理节点查看权限（pool.read）。如需查阅，请联系站长调整授权。",
  },
  codes: {
    kind: "site",
    actions: ["user.read", "code.issue"],
    description: "当前账号缺少卡密与优惠权限（user.read 或 code.issue）。如需查阅，请联系站长调整授权。",
  },
  plugins: {
    kind: "global",
    action: "system.settings",
    description: "内置插件配置仅限拥有系统设置权限（system.settings）的账号访问。",
  },
  "manage-announcements": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少站点公告查看权限（site.read）。如需查阅，请联系站长调整授权。",
  },
  "audit-logs": {
    kind: "any",
    actions: ["audit.read"],
    description: "当前账号缺少操作审计查看权限（audit.read）。如需查阅，请联系站长调整授权。",
  },
  backups: {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少备份与恢复查看权限（site.read）。如需查阅，请联系站长调整授权。",
  },
  "payment-orders": {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少支付订单查看权限（user.read）。如需查阅，请联系站长调整授权。",
  },
  "risk-control": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少风控与审计查看权限（site.read）。如需查阅，请联系站长调整授权。",
  },
  subscriptions: {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少订阅查看权限（user.read）。如需查阅，请联系站长调整授权。",
  },
  channels: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少渠道定价查看权限（pool.read）。如需查阅，请联系站长调整授权。",
  },
  "upstream-rules": {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少上游规则查看权限（pool.read）。如需查阅，请联系站长调整授权。",
  },
  affiliates: {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少推广返利查看权限（user.read）。如需查阅，请联系站长调整授权。",
  },
  "site-settings": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少站点设置查看权限（site.read）。如需查阅，请联系站长调整授权。",
  },
  settings: {
    kind: "public",
  },
};

export function canAccessPage(
  session: SessionInfo | null | undefined,
  pageId: LegacyWorkspaceID,
  siteKey = "",
): boolean {
  const rule = PAGE_PERMISSIONS[pageId];
  if (!rule || !session) return false;
  if (session.mode === "standalone") {
    return session.official_role === "admin";
  }
  if (rule.kind === "public") return true;
  if (rule.kind === "global") {
    return canOperatorAt(session, rule.action, "");
  }
  if (rule.kind === "any") {
    return rule.actions.some(action => canOperatorAny(session, action));
  }
  if (siteKey) {
    return rule.actions.some(action => canOperatorAt(session, action, siteKey));
  }
  return rule.actions.some(action => canOperatorAny(session, action));
}

export function pageNoPermissionDescription(pageId: LegacyWorkspaceID): string {
  const rule = PAGE_PERMISSIONS[pageId];
  if (!rule || rule.kind === "public") {
    return "当前账号没有访问此页面的权限。";
  }
  return rule.description;
}
