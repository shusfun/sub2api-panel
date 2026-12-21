// Pure route tables for center (multi-site console) and standalone (single-site full takeover).
// Kept React- and DOM-free so both Go TestArchGuard and Node unit tests verify exact sync.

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
  | "site-settings"
  | "ops";

export type WorkspaceID = FleetPageID | LegacyWorkspaceID;
export type PublicPageID = "login";

export const CENTER_PUBLIC_PATHS: Record<PublicPageID, string> = {
  login: "/login",
};

export const CENTER_WORKSPACE_PATHS: Record<WorkspaceID, string> = {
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
  ops: "/admin/ops",
};

export type StandalonePublicPageID =
  | "setup"
  | "home"
  | "login"
  | "register"
  | "email-verify"
  | "forgot-password"
  | "reset-password"
  | "auth-callback"
  | "auth-oauth-callback"
  | "auth-linuxdo-callback"
  | "auth-wechat-callback"
  | "auth-wechat-payment-callback"
  | "auth-dingtalk-callback"
  | "auth-dingtalk-email-completion"
  | "auth-oidc-callback"
  | "key-usage"
  | "model-plaza";

export type StandaloneUserPageID =
  | "root"
  | "dashboard"
  | "keys"
  | "batch-image"
  | "docs-batch-image"
  | "usage"
  | "redeem"
  | "affiliate"
  | "available-channels"
  | "profile"
  | "subscriptions"
  | "purchase"
  | "orders"
  | "payment-qrcode"
  | "payment-result"
  | "payment-stripe"
  | "payment-airwallex"
  | "payment-stripe-popup"
  | "monitor"
  | "mcp-settings"
  | "mcp-authorize";

export type StandaloneAdminPageID =
  | "admin-root"
  | "admin-dashboard"
  | "admin-ops"
  | "admin-audit-logs"
  | "admin-users"
  | "admin-groups"
  | "admin-channels"
  | "admin-channels-pricing"
  | "admin-channels-monitor"
  | "admin-subscriptions"
  | "admin-accounts"
  | "admin-plugins"
  | "admin-announcements"
  | "admin-proxies"
  | "admin-redeem"
  | "admin-promo-codes"
  | "admin-settings"
  | "admin-risk-control"
  | "admin-prompt-audit"
  | "admin-usage"
  | "admin-affiliates"
  | "admin-affiliates-invites"
  | "admin-affiliates-rebates"
  | "admin-affiliates-transfers"
  | "admin-orders-dashboard"
  | "admin-orders"
  | "admin-orders-plans"
  | "admin-backups";

export type StandaloneDynamicPageID = "legal" | "custom";
export type StandalonePageID =
  | StandalonePublicPageID
  | StandaloneUserPageID
  | StandaloneAdminPageID
  | StandaloneDynamicPageID;

export const STANDALONE_PUBLIC_PATHS: Record<StandalonePublicPageID, string> = {
  setup: "/setup",
  home: "/home",
  login: "/login",
  register: "/register",
  "email-verify": "/email-verify",
  "forgot-password": "/forgot-password",
  "reset-password": "/reset-password",
  "auth-callback": "/auth/callback",
  "auth-oauth-callback": "/auth/oauth/callback",
  "auth-linuxdo-callback": "/auth/linuxdo/callback",
  "auth-wechat-callback": "/auth/wechat/callback",
  "auth-wechat-payment-callback": "/auth/wechat/payment/callback",
  "auth-dingtalk-callback": "/auth/dingtalk/callback",
  "auth-dingtalk-email-completion": "/auth/dingtalk/email-completion",
  "auth-oidc-callback": "/auth/oidc/callback",
  "key-usage": "/key-usage",
  "model-plaza": "/model-plaza",
};

export const STANDALONE_USER_PATHS: Record<StandaloneUserPageID, string> = {
  root: "/",
  dashboard: "/dashboard",
  keys: "/keys",
  "batch-image": "/batch-image",
  "docs-batch-image": "/docs/batch-image",
  usage: "/usage",
  redeem: "/redeem",
  affiliate: "/affiliate",
  "available-channels": "/available-channels",
  profile: "/profile",
  subscriptions: "/subscriptions",
  purchase: "/purchase",
  orders: "/orders",
  "payment-qrcode": "/payment/qrcode",
  "payment-result": "/payment/result",
  "payment-stripe": "/payment/stripe",
  "payment-airwallex": "/payment/airwallex",
  "payment-stripe-popup": "/payment/stripe-popup",
  monitor: "/monitor",
  "mcp-settings": "/settings/mcp",
  "mcp-authorize": "/oauth/mcp/authorize",
};

