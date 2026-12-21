// Pure shared route-to-component mapping for center legacy admin pages and standalone admin pages.
// Zero React or DOM imports so Node unit tests verify every route is exhaustively mapped.
import type {PermissionPageID} from "./page-permissions";

import {
  STANDALONE_ADMIN_PATHS,
  STANDALONE_REDIRECTS,
  type LegacyWorkspaceID,
  type StandaloneAdminPageID,
  type WorkspaceID,
} from "./route-tables";
export type AdminComponentID =
  | "overview"
  | "users"
  | "ops"
  | "patrol"
  | "usage"
  | "accounts"
  | "groups"
  | "proxies"
  | "codes"
  | "promo-codes"
  | "plugins"
  | "settings"
  | "manage-announcements"
  | "audit-logs"
  | "risk-control"
  | "prompt-audit"
  | "backups"
  | "payment-orders"
  | "orders-dashboard"
  | "orders-plans"
  | "subscriptions"
  | "channels"
  | "channel-monitor"
  | "upstream-rules"
  | "affiliates"
  | "site-settings";

export type CenterAdminEntry = {
  readonly component: AdminComponentID;
  readonly permissionPage: PermissionPageID;
  readonly feature: string;
  readonly requiresSiteScope: boolean;
};

export type StandaloneAdminAffiliateView = "invites" | "rebates" | "transfers";

export type StandaloneAdminEntry =
  | {readonly kind: "redirect"; readonly to: string}
  | {
      readonly kind: "page";
      readonly component: AdminComponentID;
      readonly feature: string;
      readonly requiresSiteScope: boolean;
      readonly defaultAffiliateView?: StandaloneAdminAffiliateView;
    }
  | {
      readonly kind: "unimplemented";
      readonly feature: string;
      readonly reason: string;
    };

/**
 * Center-console mapping for all LegacyWorkspaceID routes.
 */
export const CENTER_ADMIN_ROUTE_MAP: Readonly<Record<LegacyWorkspaceID, CenterAdminEntry>> = {
  patrol: {component: "patrol", permissionPage: "patrol", feature: "渠道健康", requiresSiteScope: false},
  usage: {component: "usage", permissionPage: "usage", feature: "用量分析", requiresSiteScope: true},
  accounts: {component: "accounts", permissionPage: "accounts", feature: "旧上游账号", requiresSiteScope: true},
  groups: {component: "groups", permissionPage: "groups", feature: "旧调度分组", requiresSiteScope: true},
  proxies: {component: "proxies", permissionPage: "proxies", feature: "代理节点", requiresSiteScope: true},
  codes: {component: "codes", permissionPage: "codes", feature: "卡密与优惠", requiresSiteScope: true},
  plugins: {component: "plugins", permissionPage: "gateway-plugins", feature: "网关插件", requiresSiteScope: true},
  settings: {component: "settings", permissionPage: "settings", feature: "账户设置", requiresSiteScope: false},
  "manage-announcements": {component: "manage-announcements", permissionPage: "manage-announcements", feature: "站点公告", requiresSiteScope: true},
  "audit-logs": {component: "audit-logs", permissionPage: "audit-logs", feature: "操作审计", requiresSiteScope: false},
  "risk-control": {component: "risk-control", permissionPage: "risk-control", feature: "风控与审计", requiresSiteScope: true},
  backups: {component: "backups", permissionPage: "backups", feature: "备份与数据管理", requiresSiteScope: true},
  "payment-orders": {component: "payment-orders", permissionPage: "payment-orders", feature: "支付订单", requiresSiteScope: true},
  subscriptions: {component: "subscriptions", permissionPage: "subscriptions", feature: "订阅", requiresSiteScope: true},
  channels: {component: "channels", permissionPage: "channels", feature: "渠道定价", requiresSiteScope: true},
  "upstream-rules": {component: "upstream-rules", permissionPage: "upstream-rules", feature: "上游规则", requiresSiteScope: true},
  affiliates: {component: "affiliates", permissionPage: "affiliates", feature: "推广返利", requiresSiteScope: true},
  "site-settings": {component: "site-settings", permissionPage: "site-settings", feature: "站点设置", requiresSiteScope: false},
  ops: {component: "ops", permissionPage: "ops", feature: "运维监控", requiresSiteScope: false},
};

/**
 * Standalone admin mapping covering every official Sub2API admin route (ADR 0015).
 * Every entry maps to a redirect, a reused center component, or an explicit unimplemented state.
 */
