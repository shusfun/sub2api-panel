// Pure navigation builders for standalone mode (admin & end-user shells).
// Zero React or icon-library imports so Node unit tests can assert switch visibility directly.
import type {StandaloneConfig} from "../schemas/common";
import {SLUG_PATTERN, STANDALONE_ADMIN_PATHS, STANDALONE_PUBLIC_PATHS, STANDALONE_USER_PATHS} from "./route-tables";

export type StandaloneNavIconKey =
  | "dashboard"
  | "ops"
  | "usage"
  | "users"
  | "subscriptions"
  | "orders-dashboard"
  | "orders"
  | "plans"
  | "redeem"
  | "promo"
  | "affiliates"
  | "groups"
  | "accounts"
  | "pricing"
  | "monitor"
  | "proxies"
  | "plugins"
  | "announcements"
  | "risk"
  | "prompt-audit"
  | "audit-logs"
  | "settings"
  | "keys"
  | "batch-image"
  | "model-plaza"
  | "available-channels"
  | "purchase"
  | "profile"
  | "mcp"
  | "backups"
  | "custom";

export type StandaloneNavItem = {
  id: string;
  label: string;
  href: string;
  icon: StandaloneNavIconKey;
  visible: boolean;
  matchPaths?: readonly string[];
};

export type StandaloneNavSection = {
  id: string;
  label?: string;
  items: readonly StandaloneNavItem[];
};

export type StandaloneUserNavOptions = {
  /** Group-level capability; not present in /api/config so defaults to false (hidden). */
  allowBatchImage?: boolean;
};

export function filterStandaloneNavSections(
  sections: readonly StandaloneNavSection[],
): StandaloneNavSection[] {
  return sections
    .map(section => ({
      ...section,
      items: section.items.filter(item => item.visible),
    }))
    .filter(section => section.items.length > 0);
}

/**
 * Builds end-user navigation matching skeleton/enduser.html.
 * Every switch-gated item fails closed (hidden when missing or false).
 */
