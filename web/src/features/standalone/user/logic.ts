// Pure domain logic for standalone end-user workbench pages.
// Zero React, DOM, or browser-global dependencies so Node unit tests import directly.
import type {StandaloneConfig} from "../../../schemas/common";
import type {StandalonePageID} from "../../../app/route-tables";
import {
  buildStandaloneUserNav,
  filterStandaloneNavSections,
  type StandaloneNavSection,
} from "../../../app/standalone-nav";
import {moneyMicros, parseUsdToMicros} from "../../../lib/money";

export const IMPLEMENTED_USER_NAV_IDS: ReadonlySet<string> = new Set([
  "dashboard",
  "keys",
  "usage",
  "model-plaza",
  "available-channels",
  "subscriptions",
  "redeem",
  "profile",
  "mcp-settings",
]);

export const DEFERRED_USER_PAGES: ReadonlySet<StandalonePageID> = new Set([
  "purchase",
  "orders",
  "payment-qrcode",
  "payment-result",
  "payment-stripe",
  "payment-airwallex",
  "payment-stripe-popup",
  "affiliate",
  "batch-image",
  "docs-batch-image",
  "custom",
  "monitor",
]);

/**
 * Builds the end-user sidebar navigation for the current release:
 * - Honors /api/config.features.* and backend_mode_enabled (fail closed when missing/false).
 * - Hides deferred routes (no "建设中" entries in navigation).
 * - Prunes empty section headings automatically.
 */
export function buildImplementedStandaloneUserNav(
  config: Partial<StandaloneConfig> | null | undefined,
): StandaloneNavSection[] {
  const raw = buildStandaloneUserNav(config);
  return filterStandaloneNavSections(
    raw.map(section => ({
      ...section,
      items: section.items.map(item => ({
        ...item,
        visible: item.visible && IMPLEMENTED_USER_NAV_IDS.has(item.id),
      })),
    })),
  );
}

export type UserRouteAccess = "render" | "feature_disabled" | "deferred";

/**
 * Evaluates whether a standalone user route should render, show disabled state, or deferred state.
 */
export function checkUserRouteAccess(
  page: StandalonePageID | "ui-gallery",
  config: Partial<StandaloneConfig> | null | undefined,
): UserRouteAccess {
  if (page === "ui-gallery") return "deferred";
  if (DEFERRED_USER_PAGES.has(page)) return "deferred";
  const features = config?.features;
  const backendMode = Boolean(config?.backend_mode_enabled);
  switch (page) {
    case "keys":
      return backendMode ? "feature_disabled" : "render";
    case "subscriptions":
      return features?.subscription ? "render" : "feature_disabled";
    case "available-channels":
      return features?.available_channels ? "render" : "feature_disabled";
    case "model-plaza":
      return features?.model_plaza ? "render" : "feature_disabled";
    case "mcp-settings":
    case "mcp-authorize":
      return features?.mcp ? "render" : "feature_disabled";
    case "dashboard":
    case "usage":
    case "redeem":
    case "profile":
      return "render";
    default:
      return "deferred";
  }
}

const USER_ERROR_TEXT: Readonly<Record<string, string>> = {
  invalid_request: "请求参数不正确，请检查输入后重试。",
  invalid_input: "输入内容格式不正确，请检查后重试。",
  json_required: "请求格式不正确，请刷新页面后重试。",
  invalid_upstream: "站点返回数据异常，请稍后重试。",
  upstream_unavailable: "站点服务暂时不可用，请稍后重试。",
  official_unavailable: "站点服务暂时不可用，请稍后重试。",
  service_unavailable: "服务暂时不可用，请稍后重试。",
  invalid_response: "响应数据格式异常，请稍后重试。",
  sign_in_required: "登录状态已过期，请重新登录。",
  csrf_invalid: "页面状态已失效，请刷新后重试。",
  not_allowed: "当前站点未开放此操作或无权限执行。",
  not_found: "未找到对应记录。",
  conflict: "操作与当前状态冲突，请刷新后重试。",
  operation_rejected: "站点拒绝了本次操作，请检查输入或状态。",
  rate_limited: "请求过于频繁，请稍后再试。",
  invalid_credentials: "当前密码不正确。",
  totp_invalid: "动态验证码不正确，请重新输入。",
  challenge_expired: "验证已过期，请重新发起。",
  account_disabled: "当前账号已被停用，请联系管理员。",
  official_confirmation_required: "请先完成二次验证。",
  totp_required: "此操作需要验证器 6 位动态码。",
  totp_setup_required: "管理员读写授权需要先绑定验证器，请前往个人资料与安全页开启两步验证。",
};

