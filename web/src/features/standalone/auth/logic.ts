// Pure domain logic for standalone auth and public pages.
// Zero React, DOM, or browser-global dependencies so Node unit tests import directly.
import type {OfficialRole, StandaloneOAuthProvider} from "../../../schemas/auth";
import type {StandaloneCaptcha, StandaloneConfig} from "../../../schemas/common";
import {STANDALONE_ADMIN_PATHS, STANDALONE_USER_PATHS} from "../../../app/route-tables";

export type OAuthProviderOption = {
  id: StandaloneOAuthProvider;
  label: string;
};

export const OAUTH_PROVIDER_LABELS: Readonly<Record<StandaloneOAuthProvider, string>> = {
  linuxdo: "LinuxDo",
  github: "GitHub",
  google: "Google",
  wechat: "微信",
  dingtalk: "钉钉",
  oidc: "OIDC",
};

const OAUTH_PROVIDER_ORDER: readonly StandaloneOAuthProvider[] = [
  "linuxdo",
  "github",
  "google",
  "wechat",
  "dingtalk",
  "oidc",
];

/**
 * Allowlist of OAuth callback query/fragment keys forwarded to POST /api/session/oauth/complete.
 * Aligned with official Sub2API callback flows (code/state + legacy fragment fields).
 */
export const OAUTH_CALLBACK_PAYLOAD_KEYS = new Set<string>([
  "code",
  "state",
  "error",
  "error_description",
  "error_message",
  "redirect",
  "access_token",
  "refresh_token",
  "expires_in",
  "token_type",
  "pending_oauth_token",
  "mode",
  "wechat_bind_existing",
  "bind",
  "email",
]);

const MAX_OAUTH_VALUE_LENGTH = 8192;
const AUTH_ONLY_PATHS = new Set<string>([
  "/login",
  "/register",
  "/email-verify",
  "/forgot-password",
  "/reset-password",
  "/auth/callback",
  "/auth/oauth/callback",
  "/auth/linuxdo/callback",
  "/auth/wechat/callback",
  "/auth/dingtalk/callback",
  "/auth/dingtalk/email-completion",
  "/auth/oidc/callback",
]);

/**
 * Validates that a redirect target is a strictly same-origin relative path starting with "/".
 * Rejects protocol-relative URLs ("//evil"), backslashes, schemes, encoded slashes, and control chars.
 */
export function sanitizeInternalRedirect(raw: string | null | undefined): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed || !trimmed.startsWith("/")) return undefined;
  if (trimmed.startsWith("//") || trimmed.startsWith("/\\")) return undefined;
  if (/[\u0000-\u001f\u007f\\]/.test(trimmed)) return undefined;
  // Reject percent-encoded leading slash or backslash bypasses such as /%2fevil or /%5cevil.
  if (/^\/%(?:2f|5c)/i.test(trimmed)) return undefined;
  try {
    const parsed = new URL(trimmed, "https://standalone.invalid");
    if (parsed.origin !== "https://standalone.invalid") return undefined;
    if (!parsed.pathname.startsWith("/") || parsed.pathname.startsWith("//")) return undefined;
    return parsed.pathname + parsed.search + parsed.hash;
  } catch {
    return undefined;
  }
}

/**
 * Computes the destination after successful authentication or when an authenticated user visits an auth page.
 * Valid internal redirect wins (unless pointing back to an auth page to avoid redirect loops).
 */