export function buildStandaloneUserNav(
  config: Partial<StandaloneConfig> | null | undefined,
  options?: StandaloneUserNavOptions,
): StandaloneNavSection[] {
  const features = config?.features;
  const backendMode = Boolean(config?.backend_mode_enabled);
  const allowBatchImage = Boolean(options?.allowBatchImage);

  const rawCustom = Array.isArray(config?.custom_menu_items) ? config.custom_menu_items : [];
  const seenSlugs = new Set<string>();
  const customItems: StandaloneNavItem[] = rawCustom
    .filter(item => {
      if (!item || typeof item.label !== "string" || !item.label.trim()) return false;
      const slug = typeof item.page_slug === "string" ? item.page_slug.trim() : "";
      if (!SLUG_PATTERN.test(slug) || seenSlugs.has(slug)) return false;
      const vis = item.visibility ?? "";
      if (vis !== "" && vis !== "user") return false;
      seenSlugs.add(slug);
      return true;
    })
    .slice()
    .sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0))
    .map(item => ({
      id: `custom-${item.page_slug}`,
      label: item.label.trim(),
      href: `/custom/${encodeURIComponent(item.page_slug.trim())}`,
      icon: "custom",
      visible: true,
    }));

  const sections: StandaloneNavSection[] = [
    {
      id: "main",
      items: [
        {id: "dashboard", label: "仪表盘", href: STANDALONE_USER_PATHS.dashboard, icon: "dashboard", visible: true},
        {id: "keys", label: "我的密钥", href: STANDALONE_USER_PATHS.keys, icon: "keys", visible: !backendMode},
        {id: "usage", label: "用量明细", href: STANDALONE_USER_PATHS.usage, icon: "usage", visible: true},
        {
          id: "batch-image",
          label: "批量生图",
          href: STANDALONE_USER_PATHS["batch-image"],
          icon: "batch-image",
          visible: !backendMode && allowBatchImage,
          matchPaths: [STANDALONE_USER_PATHS["docs-batch-image"]],
        },
      ],
    },
    {
      id: "discover",
      label: "发现",
      items: [
        {
          id: "model-plaza",
          label: "模型广场",
          href: STANDALONE_PUBLIC_PATHS["model-plaza"],
          icon: "model-plaza",
          visible: Boolean(features?.model_plaza),
        },
        {
          id: "available-channels",
          label: "可用渠道",
          href: STANDALONE_USER_PATHS["available-channels"],
          icon: "available-channels",
          visible: Boolean(features?.available_channels),
        },
        {
          id: "monitor",
          label: "渠道监控",
          href: STANDALONE_USER_PATHS.monitor,
          icon: "monitor",
          visible: Boolean(features?.channel_monitor),
        },
      ],
    },
    {
      id: "account",
      label: "账户",
      items: [
        {
          id: "purchase",
          label: "购买与订单",
          href: STANDALONE_USER_PATHS.purchase,
          icon: "purchase",
          visible: Boolean(features?.payment),
          matchPaths: [
            STANDALONE_USER_PATHS.orders,
            STANDALONE_USER_PATHS["payment-qrcode"],
            STANDALONE_USER_PATHS["payment-result"],
            STANDALONE_USER_PATHS["payment-stripe"],
            STANDALONE_USER_PATHS["payment-airwallex"],
            STANDALONE_USER_PATHS["payment-stripe-popup"],
          ],
        },
        {
          id: "subscriptions",
          label: "订阅",
          href: STANDALONE_USER_PATHS.subscriptions,
          icon: "subscriptions",
          visible: Boolean(features?.subscription),
        },
        {id: "redeem", label: "卡密兑换", href: STANDALONE_USER_PATHS.redeem, icon: "redeem", visible: true},
        {
          id: "affiliate",
          label: "邀请返利",
          href: STANDALONE_USER_PATHS.affiliate,
          icon: "affiliates",
          visible: Boolean(features?.affiliate),
        },
        {id: "profile", label: "个人资料与安全", href: STANDALONE_USER_PATHS.profile, icon: "profile", visible: true},
        {
          id: "mcp-settings",
          label: "MCP 连接",
          href: STANDALONE_USER_PATHS["mcp-settings"],
          icon: "mcp",
          visible: Boolean(features?.mcp),
        },
      ],
    },
  ];

  if (customItems.length > 0) {
    sections.push({id: "custom", label: "扩展", items: customItems});
  }

  return filterStandaloneNavSections(sections);
}

/**
 * Builds standalone admin navigation from the official Sub2API admin route table (r2-report 3.1).
 * Multi-site entries (/sites, /jobs, /upgrade, /supply, /users, /system) are strictly excluded.
 */
