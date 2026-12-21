import {canOperatorAny, canOperatorAt, type SessionInfo} from "../schemas/auth";
import type {LegacyWorkspaceID} from "./route-tables";

export type PermissionPageID = LegacyWorkspaceID | "users" | "gateway-plugins";

export type WriteActionScope = "site" | "global";

export type WriteActionRule = {
  readonly action: string;
  readonly scope: WriteActionScope;
};

export type PagePermissionRule =
  | {
      readonly kind: "public";
      readonly writeActions: Readonly<Record<string, WriteActionRule>>;
    }
  | {
      readonly kind: "global";
      readonly action: string;
      readonly description: string;
      readonly writeActions: Readonly<Record<string, WriteActionRule>>;
    }
  | {
      readonly kind: "any";
      readonly actions: readonly string[];
      readonly description: string;
      readonly writeActions: Readonly<Record<string, WriteActionRule>>;
    }
  | {
      readonly kind: "site";
      readonly actions: readonly string[];
      readonly description: string;
      readonly writeActions: Readonly<Record<string, WriteActionRule>>;
    };

export type PageAccess = {
  readonly canRead: boolean;
  readonly can: (writeKey: string) => boolean;
};

/**
 * Single source of truth for page read & write permissions matched against backend
 * handler checks and exported fixture internal/platform/testdata/page_write_actions.json.
 *
 * - Standalone sessions: official admin acts as site owner (ADR 0015), non-admin is denied.
 * - Center sessions:
 *   - Read rules enforce page entry ("public" | "global" | "any" | "site").
 *   - Write rules enforce every mutating control by declared writeKey -> {action, scope}.
 */
export const PAGE_PERMISSIONS: Readonly<Record<PermissionPageID, PagePermissionRule>> = {
  patrol: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少渠道健康查看权限（pool.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "pool.write", scope: "site"},
    },
  },
  usage: {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少用量分析查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      cleanup: {action: "site.write", scope: "site"},
      backfill: {action: "site.write", scope: "site"},
    },
  },
  accounts: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少上游账号查看权限（pool.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "pool.write", scope: "site"},
      ledger_write: {action: "pool.write", scope: "site"},
      ledger_settings: {action: "system.settings", scope: "global"},
    },
  },
  groups: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少调度分组查看权限（pool.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "pool.write", scope: "site"},
    },
  },
  proxies: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少代理节点查看权限（pool.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "pool.write", scope: "site"},
    },
  },
  codes: {
    kind: "site",
    actions: ["user.read", "code.issue"],
    description: "当前账号缺少卡密与优惠权限（user.read 或 code.issue）。如需查阅，请联系站长调整授权。",
    writeActions: {
      admin_write: {action: "grant.manage", scope: "global"},
      issue: {action: "code.issue", scope: "site"},
      promo_write: {action: "site.write", scope: "site"},
    },
  },
  plugins: {
    kind: "global",
    action: "system.settings",
    description: "内置模块配置仅限拥有系统设置权限（system.settings）的账号访问。",
    writeActions: {
      write: {action: "system.settings", scope: "global"},
    },
  },
  "gateway-plugins": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少网关插件查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "site.write", scope: "site"},
    },
  },
  "manage-announcements": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少站点公告查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "site.write", scope: "site"},
    },
  },
  "audit-logs": {
    kind: "any",
    actions: ["audit.read"],
    description: "当前账号缺少操作审计查看权限（audit.read）。如需查阅，请联系站长调整授权。",
    writeActions: {},
  },
  backups: {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少备份与恢复查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "site.write", scope: "site"},
    },
  },
  "payment-orders": {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少支付订单查看权限（user.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "user.write", scope: "site"},
    },
  },
  "risk-control": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少风控与审计查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "site.write", scope: "site"},
    },
  },
  subscriptions: {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少订阅查看权限（user.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "user.write", scope: "site"},
    },
  },
  users: {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少用户查看权限（user.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "user.write", scope: "site"},
    },
  },
  channels: {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少渠道定价查看权限（pool.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "pool.write", scope: "site"},
    },
  },
  "upstream-rules": {
    kind: "site",
    actions: ["pool.read"],
    description: "当前账号缺少上游规则查看权限（pool.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "pool.write", scope: "site"},
    },
  },
  affiliates: {
    kind: "site",
    actions: ["user.read"],
    description: "当前账号缺少推广返利查看权限（user.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "user.write", scope: "site"},
    },
  },
  "site-settings": {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少站点设置查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "site.write", scope: "site"},
      panel_update: {action: "system.settings", scope: "global"},
      ledger_settings: {action: "system.settings", scope: "global"},
    },
  },
  settings: {
    kind: "public",
    writeActions: {},
  },
  ops: {
    kind: "site",
    actions: ["site.read"],
    description: "当前账号缺少运维监控查看权限（site.read）。如需查阅，请联系站长调整授权。",
    writeActions: {
      write: {action: "site.write", scope: "site"},
    },
  },
};

export function canActionAt(
  session: SessionInfo | null | undefined,
  action: string,
  siteKey = "",
): boolean {
  if (!session || !action) return false;
  if (session.mode === "standalone") {
    return session.official_role === "admin";
  }
  return canOperatorAt(session, action, siteKey);
}

export function canActionAny(
  session: SessionInfo | null | undefined,
  action: string,
): boolean {
  if (!session || !action) return false;
  if (session.mode === "standalone") {
    return session.official_role === "admin";
  }
  return canOperatorAny(session, action);
}

export function canAccessPage(
  session: SessionInfo | null | undefined,
  pageId: PermissionPageID,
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

export function canPageAction(
  session: SessionInfo | null | undefined,
  pageId: PermissionPageID,
  writeKey: string,
  siteKey = "",
): boolean {
  const rule = PAGE_PERMISSIONS[pageId];
  if (!rule || !session) return false;
  const writeRule = rule.writeActions[writeKey];
  if (!writeRule) return false;
  if (session.mode === "standalone") {
    return session.official_role === "admin";
  }
  if (writeRule.scope === "global") {
    return canOperatorAt(session, writeRule.action, "");
  }
  if (!siteKey) return false;
  return canOperatorAt(session, writeRule.action, siteKey);
}

export function getPageAccess(
  session: SessionInfo | null | undefined,
  pageId: PermissionPageID,
  siteKey = "",
): PageAccess {
  return {
    canRead: canAccessPage(session, pageId, siteKey),
    can: (writeKey: string) => canPageAction(session, pageId, writeKey, siteKey),
  };
}

export function pageNoPermissionDescription(pageId: PermissionPageID): string {
  const rule = PAGE_PERMISSIONS[pageId];
  if (!rule || rule.kind === "public") {
    return "当前账号没有访问此页面的权限。";
  }
  return rule.description;
}