/**
 * Translates known backend error codes into plain Chinese messages.
 * Unknown codes return "未知" rather than leaking raw codes or falling back to 0.
 */
export function formatUserErrorCode(code: string | null | undefined): string {
  if (typeof code !== "string" || !code.trim()) return "未知";
  const key = code.trim();
  return Object.hasOwn(USER_ERROR_TEXT, key) ? USER_ERROR_TEXT[key] : "未知";
}

export function formatUserError(error: unknown): string {
  if (error && typeof error === "object") {
    const record = error as {code?: unknown; message?: unknown};
    if (typeof record.code === "string" && record.code.trim()) {
      const mapped = formatUserErrorCode(record.code);
      if (mapped !== "未知") return mapped;
    }
    if (typeof record.message === "string" && record.message.trim()) {
      return record.message.trim();
    }
  }
  if (typeof error === "string" && error.trim()) {
    return error.trim();
  }
  return "未知";
}

const USER_STATUS_TEXT: Readonly<Record<string, string>> = {
  active: "正常",
  inactive: "已停用",
  disabled: "已停用",
  expired: "已过期",
  quota_exhausted: "额度耗尽",
  revoked: "已撤销",
  used: "已使用",
  unused: "未使用",
  pending: "待处理",
  suspended: "已暂停",
};

export function formatUserStatusLabel(status: string | null | undefined): string {
  if (typeof status !== "string" || !status.trim()) return "未知";
  const key = status.trim().toLowerCase();
  return Object.hasOwn(USER_STATUS_TEXT, key) ? USER_STATUS_TEXT[key] : "未知";
}

const REDEEM_TYPE_TEXT: Readonly<Record<string, string>> = {
  balance: "余额",
  admin_balance: "管理员调整余额",
  affiliate_balance: "返利转入余额",
  concurrency: "并发额度",
  admin_concurrency: "管理员调整并发",
  subscription: "订阅",
  invitation: "邀请码",
  payment: "支付履约",
  payment_balance: "支付充值",
  payment_subscription: "支付订阅",
};

export function formatRedeemTypeLabel(type: string | null | undefined): string {
  if (typeof type !== "string" || !type.trim()) return "未知";
  const key = type.trim().toLowerCase();
  return Object.hasOwn(REDEEM_TYPE_TEXT, key) ? REDEEM_TYPE_TEXT[key] : "未知";
}

export function formatRedeemAmount(item: {
  type: string;
  value_micros?: number | null;
  quantity?: number | null;
  validity_days?: number | null;
}): string {
  const key = typeof item.type === "string" ? item.type.trim().toLowerCase() : "";
  if (key === "concurrency" || key === "admin_concurrency") {
    if (item.quantity == null || !Number.isFinite(item.quantity)) return "未知";
    const qty = Math.trunc(item.quantity);
    return qty >= 0 ? `+${qty} 并发` : `${qty} 并发`;
  }
  if (key === "subscription" || key === "payment_subscription") {
    if (item.validity_days != null && item.validity_days > 0) return `${item.validity_days} 天`;
    if (item.quantity != null && Number.isFinite(item.quantity) && item.quantity > 0) return `${Math.trunc(item.quantity)} 天`;
    return "未知";
  }
  if (key === "invitation") {
    return "注册资格";
  }
  if (item.value_micros != null) {
    return moneyMicros(item.value_micros);
  }
  if (item.quantity != null && Number.isFinite(item.quantity)) {
    return String(Math.trunc(item.quantity));
  }
  return "未知";
}

const SUBSCRIPTION_TYPE_TEXT: Readonly<Record<string, string>> = {
  standard: "按量计费",
  subscription: "订阅",
};

export function formatSubscriptionTypeLabel(type: string | null | undefined): string {
  if (typeof type !== "string" || !type.trim()) return "未知";
  const key = type.trim().toLowerCase();
  return Object.hasOwn(SUBSCRIPTION_TYPE_TEXT, key) ? SUBSCRIPTION_TYPE_TEXT[key] : "未知";
}

/**
 * Formats integer counts/tokens safely; returns "未知" for missing/invalid values.
 */
export function formatUserCount(value: number | null | undefined): string {
  if (typeof value !== "number" || !Number.isFinite(value)) return "未知";
  return Math.trunc(value).toLocaleString("zh-CN");
}

/**
 * In-memory one-time reveal state for newly created API key plaintext.
 * Closing or resetting immediately wipes the plaintext from memory.
 */
export type KeyRevealState =
  | {open: false; key: null; name: ""; keyMasked: ""}
  | {open: true; key: string; name: string; keyMasked: string};

export const INITIAL_KEY_REVEAL_STATE: KeyRevealState = {
  open: false,
  key: null,
  name: "",
  keyMasked: "",
};