export const STANDALONE_ADMIN_ROUTE_MAP: Readonly<Record<StandaloneAdminPageID, StandaloneAdminEntry>> = {
  "admin-root": {kind: "redirect", to: STANDALONE_REDIRECTS[STANDALONE_ADMIN_PATHS["admin-root"]]},
  "admin-dashboard": {kind: "page", component: "overview", feature: "仪表盘", requiresSiteScope: true},
  "admin-ops": {kind: "page", component: "ops", feature: "运维监控", requiresSiteScope: true},
  "admin-audit-logs": {kind: "page", component: "audit-logs", feature: "审计日志", requiresSiteScope: true},
  "admin-users": {kind: "page", component: "users", feature: "用户管理", requiresSiteScope: true},
  "admin-groups": {kind: "page", component: "groups", feature: "调度分组", requiresSiteScope: true},
  "admin-channels": {kind: "redirect", to: STANDALONE_REDIRECTS[STANDALONE_ADMIN_PATHS["admin-channels"]]},
  "admin-channels-pricing": {kind: "page", component: "channels", feature: "渠道定价", requiresSiteScope: true},
  "admin-channels-monitor": {kind: "page", component: "channel-monitor", feature: "渠道监控", requiresSiteScope: true},
  "admin-subscriptions": {kind: "page", component: "subscriptions", feature: "订阅管理", requiresSiteScope: true},
  "admin-accounts": {kind: "page", component: "accounts", feature: "上游账号", requiresSiteScope: true},
  "admin-plugins": {kind: "page", component: "plugins", feature: "插件管理", requiresSiteScope: true},
  "admin-announcements": {kind: "page", component: "manage-announcements", feature: "站点公告", requiresSiteScope: true},
  "admin-proxies": {kind: "page", component: "proxies", feature: "代理节点", requiresSiteScope: true},
  "admin-redeem": {kind: "page", component: "codes", feature: "卡密管理", requiresSiteScope: true},
  "admin-promo-codes": {kind: "page", component: "promo-codes", feature: "优惠码", requiresSiteScope: true},
  "admin-settings": {kind: "page", component: "site-settings", feature: "系统设置", requiresSiteScope: true},
  "admin-risk-control": {kind: "page", component: "risk-control", feature: "风控管理", requiresSiteScope: true},
  "admin-prompt-audit": {kind: "page", component: "prompt-audit", feature: "提示词审计", requiresSiteScope: true},
  "admin-usage": {kind: "page", component: "usage", feature: "用量记录", requiresSiteScope: true},
  "admin-affiliates": {kind: "redirect", to: STANDALONE_REDIRECTS[STANDALONE_ADMIN_PATHS["admin-affiliates"]]},
  "admin-affiliates-invites": {
    kind: "page",
    component: "affiliates",
    feature: "邀请记录",
    requiresSiteScope: true,
    defaultAffiliateView: "invites",
  },
  "admin-affiliates-rebates": {
    kind: "page",
    component: "affiliates",
    feature: "返利记录",
    requiresSiteScope: true,
    defaultAffiliateView: "rebates",
  },
  "admin-affiliates-transfers": {
    kind: "page",
    component: "affiliates",
    feature: "返利划转",
    requiresSiteScope: true,
    defaultAffiliateView: "transfers",
  },
  "admin-orders-dashboard": {kind: "page", component: "orders-dashboard", feature: "订单仪表盘", requiresSiteScope: true},
  "admin-orders": {kind: "page", component: "payment-orders", feature: "订单列表", requiresSiteScope: true},
  "admin-orders-plans": {kind: "page", component: "orders-plans", feature: "套餐配置", requiresSiteScope: true},
  "admin-backups": {kind: "page", component: "backups", feature: "备份与数据管理", requiresSiteScope: true},
};

/**
 * Translates internal center WorkspaceID navigation calls into standalone admin paths
 * so reused center feature pages never jump to end-user or missing multi-site routes.
 */
export function resolveStandaloneAdminPath(
  page: WorkspaceID,
  params?: Readonly<Record<string, string | number | undefined | null>>,
): string {
  switch (page) {
    case "overview":
      return STANDALONE_ADMIN_PATHS["admin-dashboard"];
    case "users":
      return STANDALONE_ADMIN_PATHS["admin-users"];
    case "usage":
      return STANDALONE_ADMIN_PATHS["admin-usage"];
    case "patrol":
      return STANDALONE_ADMIN_PATHS["admin-channels-monitor"];
    case "channels":
      return STANDALONE_ADMIN_PATHS["admin-channels-pricing"];
    case "affiliates": {
      const view = params?.view;
      if (view === "rebates") return STANDALONE_ADMIN_PATHS["admin-affiliates-rebates"];
      if (view === "transfers") return STANDALONE_ADMIN_PATHS["admin-affiliates-transfers"];
      return STANDALONE_ADMIN_PATHS["admin-affiliates-invites"];
    }
    case "accounts":
      return STANDALONE_ADMIN_PATHS["admin-accounts"];
    case "groups":
      return STANDALONE_ADMIN_PATHS["admin-groups"];
    case "proxies":
      return STANDALONE_ADMIN_PATHS["admin-proxies"];
    case "codes":
      return STANDALONE_ADMIN_PATHS["admin-redeem"];
    case "plugins":
      return STANDALONE_ADMIN_PATHS["admin-plugins"];
    case "manage-announcements":
      return STANDALONE_ADMIN_PATHS["admin-announcements"];
    case "audit-logs":
      return STANDALONE_ADMIN_PATHS["admin-audit-logs"];
    case "risk-control":
      return STANDALONE_ADMIN_PATHS["admin-risk-control"];
    case "payment-orders":
      return STANDALONE_ADMIN_PATHS["admin-orders"];
    case "subscriptions":
      return STANDALONE_ADMIN_PATHS["admin-subscriptions"];
    case "site-settings":
      return STANDALONE_ADMIN_PATHS["admin-settings"];
    case "ops":
      return STANDALONE_ADMIN_PATHS["admin-ops"];
    case "settings":
      return "/profile";
    case "backups":
      return STANDALONE_ADMIN_PATHS["admin-backups"];
    case "sites":
    case "supply":
    case "account":
    case "jobs":
    case "upgrade":
    case "system":
    case "upstream-rules":
      return STANDALONE_ADMIN_PATHS["admin-dashboard"];
  }
}

export function getStandaloneUnimplementedPages(): StandaloneAdminPageID[] {
  return (Object.entries(STANDALONE_ADMIN_ROUTE_MAP) as [StandaloneAdminPageID, StandaloneAdminEntry][])
    .filter(([, entry]) => entry.kind === "unimplemented")
    .map(([id]) => id);
}