export function buildStandaloneAdminNav(): StandaloneNavSection[] {
  return filterStandaloneNavSections([
    {
      id: "overview",
      label: "概览",
      items: [
        {
          id: "admin-dashboard",
          label: "仪表盘",
          href: STANDALONE_ADMIN_PATHS["admin-dashboard"],
          icon: "dashboard",
          visible: true,
          matchPaths: [STANDALONE_ADMIN_PATHS["admin-root"]],
        },
        {id: "admin-ops", label: "运维监控", href: STANDALONE_ADMIN_PATHS["admin-ops"], icon: "ops", visible: true},
        {id: "admin-usage", label: "用量记录", href: STANDALONE_ADMIN_PATHS["admin-usage"], icon: "usage", visible: true},
      ],
    },
    {
      id: "users-billing",
      label: "用户与计费",
      items: [
        {id: "admin-users", label: "用户管理", href: STANDALONE_ADMIN_PATHS["admin-users"], icon: "users", visible: true},
        {id: "admin-subscriptions", label: "订阅管理", href: STANDALONE_ADMIN_PATHS["admin-subscriptions"], icon: "subscriptions", visible: true},
        {id: "admin-orders-dashboard", label: "订单仪表盘", href: STANDALONE_ADMIN_PATHS["admin-orders-dashboard"], icon: "orders-dashboard", visible: true},
        {id: "admin-orders", label: "订单列表", href: STANDALONE_ADMIN_PATHS["admin-orders"], icon: "orders", visible: true},
        {id: "admin-orders-plans", label: "套餐配置", href: STANDALONE_ADMIN_PATHS["admin-orders-plans"], icon: "plans", visible: true},
        {id: "admin-redeem", label: "卡密管理", href: STANDALONE_ADMIN_PATHS["admin-redeem"], icon: "redeem", visible: true},
        {id: "admin-promo-codes", label: "优惠码", href: STANDALONE_ADMIN_PATHS["admin-promo-codes"], icon: "promo", visible: true},
        {
          id: "admin-affiliates-invites",
          label: "邀请记录",
          href: STANDALONE_ADMIN_PATHS["admin-affiliates-invites"],
          icon: "affiliates",
          visible: true,
          matchPaths: [STANDALONE_ADMIN_PATHS["admin-affiliates"]],
        },
        {id: "admin-affiliates-rebates", label: "返利记录", href: STANDALONE_ADMIN_PATHS["admin-affiliates-rebates"], icon: "affiliates", visible: true},
        {id: "admin-affiliates-transfers", label: "返利划转", href: STANDALONE_ADMIN_PATHS["admin-affiliates-transfers"], icon: "affiliates", visible: true},
      ],
    },
    {
      id: "channels-resources",
      label: "渠道与资源",
      items: [
        {id: "admin-groups", label: "调度分组", href: STANDALONE_ADMIN_PATHS["admin-groups"], icon: "groups", visible: true},
        {id: "admin-accounts", label: "上游账号", href: STANDALONE_ADMIN_PATHS["admin-accounts"], icon: "accounts", visible: true},
        {
          id: "admin-channels-pricing",
          label: "渠道定价",
          href: STANDALONE_ADMIN_PATHS["admin-channels-pricing"],
          icon: "pricing",
          visible: true,
          matchPaths: [STANDALONE_ADMIN_PATHS["admin-channels"]],
        },
        {id: "admin-channels-monitor", label: "渠道监控", href: STANDALONE_ADMIN_PATHS["admin-channels-monitor"], icon: "monitor", visible: true},
        {id: "admin-proxies", label: "代理节点", href: STANDALONE_ADMIN_PATHS["admin-proxies"], icon: "proxies", visible: true},
        {id: "admin-plugins", label: "插件管理", href: STANDALONE_ADMIN_PATHS["admin-plugins"], icon: "plugins", visible: true},
      ],
    },
    {
      id: "security-settings",
      label: "安全与设置",
      items: [
        {id: "admin-announcements", label: "站点公告", href: STANDALONE_ADMIN_PATHS["admin-announcements"], icon: "announcements", visible: true},
        {id: "admin-risk-control", label: "风控管理", href: STANDALONE_ADMIN_PATHS["admin-risk-control"], icon: "risk", visible: true},
        {id: "admin-prompt-audit", label: "提示词审计", href: STANDALONE_ADMIN_PATHS["admin-prompt-audit"], icon: "prompt-audit", visible: true},
        {id: "admin-audit-logs", label: "审计日志", href: STANDALONE_ADMIN_PATHS["admin-audit-logs"], icon: "audit-logs", visible: true},
        {id: "admin-backups", label: "备份与数据管理", href: STANDALONE_ADMIN_PATHS["admin-backups"], icon: "backups", visible: true},
        {id: "admin-settings", label: "系统设置", href: STANDALONE_ADMIN_PATHS["admin-settings"], icon: "settings", visible: true},
      ],
    },
  ]);
}

export function isNavItemActive(item: StandaloneNavItem, pathname: string): boolean {
  if (pathname === item.href) return true;
  if (item.matchPaths?.includes(pathname)) return true;
  if (item.id === "admin-accounts" || item.id === "admin-groups" || item.id === "admin-proxies" || item.id === "admin-users") {
    return pathname.startsWith(item.href + "/");
  }
  return false;
}