export function resolvePostAuthDestination(
  officialRole: OfficialRole,
  redirectParam?: string | null,
): string {
  const safeRedirect = sanitizeInternalRedirect(redirectParam);
  if (safeRedirect) {
    const pathnameOnly = safeRedirect.split(/[?#]/, 1)[0];
    if (!AUTH_ONLY_PATHS.has(pathnameOnly)) {
      return safeRedirect;
    }
  }
  return officialRole === "admin"
    ? STANDALONE_ADMIN_PATHS["admin-dashboard"]
    : STANDALONE_USER_PATHS.dashboard;
}

export type StandaloneAuthSwitches = {
  backendMode: boolean;
  showRegister: boolean;
  showForgotPassword: boolean;
  showPasskey: boolean;
  showEmailVerify: boolean;
  showInviteCode: boolean;
  showPromoCode: boolean;
  showAgreement: boolean;
  agreementMode: string;
  agreementRevision: string;
  oauthProviders: OAuthProviderOption[];
  supportedCaptcha: StandaloneCaptcha | null;
  unsupportedCaptchaProvider: string | null;
};

/**
 * Derives UI visibility switches strictly from /api/config (fail closed on missing/false fields).
 */
export function getStandaloneAuthSwitches(
  config: Partial<StandaloneConfig> | null | undefined,
): StandaloneAuthSwitches {
  const backendMode = Boolean(config?.backend_mode_enabled);
  const registrationEnabled = Boolean(config?.registration_enabled);
  const oauth = config?.oauth;
  const oauthProviders: OAuthProviderOption[] = [];
  if (oauth) {
    for (const id of OAUTH_PROVIDER_ORDER) {
      if (!oauth[id]) continue;
      const customOidcName = typeof oauth.oidc_name === "string" ? oauth.oidc_name.trim() : "";
      const label = id === "oidc" && customOidcName ? customOidcName : OAUTH_PROVIDER_LABELS[id];
      oauthProviders.push({id, label});
    }
  }
  const captcha = config?.captcha ?? null;
  const isSupportedCaptcha = captcha !== null && (
    captcha.provider === "turnstile" ||
    captcha.provider === "tencent" ||
    captcha.provider === "aliyun"
  );
  const agreement = config?.agreement;
  const showAgreement = Boolean(agreement?.enabled && Array.isArray(agreement.docs) && agreement.docs.length > 0);

  return {
    backendMode,
    showRegister: !backendMode && registrationEnabled,
    showForgotPassword: !backendMode && Boolean(config?.password_reset_enabled),
    showPasskey: Boolean(config?.passkey_enabled),
    showEmailVerify: Boolean(config?.email_verify_enabled),
    showInviteCode: Boolean(config?.invitation_code_enabled),
    showPromoCode: Boolean(config?.promo_code_enabled),
    showAgreement,
    agreementMode: typeof agreement?.mode === "string" ? agreement.mode : "checkbox",
    agreementRevision: typeof agreement?.revision === "string" ? agreement.revision : "",
    oauthProviders,
    supportedCaptcha: isSupportedCaptcha ? captcha : null,
    unsupportedCaptchaProvider: captcha && !isSupportedCaptcha ? captcha.provider : null,
  };
}

export type CaptchaProof = {
  token: string;
  randstr: string;
};

/**
 * Maps captcha proof into sb2-contract request fields.
 * Official Wei-Shaw/sub2api reuses turnstile_token for both Turnstile and Aliyun captcha.
 */
export function buildCaptchaPayload(
  captcha: StandaloneCaptcha | null | undefined,
  proof: CaptchaProof | null | undefined,
): Record<string, string> {
  if (!captcha || !proof || !proof.token) return {};
  if (captcha.provider === "turnstile" || captcha.provider === "aliyun") {
    return {turnstile_token: proof.token};
  }
  if (captcha.provider === "tencent") {
    if (!proof.randstr) return {};
    return {
      tencent_captcha_ticket: proof.token,
      tencent_captcha_randstr: proof.randstr,
    };
  }
  return {};
}

export type TwoFactorState =
  | {step: "idle"}
  | {step: "required"; challengeId: string; maskedEmail: string; submitting: boolean; error: string};

export type TwoFactorEvent =
  | {type: "require"; challengeId: string; maskedEmail: string}
  | {type: "submit"}
  | {type: "error"; message: string; expired?: boolean}
  | {type: "reset"}
  | {type: "authenticated"};

/**
 * Pure state machine for the in-memory 2FA verification step.
 * challengeId is never written to web storage.
 */
export function reduceTwoFactorState(state: TwoFactorState, event: TwoFactorEvent): TwoFactorState {
  switch (event.type) {
    case "require": {
      const challengeId = event.challengeId.trim();
      if (!challengeId) return {step: "idle"};
      return {
        step: "required",
        challengeId,
        maskedEmail: event.maskedEmail.trim(),
        submitting: false,
        error: "",
      };
    }
    case "submit":
      if (state.step !== "required") return state;
      return {...state, submitting: true, error: ""};
    case "error":
      if (state.step !== "required") return state;
      if (event.expired) {
        return {step: "idle"};
      }
      return {...state, submitting: false, error: event.message};
    case "reset":
    case "authenticated":
      return {step: "idle"};
  }
}

export function resolveOAuthProviderFromPath(
  pathname: string,
  search: string,
): StandaloneOAuthProvider | undefined {
  switch (pathname) {
    case "/auth/linuxdo/callback":
      return "linuxdo";
    case "/auth/wechat/callback":
      return "wechat";
    case "/auth/dingtalk/callback":
    case "/auth/dingtalk/email-completion":
      return "dingtalk";
    case "/auth/oidc/callback":
      return "oidc";
    case "/auth/callback":
    case "/auth/oauth/callback": {
      const params = new URLSearchParams(search);
      const raw = params.get("provider")?.trim().toLowerCase();
      if (raw && (OAUTH_PROVIDER_ORDER as readonly string[]).includes(raw)) {
        return raw as StandaloneOAuthProvider;
      }
      return undefined;
    }
    default:
      return undefined;
  }
}

export type FilteredOAuthCallback = {
  payload: Record<string, string>;
  redirect?: string;
  hasError: boolean;
  errorText: string;
};

/**
 * Extracts and allowlist-filters OAuth callback fields from URL query and fragment.
 * Query params take precedence over fragment when both define the same key except legacy tokens.
 */
export function filterOAuthCallbackPayload(
  search: string,
  hash: string,
): FilteredOAuthCallback {
  const payload: Record<string, string> = {};
  const assignAllowed = (params: URLSearchParams, overwrite: boolean) => {
    for (const [key, value] of params.entries()) {
      if (!OAUTH_CALLBACK_PAYLOAD_KEYS.has(key)) continue;
      if (!overwrite && Object.hasOwn(payload, key)) continue;
      if (typeof value !== "string" || value.length === 0 || value.length > MAX_OAUTH_VALUE_LENGTH) continue;
      if (key === "redirect") {
        const safe = sanitizeInternalRedirect(value);
        if (safe) payload.redirect = safe;
        continue;
      }
      payload[key] = value;
    }
  };

  const cleanHash = hash.startsWith("#") ? hash.slice(1) : hash;
  if (cleanHash) {
    assignAllowed(new URLSearchParams(cleanHash), true);
  }
  const cleanSearch = search.startsWith("?") ? search.slice(1) : search;
  if (cleanSearch) {
    assignAllowed(new URLSearchParams(cleanSearch), true);
  }

  const errorText = payload.error_description || payload.error_message || payload.error || "";
  return {
    payload,
    redirect: payload.redirect,
    hasError: Boolean(payload.error),
    errorText,
  };
}

export type PublicRouteAccess =
  | {allowed: true}
  | {allowed: false; reason: "backend_mode_redirect"}
  | {allowed: false; reason: "feature_disabled"}
  | {allowed: false; reason: "auth_required"};

/**
 * Checks whether a public route is accessible under current config and authentication state.
 */
export function canViewPublicRoute(
  page: "home" | "key-usage" | "legal" | "model-plaza",
  config: Partial<StandaloneConfig> | null | undefined,
  authenticated: boolean,
  officialRole?: OfficialRole,
): PublicRouteAccess {
  const backendMode = Boolean(config?.backend_mode_enabled);
  if (page === "home") {
    if (backendMode && !(authenticated && officialRole === "admin")) {
      return {allowed: false, reason: "backend_mode_redirect"};
    }
    return {allowed: true};
  }
  if (page === "model-plaza") {
    if (!config?.features?.model_plaza) {
      return {allowed: false, reason: "feature_disabled"};
    }
    if (config.features.model_plaza_require_auth && !authenticated) {
      return {allowed: false, reason: "auth_required"};
    }
    return {allowed: true};
  }
  return {allowed: true};
}

export function isSafeHttpUrl(raw: string | null | undefined): boolean {
  if (typeof raw !== "string") return false;
  const trimmed = raw.trim();
  if (!trimmed) return false;
  try {
    const parsed = new URL(trimmed);
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}

export function sanitizeLinkHref(raw: string | null | undefined): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (trimmed.startsWith("/") && !trimmed.startsWith("//") && !trimmed.startsWith("/\\")) {
    return sanitizeInternalRedirect(trimmed);
  }
  if (isSafeHttpUrl(trimmed)) return trimmed;
  if (trimmed.toLowerCase().startsWith("mailto:")) {
    return trimmed.includes("\n") || trimmed.includes("\r") ? undefined : trimmed;
  }
  return undefined;
}

export type HomeContentKind =
  | {kind: "empty"}
  | {kind: "url"; url: string}
  | {kind: "html"; raw: string}
  | {kind: "markdown"; raw: string};

export function classifyHomeContent(content: string | null | undefined): HomeContentKind {
  if (typeof content !== "string") return {kind: "empty"};
  const trimmed = content.trim();
  if (!trimmed) return {kind: "empty"};
  if (!/\s/.test(trimmed) && isSafeHttpUrl(trimmed)) {
    return {kind: "url", url: trimmed};
  }
  if (/^\s*<(?:!doctype|html|div|section|article|main|header|h[1-6]|p|ul|ol|table|blockquote|pre)\b/i.test(trimmed)) {
    return {kind: "html", raw: trimmed};
  }
  return {kind: "markdown", raw: trimmed};
}

export type SafeRichBlock =
  | {type: "heading"; level: 1 | 2 | 3 | 4; children: SafeInlineNode[]}
  | {type: "paragraph"; children: SafeInlineNode[]}
  | {type: "list"; ordered: boolean; items: SafeInlineNode[][]}
  | {type: "code"; text: string}
  | {type: "quote"; children: SafeInlineNode[]}
  | {type: "hr"};

export type SafeInlineNode =
  | {type: "text"; text: string}
  | {type: "strong"; children: SafeInlineNode[]}
  | {type: "em"; children: SafeInlineNode[]}
  | {type: "code"; text: string}
  | {type: "link"; href: string; children: SafeInlineNode[]};

const DANGEROUS_HTML_BLOCK_RE = /<(script|style|iframe|object|embed|svg|math|noscript|textarea|form)\b[\s\S]*?<\/\1>/gi;
const DANGEROUS_HTML_SELF_RE = /<(script|style|iframe|object|embed|svg|math|link|meta|base|input|button|select)\b[^>]*\/?>/gi;

/**
 * Converts HTML into plain structured text by stripping dangerous containers, tags, and event handlers.
 * Rendered solely via React elements (never dangerouslySetInnerHTML), eliminating XSS risk structurally.
 */
export function stripUnsafeHtmlToMarkdown(raw: string): string {
  let cleaned = raw
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(DANGEROUS_HTML_BLOCK_RE, "")
    .replace(DANGEROUS_HTML_SELF_RE, "")
    .replace(/\s+on[a-z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi, "");

  cleaned = cleaned
    .replace(/<h1[^>]*>([\s\S]*?)<\/h1>/gi, "\n# $1\n")
    .replace(/<h2[^>]*>([\s\S]*?)<\/h2>/gi, "\n## $1\n")
    .replace(/<h3[^>]*>([\s\S]*?)<\/h3>/gi, "\n### $1\n")
    .replace(/<h[4-6][^>]*>([\s\S]*?)<\/h[4-6]>/gi, "\n#### $1\n")
    .replace(/<a\b[^>]*href\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))[^>]*>([\s\S]*?)<\/a>/gi, (_m, dq, sq, uq, label) => {
      const href = sanitizeLinkHref(dq ?? sq ?? uq);
      const text = String(label).replace(/<[^>]+>/g, "").trim();
      return href ? `[${text || href}](${href})` : text;
    })
    .replace(/<(?:strong|b)[^>]*>([\s\S]*?)<\/(?:strong|b)>/gi, "**$1**")
    .replace(/<(?:em|i)[^>]*>([\s\S]*?)<\/(?:em|i)>/gi, "*$1*")
    .replace(/<code[^>]*>([\s\S]*?)<\/code>/gi, "`$1`")
    .replace(/<li[^>]*>([\s\S]*?)<\/li>/gi, "\n- $1")
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<\/?(?:p|div|section|article|header|footer|ul|ol|blockquote|tr|table|thead|tbody|h[1-6])[^>]*>/gi, "\n")
    .replace(/<hr\s*\/?>/gi, "\n---\n")
    .replace(/<[^>]+>/g, "");

  return cleaned
    .replace(/&nbsp;/gi, " ")
    .replace(/&lt;/gi, "<")
    .replace(/&gt;/gi, ">")
    .replace(/&quot;/gi, '"')
    .replace(/&#39;|&apos;/gi, "'")
    .replace(/&amp;/gi, "&")
    .trim();
}

export function parseInlineMarkdown(text: string): SafeInlineNode[] {
  const nodes: SafeInlineNode[] = [];
  const pattern = /(\[[^\]]+\]\([^)\s]+\)|\*\*[^*]+\*\*|`[^`]+`|\*[^*]+\*)/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push({type: "text", text: text.slice(lastIndex, match.index)});
    }
    const token = match[0];
    if (token.startsWith("[")) {
      const linkMatch = /^\[([^\]]+)\]\(([^)\s]+)\)$/.exec(token);
      const href = linkMatch ? sanitizeLinkHref(linkMatch[2]) : undefined;
      if (linkMatch && href) {
        nodes.push({type: "link", href, children: [{type: "text", text: linkMatch[1]}]});
      } else {
        nodes.push({type: "text", text: linkMatch ? linkMatch[1] : token});
      }
    } else if (token.startsWith("**") && token.endsWith("**")) {
      nodes.push({type: "strong", children: [{type: "text", text: token.slice(2, -2)}]});
    } else if (token.startsWith("`") && token.endsWith("`")) {
      nodes.push({type: "code", text: token.slice(1, -1)});
    } else if (token.startsWith("*") && token.endsWith("*")) {
      nodes.push({type: "em", children: [{type: "text", text: token.slice(1, -1)}]});
    } else {
      nodes.push({type: "text", text: token});
    }
    lastIndex = pattern.lastIndex;
  }
  if (lastIndex < text.length) {
    nodes.push({type: "text", text: text.slice(lastIndex)});
  }
  return nodes.length > 0 ? nodes : [{type: "text", text: ""}];
}

/**
 * Parses safe Markdown or sanitized HTML into pure AST blocks rendered via React elements.
 */
export function parseSafeRichBlocks(raw: string, mode: "markdown" | "html"): SafeRichBlock[] {
  const source = (mode === "html" ? stripUnsafeHtmlToMarkdown(raw) : raw).replace(/\r\n?/g, "\n");
  const lines = source.split("\n");
  const blocks: SafeRichBlock[] = [];
  let i = 0;

  while (i < lines.length) {
    const startIndex = i;
    const line = lines[i];
    const trimmed = line.trim();

    if (!trimmed) {
      i += 1;
      continue;
    }

    if (trimmed.startsWith("```")) {
      const codeLines: string[] = [];
      i += 1;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length) i += 1;
      blocks.push({type: "code", text: codeLines.join("\n")});
      continue;
    }

    if (/^-{3,}$|^\*{3,}$|^_{3,}$/.test(trimmed)) {
      blocks.push({type: "hr"});
      i += 1;
      continue;
    }

    const heading = /^(#{1,4})\s+(.*)$/.exec(trimmed);
    if (heading) {
      const level = heading[1].length as 1 | 2 | 3 | 4;
      blocks.push({type: "heading", level, children: parseInlineMarkdown(heading[2].trim())});
      i += 1;
      continue;
    }

    if (trimmed.startsWith(">")) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith(">")) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ""));
        i += 1;
      }
      blocks.push({type: "quote", children: parseInlineMarkdown(quoteLines.join(" "))});
      continue;
    }

    if (/^[-*+]\s+/.test(trimmed)) {
      const items: SafeInlineNode[][] = [];
      while (i < lines.length && /^[-*+]\s+/.test(lines[i].trim())) {
        items.push(parseInlineMarkdown(lines[i].trim().replace(/^[-*+]\s+/, "")));
        i += 1;
      }
      blocks.push({type: "list", ordered: false, items});
      continue;
    }

    if (/^\d+\.\s+/.test(trimmed)) {
      const items: SafeInlineNode[][] = [];
      while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
        items.push(parseInlineMarkdown(lines[i].trim().replace(/^\d+\.\s+/, "")));
        i += 1;
      }
      blocks.push({type: "list", ordered: true, items});
      continue;
    }

    const paraLines: string[] = [];
    while (i < lines.length) {
      const next = lines[i].trim();
      if (
        !next ||
        next.startsWith("```") ||
        next.startsWith(">") ||
        /^(#{1,4})\s+/.test(next) ||
        /^[-*+]\s+/.test(next) ||
        /^\d+\.\s+/.test(next) ||
        /^-{3,}$|^\*{3,}$|^_{3,}$/.test(next)
      ) {
        break;
      }
      paraLines.push(next);
      i += 1;
    }
    if (paraLines.length > 0) {
      blocks.push({type: "paragraph", children: parseInlineMarkdown(paraLines.join(" "))});
    }
    // Mechanical forward-progress guard so malformed input can never loop infinitely.
    if (i === startIndex) {
      i += 1;
    }
  }

  return blocks;
}