export type KeyRevealEvent =
  | {type: "reveal"; key: string; name: string; keyMasked: string}
  | {type: "close"}
  | {type: "reset"};

export function reduceKeyRevealState(
  _state: KeyRevealState,
  event: KeyRevealEvent,
): KeyRevealState {
  if (event.type === "reveal") {
    const trimmed = typeof event.key === "string" ? event.key.trim() : "";
    if (!trimmed) return INITIAL_KEY_REVEAL_STATE;
    return {
      open: true,
      key: trimmed,
      name: event.name,
      keyMasked: event.keyMasked,
    };
  }
  return INITIAL_KEY_REVEAL_STATE;
}

export type TotpQrDisplayKind =
  | {kind: "image"; src: string}
  | {kind: "otpauth"; value: string}
  | {kind: "invalid"};

/**
 * Validates and classifies the server-provided qr_code_url from POST /api/user/totp/setup.
 * Displays safe image URLs directly and otpauth:// URIs as QR codes without ever generating secrets on the client.
 */
export function classifyTotpQrUrl(raw: string | null | undefined): TotpQrDisplayKind {
  if (typeof raw !== "string") return {kind: "invalid"};
  const trimmed = raw.trim();
  if (!trimmed) return {kind: "invalid"};
  if (/^data:image\/(?:png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=\s]+$/i.test(trimmed)) {
    return {kind: "image", src: trimmed};
  }
  if (/^otpauth:\/\/totp\/.+$/i.test(trimmed)) {
    return {kind: "otpauth", value: trimmed};
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "https:" || parsed.protocol === "http:") {
      return {kind: "image", src: parsed.toString()};
    }
  } catch {
    return {kind: "invalid"};
  }
  return {kind: "invalid"};
}

export function buildTotpProofPayload(
  method: "email" | "password",
  proof: {password?: string; emailCode?: string},
): {email_code: string} | {password: string} {
  if (method === "email") {
    const code = (proof.emailCode ?? "").trim();
    if (!/^\d{6}$/.test(code)) {
      throw new Error("请输入 6 位邮箱验证码。");
    }
    return {email_code: code};
  }
  const password = proof.password ?? "";
  if (!password) {
    throw new Error("请输入当前密码。");
  }
  return {password};
}

export function countUnreadAnnouncements(
  items: readonly {read_at?: string | null}[] | null | undefined,
): number {
  if (!Array.isArray(items)) return 0;
  let count = 0;
  for (const item of items) {
    if (!item?.read_at) count += 1;
  }
  return count;
}