export const STANDALONE_ADMIN_PATHS: Record<StandaloneAdminPageID, string> = {
  "admin-root": "/admin",
  "admin-dashboard": "/admin/dashboard",
  "admin-ops": "/admin/ops",
  "admin-audit-logs": "/admin/audit-logs",
  "admin-users": "/admin/users",
  "admin-groups": "/admin/groups",
  "admin-channels": "/admin/channels",
  "admin-channels-pricing": "/admin/channels/pricing",
  "admin-channels-monitor": "/admin/channels/monitor",
  "admin-subscriptions": "/admin/subscriptions",
  "admin-accounts": "/admin/accounts",
  "admin-plugins": "/admin/plugins",
  "admin-announcements": "/admin/announcements",
  "admin-proxies": "/admin/proxies",
  "admin-redeem": "/admin/redeem",
  "admin-promo-codes": "/admin/promo-codes",
  "admin-settings": "/admin/settings",
  "admin-risk-control": "/admin/risk-control",
  "admin-prompt-audit": "/admin/prompt-audit",
  "admin-usage": "/admin/usage",
  "admin-affiliates": "/admin/affiliates",
  "admin-affiliates-invites": "/admin/affiliates/invites",
  "admin-affiliates-rebates": "/admin/affiliates/rebates",
  "admin-affiliates-transfers": "/admin/affiliates/transfers",
  "admin-orders-dashboard": "/admin/orders/dashboard",
  "admin-orders": "/admin/orders",
  "admin-orders-plans": "/admin/orders/plans",
  "admin-backups": "/admin/backups",
};

export const STANDALONE_REDIRECTS: Readonly<Record<string, string>> = {
  "/": "/home",
  "/admin": "/admin/dashboard",
  "/admin/channels": "/admin/channels/pricing",
  "/admin/affiliates": "/admin/affiliates/invites",
  "/auth/oauth/callback": "/auth/callback",
  "/docs/batch-image": "/batch-image",
};

export const STANDALONE_PAGE_TITLES: Record<StandalonePageID, string> = {
  setup: "初始化站点",
  home: "首页",
  login: "登录",
  register: "注册",
  "email-verify": "邮箱验证",
  "forgot-password": "找回密码",
  "reset-password": "重置密码",
  "auth-callback": "第三方登录回调",
  "auth-oauth-callback": "第三方登录回调",
  "auth-linuxdo-callback": "LinuxDo 登录回调",
  "auth-wechat-callback": "微信登录回调",
  "auth-wechat-payment-callback": "微信支付回调",
  "auth-dingtalk-callback": "钉钉登录回调",
  "auth-dingtalk-email-completion": "补全邮箱",
  "auth-oidc-callback": "OIDC 登录回调",
  "key-usage": "密钥用量查询",
  "model-plaza": "模型广场",
  legal: "协议文档",
  root: "首页",
  dashboard: "仪表盘",
  keys: "我的密钥",
  "batch-image": "批量生图",
  "docs-batch-image": "批量生图",
  usage: "用量明细",
  redeem: "卡密兑换",
  affiliate: "邀请返利",
  "available-channels": "可用渠道",
  profile: "个人资料与安全",
  subscriptions: "订阅",
  purchase: "购买与订单",
  orders: "我的订单",
  "payment-qrcode": "扫码支付",
  "payment-result": "支付结果",
  "payment-stripe": "Stripe 支付",
  "payment-airwallex": "Airwallex 支付",
  "payment-stripe-popup": "Stripe 支付窗口",
  custom: "自定义页面",
  monitor: "渠道监控",
  "mcp-settings": "MCP 连接",
  "mcp-authorize": "MCP 授权确认",
  "admin-root": "仪表盘",
  "admin-dashboard": "仪表盘",
  "admin-ops": "运维监控",
  "admin-audit-logs": "审计日志",
  "admin-users": "用户管理",
  "admin-groups": "调度分组",
  "admin-channels": "渠道定价",
  "admin-channels-pricing": "渠道定价",
  "admin-channels-monitor": "渠道监控",
  "admin-subscriptions": "订阅管理",
  "admin-accounts": "上游账号",
  "admin-plugins": "插件管理",
  "admin-announcements": "站点公告",
  "admin-proxies": "代理节点",
  "admin-redeem": "卡密管理",
  "admin-promo-codes": "优惠码",
  "admin-settings": "系统设置",
  "admin-risk-control": "风控管理",
  "admin-prompt-audit": "提示词审计",
  "admin-usage": "用量记录",
  "admin-affiliates": "推广返利",
  "admin-affiliates-invites": "邀请记录",
  "admin-affiliates-rebates": "返利记录",
  "admin-affiliates-transfers": "返利划转",
  "admin-orders-dashboard": "订单仪表盘",
  "admin-orders": "订单列表",
  "admin-orders-plans": "套餐配置",
  "admin-backups": "备份与数据管理",
};