const STANDALONE_AUTH_ERROR_TEXT: Readonly<Record<string, string>> = {
  invalid_credentials: "邮箱或密码不正确。",
  captcha_required: "请先完成人机验证。",
  captcha_invalid: "人机验证未通过，请重新验证。",
  totp_invalid: "动态验证码不正确，请重新输入。",
  challenge_expired: "验证会话已过期，请重新登录。",
  account_disabled: "该账号已被停用，请联系管理员。",
  email_not_verified: "邮箱尚未验证，请先完成验证。",
  registration_disabled: "当前站点已关闭公开注册。",
  email_taken: "该邮箱已注册，请直接登录。",
  verify_code_invalid: "邮箱验证码无效或已过期。",
  invitation_code_invalid: "邀请码无效或已被使用。",
  promo_code_invalid: "优惠码无效或已过期。",
  password_reset_disabled: "当前站点已关闭找回密码。",
  reset_token_invalid: "重置链接无效或已过期。",
  passkey_disabled: "当前站点未开启通行密钥登录。",
  passkey_failed: "通行密钥验证未完成，请重试。",
  oauth_disabled: "该第三方登录方式未开启。",
  oauth_failed: "第三方登录未完成，请重试。",
  rate_limited: "请求过于频繁，请稍后再试。",
  official_unavailable: "站点服务暂时不可用，请稍后重试。",
  sign_in_required: "请先登录。",
  csrf_invalid: "页面状态已失效，请刷新后重试。",
  not_found: "未找到对应记录。",
};

export function formatStandaloneAuthError(code: string | undefined, fallback: string): string {
  if (code && Object.hasOwn(STANDALONE_AUTH_ERROR_TEXT, code)) {
    return STANDALONE_AUTH_ERROR_TEXT[code];
  }
  return fallback || "操作未能完成，请稍后重试。";
}