export function localIsoDate(offsetDays = 0, now = new Date()): string {
  const d = new Date(now.getTime());
  d.setDate(d.getDate() + offsetDays);
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

export type UsageFilterParams = {
  startDate?: string;
  endDate?: string;
  apiKeyId?: string;
  groupId?: string;
  model?: string;
  pageSize?: number;
  granularity?: string;
};

export function buildUsageQuery(filters: UsageFilterParams): string {
  const params = new URLSearchParams();
  if (filters.startDate?.trim()) params.set("start_date", filters.startDate.trim());
  if (filters.endDate?.trim()) params.set("end_date", filters.endDate.trim());
  if (filters.apiKeyId?.trim()) params.set("api_key_id", filters.apiKeyId.trim());
  if (filters.groupId?.trim()) params.set("group_id", filters.groupId.trim());
  if (filters.model?.trim()) params.set("model", filters.model.trim());
  if (filters.pageSize && Number.isFinite(filters.pageSize) && filters.pageSize > 0) {
    params.set("page_size", String(Math.trunc(filters.pageSize)));
  }
  if (filters.granularity?.trim()) params.set("granularity", filters.granularity.trim());
  const qs = params.toString();
  return qs ? `?${qs}` : "";
}

function parseNonNegativeMicros(raw: string, label: string): number | undefined {
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  const micros = parseUsdToMicros(trimmed, false);
  if (micros === null) {
    throw new Error(`${label}必须为大于或等于 0 的有效金额（最多 6 位小数）。`);
  }
  return micros;
}

function parseNonNegativeInt(raw: string, label: string): number | undefined {
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (!/^\d+$/.test(trimmed)) {
    throw new Error(`${label}必须为非负整数。`);
  }
  const num = Number(trimmed);
  if (!Number.isSafeInteger(num) || num < 0) {
    throw new Error(`${label}超出有效范围。`);
  }
  return num;
}

export type KeyCreateFormDraft = {
  name: string;
  groupId: string;
  customKey: string;
  quota: string;
  expiresInDays: string;
  ipWhitelist: string[];
  ipBlacklist: string[];
  rateLimit5h: string;
  rateLimit1d: string;
  rateLimit7d: string;
};

/**
 * Strictly builds POST /api/user/keys payload matching userproxy ReqFields allowlist.
 */
export function buildCreateKeyPayload(draft: KeyCreateFormDraft): Record<string, unknown> {
  const name = draft.name.trim();
  if (!name) throw new Error("请输入密钥名称。");
  const payload: Record<string, unknown> = {
    name,
    group_id: draft.groupId.trim() ? draft.groupId.trim() : null,
    ip_whitelist: draft.ipWhitelist,
    ip_blacklist: draft.ipBlacklist,
  };
  if (draft.customKey.trim()) payload.custom_key = draft.customKey.trim();
  const quotaMicros = parseNonNegativeMicros(draft.quota, "额度上限");
  if (quotaMicros !== undefined) payload.quota_micros = quotaMicros;
  const expiresInDays = parseNonNegativeInt(draft.expiresInDays, "有效天数");
  if (expiresInDays !== undefined && expiresInDays > 0) payload.expires_in_days = expiresInDays;
  const rl5h = parseNonNegativeMicros(draft.rateLimit5h, "5 小时限速");
  if (rl5h !== undefined) payload.rate_limit_5h_micros = rl5h;
  const rl1d = parseNonNegativeMicros(draft.rateLimit1d, "1 天限速");
  if (rl1d !== undefined) payload.rate_limit_1d_micros = rl1d;
  const rl7d = parseNonNegativeMicros(draft.rateLimit7d, "7 天限速");
  if (rl7d !== undefined) payload.rate_limit_7d_micros = rl7d;
  return payload;
}

export type KeyEditFormDraft = {
  name: string;
  groupId: string;
  status: string;
  quota: string;
  resetQuota: boolean;
  expiresAt: string;
  ipWhitelist: string[];
  ipBlacklist: string[];
  rateLimit5h: string;
  rateLimit1d: string;
  rateLimit7d: string;
  resetRateLimitUsage: boolean;
};

/**
 * Strictly builds PUT /api/user/keys/{key_id} payload matching userproxy ReqFields allowlist.
 * Never includes plaintext "key".
 */
export function buildUpdateKeyPayload(draft: KeyEditFormDraft): Record<string, unknown> {
  const name = draft.name.trim();
  if (!name) throw new Error("请输入密钥名称。");
  const status = draft.status === "inactive" ? "inactive" : "active";
  let expiresAt: string | null = null;
  if (draft.expiresAt.trim()) {
    const parsed = new Date(draft.expiresAt.trim());
    if (!Number.isFinite(parsed.getTime())) {
      throw new Error("过期时间格式无效。");
    }
    expiresAt = parsed.toISOString();
  }
  const payload: Record<string, unknown> = {
    name,
    group_id: draft.groupId.trim() ? draft.groupId.trim() : null,
    status,
    quota_micros: parseNonNegativeMicros(draft.quota, "额度上限") ?? 0,
    expires_at: expiresAt,
    ip_whitelist: draft.ipWhitelist,
    ip_blacklist: draft.ipBlacklist,
    rate_limit_5h_micros: parseNonNegativeMicros(draft.rateLimit5h, "5 小时限速") ?? 0,
    rate_limit_1d_micros: parseNonNegativeMicros(draft.rateLimit1d, "1 天限速") ?? 0,
    rate_limit_7d_micros: parseNonNegativeMicros(draft.rateLimit7d, "7 天限速") ?? 0,
  };
  if (draft.resetQuota) payload.reset_quota = true;
  if (draft.resetRateLimitUsage) payload.reset_rate_limit_usage = true;
  return payload;
}

/**
 * Strictly builds PUT /api/user/profile payload matching userproxy ReqFields allowlist.
 */
export function buildUpdateProfilePayload(draft: {
  username: string;
  avatarUrl: string;
  balanceNotifyEnabled: boolean;
  balanceNotifyThreshold: string;
}): Record<string, unknown> {
  const avatar = draft.avatarUrl.trim();
  if (avatar) {
    let valid = false;
    try {
      const parsed = new URL(avatar);
      valid = parsed.protocol === "https:" || parsed.protocol === "http:";
    } catch {
      valid = false;
    }
    if (!valid) {
      throw new Error("头像地址必须为有效的 http(s) 链接。");
    }
  }
  const threshold = parseNonNegativeMicros(draft.balanceNotifyThreshold, "余额提醒阈值");
  return {
    username: draft.username.trim(),
    avatar_url: avatar,
    balance_notify_enabled: draft.balanceNotifyEnabled,
    balance_notify_threshold_micros: threshold ?? null,
  };
}