export const SLUG_PATTERN = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}$/;
export const LEGACY_ENTITY_ID = /^[1-9][0-9]{0,15}$/;

export function customSlugFromPath(path: string): string | undefined {
  return /^\/custom\/([a-zA-Z0-9][a-zA-Z0-9_-]{0,79})$/.exec(path)?.[1];
}

export function legalDocIdFromPath(path: string): string | undefined {
  return /^\/legal\/([a-zA-Z0-9][a-zA-Z0-9_-]{0,79})$/.exec(path)?.[1];
}

export type StandaloneRouteArea = "public" | "user" | "admin" | "ui-gallery";

export type StandaloneRouteMatch = {
  area: StandaloneRouteArea;
  page: StandalonePageID | "ui-gallery";
  path: string;
  redirectTo?: string;
  slug?: string;
  entityId?: string;
};

const standalonePublicByPath = new Map<string, StandalonePublicPageID>(
  (Object.entries(STANDALONE_PUBLIC_PATHS) as [StandalonePublicPageID, string][]).map(([id, p]) => [p, id]),
);

const standaloneUserByPath = new Map<string, StandaloneUserPageID>(
  (Object.entries(STANDALONE_USER_PATHS) as [StandaloneUserPageID, string][]).map(([id, p]) => [p, id]),
);

const standaloneAdminByPath = new Map<string, StandaloneAdminPageID>(
  (Object.entries(STANDALONE_ADMIN_PATHS) as [StandaloneAdminPageID, string][]).map(([id, p]) => [p, id]),
);

const STANDALONE_ADMIN_ENTITY_PREFIXES: readonly [string, StandaloneAdminPageID][] = [
  ["/admin/accounts/", "admin-accounts"],
  ["/admin/groups/", "admin-groups"],
  ["/admin/proxies/", "admin-proxies"],
  ["/admin/users/", "admin-users"],
];

export function matchStandaloneRoute(path: string): StandaloneRouteMatch | undefined {
  if (path === "/_ui") {
    return {area: "ui-gallery", page: "ui-gallery", path};
  }
  const pubId = standalonePublicByPath.get(path);
  if (pubId) {
    return {area: "public", page: pubId, path, redirectTo: STANDALONE_REDIRECTS[path]};
  }
  const docId = legalDocIdFromPath(path);
  if (docId) {
    return {area: "public", page: "legal", path, slug: docId};
  }
  const userId = standaloneUserByPath.get(path);
  if (userId) {
    return {area: "user", page: userId, path, redirectTo: STANDALONE_REDIRECTS[path]};
  }
  const customId = customSlugFromPath(path);
  if (customId) {
    return {area: "user", page: "custom", path, slug: customId};
  }
  const adminId = standaloneAdminByPath.get(path);
  if (adminId) {
    return {area: "admin", page: adminId, path, redirectTo: STANDALONE_REDIRECTS[path]};
  }
  for (const [prefix, page] of STANDALONE_ADMIN_ENTITY_PREFIXES) {
    if (!path.startsWith(prefix)) continue;
    const rawId = path.slice(prefix.length);
    if (LEGACY_ENTITY_ID.test(rawId) && Number.isSafeInteger(Number(rawId))) {
      return {area: "admin", page, path, entityId: rawId};
    }
    return undefined;
  }
  return undefined;
}
