// Pure domain logic for standalone MCP connection management and OAuth 2.1 PKCE consent.
// Zero React, DOM, or browser-global dependencies so Node unit tests import directly.
import type {UserMCPConsent, UserMCPGrant} from "../../../schemas/user";

export type MCPAccessScope = "user" | "admin";

export type MCPAuthorization = {
  response_type: "code";
  client_id: string;
  redirect_uri: string;
  scope?: "mcp";
  state?: string;
  code_challenge: string;
  code_challenge_method: "S256";
  resource: string;
};

const MCP_REQUIRED_KEYS = [
  "response_type",
  "client_id",
  "redirect_uri",
  "code_challenge",
  "code_challenge_method",
  "resource",
] as const;

const MCP_ALLOWED_KEYS: ReadonlySet<string> = new Set([
  ...MCP_REQUIRED_KEYS,
  "scope",
  "state",
]);

const MCP_MAX_PARAM_LEN = 4096;
const MCP_PKCE_CHALLENGE_RE = /^[A-Za-z0-9_-]{43}$/;

export function isSafeMCPResourceUrl(raw: string | null | undefined): boolean {
  if (typeof raw !== "string") return false;
  const trimmed = raw.trim();
  if (!trimmed || trimmed.includes("#")) return false;
  try {
    const parsed = new URL(trimmed);
    if (parsed.username || parsed.password || parsed.search || parsed.hash) return false;
    if (parsed.protocol === "https:") return true;
    if (parsed.protocol === "http:") {
      const host = parsed.hostname.toLowerCase();
      return host === "127.0.0.1" || host === "localhost" || host === "[::1]" || host === "::1";
    }
    return false;
  } catch {
    return false;
  }
}

export function isSafeMCPRedirectUri(raw: string | null | undefined): boolean {
  if (typeof raw !== "string") return false;
  const trimmed = raw.trim();
  if (!trimmed || trimmed.includes("#")) return false;
  try {
    const parsed = new URL(trimmed);
    if (parsed.username || parsed.password || parsed.hash) return false;
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}

export function safeRedirectOrigin(raw: string | null | undefined): string {
  if (!isSafeMCPRedirectUri(raw)) return "";
  try {
    return new URL(String(raw).trim()).origin;
  } catch {
    return "";
  }
}

/**
 * Strictly parses OAuth 2.1 PKCE S256 query parameters for /oauth/mcp/authorize.
 * Rejects unknown keys, duplicate keys, oversized values, missing fields, and unsafe URLs.
 */
export function parseMCPAuthorizationQuery(search: string): MCPAuthorization {
  const clean = search.startsWith("?") ? search.slice(1) : search;
  const params = new URLSearchParams(clean);
  const values: Record<string, string> = {};
  for (const [key, value] of params.entries()) {
    if (!MCP_ALLOWED_KEYS.has(key)) {
      throw new Error("授权请求包含不支持的参数，请从 MCP 客户端重新发起。");
    }
    if (Object.hasOwn(values, key)) {
      throw new Error("授权请求包含重复参数，请从 MCP 客户端重新发起。");
    }
    if (value.length > MCP_MAX_PARAM_LEN) {
      throw new Error("授权请求参数超出长度限制。");
    }
    values[key] = value;
  }
  for (const key of MCP_REQUIRED_KEYS) {
    if (!values[key] || !values[key].trim()) {
      throw new Error("授权请求缺少必要参数，请从 MCP 客户端重新发起。");
    }
  }
  if (values.response_type !== "code" || values.code_challenge_method !== "S256") {
    throw new Error("仅支持 OAuth 2.1 authorization_code 与 PKCE S256 授权方式。");
  }
  if (!MCP_PKCE_CHALLENGE_RE.test(values.code_challenge)) {
    throw new Error("PKCE code_challenge 格式无效。");
  }
  if (!isSafeMCPRedirectUri(values.redirect_uri) || !isSafeMCPResourceUrl(values.resource)) {
    throw new Error("回调地址或资源地址无效。");
  }
  if (values.scope !== undefined && values.scope !== "" && values.scope !== "mcp") {
    throw new Error("不支持的授权范围参数。");
  }
  const auth: MCPAuthorization = {
    response_type: "code",
    client_id: values.client_id,
    redirect_uri: values.redirect_uri,
    code_challenge: values.code_challenge,
    code_challenge_method: "S256",
    resource: values.resource,
  };
  if (values.scope === "mcp") auth.scope = "mcp";
  if (values.state !== undefined && values.state !== "") auth.state = values.state;
  return auth;
}

/**
 * Ensures the preview response strictly matches the URL authorization request.
 */
export function validateMCPConsentPreview(consent: UserMCPConsent, request: MCPAuthorization): void {
  if (
    consent.client_id !== request.client_id ||
    consent.redirect_uri !== request.redirect_uri ||
    consent.resource !== request.resource ||
    consent.scope !== "mcp" ||
    !consent.client_name.trim()
  ) {
    throw new Error("授权预览结果与请求参数不一致，已中止授权。");
  }
  if (!isSafeMCPRedirectUri(consent.redirect_uri) || !isSafeMCPResourceUrl(consent.resource)) {
    throw new Error("授权预览包含不安全的回调或资源地址。");
  }
}

/**
 * Ensures the redirect_url returned by POST /api/user/mcp/authorize keeps the exact
 * expected origin and pathname with no userinfo or fragment.
 */
export function validateMCPAuthorizeRedirect(redirectUrl: string, expectedRedirectUri: string): void {
  if (!isSafeMCPRedirectUri(redirectUrl) || !isSafeMCPRedirectUri(expectedRedirectUri)) {
    throw new Error("授权回调地址校验失败，已阻止跳转。");
  }
  const dest = new URL(redirectUrl.trim());
  const expected = new URL(expectedRedirectUri.trim());
  if (dest.origin !== expected.origin || dest.pathname !== expected.pathname) {
    throw new Error("授权回调地址与预期的客户端地址不一致，已阻止跳转。");
  }
}

export type MCPGrantStatusKey = "active" | "revoked" | "invalidated" | "expired";

export function getMCPGrantStatus(grant: Pick<UserMCPGrant, "revoked_at" | "invalidated" | "expires_at">, nowMs = Date.now()): MCPGrantStatusKey {
  if (grant.revoked_at) return "revoked";
  if (grant.invalidated) return "invalidated";
  const expiresMs = Date.parse(grant.expires_at);
  if (!Number.isFinite(expiresMs) || expiresMs <= nowMs) return "expired";
  return "active";
}

export function formatMCPGrantStatusLabel(status: MCPGrantStatusKey): string {
  switch (status) {
    case "active":
      return "有效";
    case "revoked":
      return "已吊销";
    case "invalidated":
      return "已失效";
    case "expired":
      return "已过期";
  }
}

export function formatMCPScopeLabel(scope: MCPAccessScope): string {
  return scope === "admin" ? "管理员" : "用户";
}

export function buildMCPAuthorizeQueryString(auth: MCPAuthorization): string {
  const params = new URLSearchParams();
  params.set("response_type", auth.response_type);
  params.set("client_id", auth.client_id);
  params.set("redirect_uri", auth.redirect_uri);
  if (auth.scope) params.set("scope", auth.scope);
  if (auth.state) params.set("state", auth.state);
  params.set("code_challenge", auth.code_challenge);
  params.set("code_challenge_method", auth.code_challenge_method);
  params.set("resource", auth.resource);
  return `?${params.toString()}`;
}

export function needsMCPForcedTotp(approved: boolean, scope: MCPAccessScope, readOnly: boolean): boolean {
  return approved && scope === "admin" && !readOnly;
}
