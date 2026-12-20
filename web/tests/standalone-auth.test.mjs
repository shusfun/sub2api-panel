import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {createRequire} from "node:module";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const fixturesDir = join(webDir, "scripts", "fixtures");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-standalone-auth-"));
let logicMod;
let schemaMod;

function transpileFile(srcPath, outName, rewrites = []) {
  const src = readFileSync(srcPath, "utf8");
  const {outputText, diagnostics} = ts.transpileModule(src, {
    fileName: srcPath,
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (diagnostics?.length) {
    throw new Error(`Transpile failed for ${srcPath}: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let rewritten = outputText
    .replaceAll('"zod"', JSON.stringify(zodUrl))
    .replace(/from\s+"\.\/([\w-]+)"/g, 'from "./$1.mjs"');
  for (const [pattern, replacement] of rewrites) {
    rewritten = rewritten.replace(pattern, replacement);
  }
  const outPath = join(tmpRoot, `${outName}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  transpileFile(join(webDir, "src", "schemas", "fleet-id.ts"), "fleet-id");
  transpileFile(join(webDir, "src", "schemas", "common.ts"), "common");
  transpileFile(join(webDir, "src", "schemas", "auth.ts"), "auth");
  transpileFile(join(webDir, "src", "app", "route-tables.ts"), "route-tables");
  transpileFile(join(webDir, "src", "features", "standalone", "auth", "logic.ts"), "logic", [
    [/from\s+"\.\.\/\.\.\/\.\.\/app\/route-tables"/g, 'from "./route-tables.mjs"'],
    [/from\s+"\.\.\/\.\.\/\.\.\/schemas\/auth"/g, 'from "./auth.mjs"'],
    [/from\s+"\.\.\/\.\.\/\.\.\/schemas\/common"/g, 'from "./common.mjs"'],
  ]);
  schemaMod = await import(pathToFileURL(join(tmpRoot, "auth.mjs")).href);
  logicMod = await import(pathToFileURL(join(tmpRoot, "logic.mjs")).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

function loadFixture(name) {
  return JSON.parse(readFileSync(join(fixturesDir, name), "utf8"));
}

test("sanitizeInternalRedirect accepts valid internal paths and rejects open redirects", () => {
  assert.equal(logicMod.sanitizeInternalRedirect("/dashboard"), "/dashboard");
  assert.equal(logicMod.sanitizeInternalRedirect("/keys?tab=active"), "/keys?tab=active");
  assert.equal(logicMod.sanitizeInternalRedirect("/model-plaza?q=gpt#top"), "/model-plaza?q=gpt#top");
  assert.equal(logicMod.sanitizeInternalRedirect("  /admin/users  "), "/admin/users");

  for (const bad of [
    "",
    "   ",
    null,
    undefined,
    "dashboard",
    "//evil.com",
    "//evil.com/path",
    "///evil.com",
    "/\\evil.com",
    "https://evil.com/dashboard",
    "http://evil.com",
    "javascript:alert(1)",
    "data:text/html,<script>",
    "/%2fevil.com",
    "/%2Fevil.com",
    "/%5cevil.com",
    "/dashboard\r\nSet-Cookie: a=b",
    "/dashboard\\evil",
  ]) {
    assert.equal(logicMod.sanitizeInternalRedirect(bad), undefined, `expected ${String(bad)} to be rejected`);
  }
});

test("resolvePostAuthDestination routes by official_role and honors safe redirect without loops", () => {
  assert.equal(logicMod.resolvePostAuthDestination("admin"), "/admin/dashboard");
  assert.equal(logicMod.resolvePostAuthDestination("user"), "/dashboard");
  assert.equal(logicMod.resolvePostAuthDestination("admin", "/admin/settings"), "/admin/settings");
  assert.equal(logicMod.resolvePostAuthDestination("user", "/keys?page=2"), "/keys?page=2");

  // Unsafe redirects fall back to role default.
  assert.equal(logicMod.resolvePostAuthDestination("admin", "//evil.com"), "/admin/dashboard");
  assert.equal(logicMod.resolvePostAuthDestination("user", "https://evil.com"), "/dashboard");

  // Auth-only paths must not cause redirect loops.
  for (const authPath of ["/login", "/login?next=1", "/register", "/forgot-password", "/auth/callback"]) {
    assert.equal(logicMod.resolvePostAuthDestination("user", authPath), "/dashboard");
    assert.equal(logicMod.resolvePostAuthDestination("admin", authPath), "/admin/dashboard");
  }
});

test("getStandaloneAuthSwitches reflects official config flags and fails closed", () => {
  const base = loadFixture("standalone_config.json");
  const full = logicMod.getStandaloneAuthSwitches(base);
  assert.equal(full.showRegister, true);
  assert.equal(full.showForgotPassword, true);
  assert.equal(full.showPasskey, true);
  assert.equal(full.showEmailVerify, true);
  assert.equal(full.showInviteCode, false);
  assert.equal(full.showPromoCode, true);
  assert.equal(full.showAgreement, true);
  assert.deepEqual(full.oauthProviders.map(p => p.id), ["linuxdo", "github"]);
  assert.equal(full.supportedCaptcha?.provider, "turnstile");
  assert.equal(full.unsupportedCaptchaProvider, null);

  // Backend mode hides register and forgot-password links while keeping passkey & OAuth.
  const backend = logicMod.getStandaloneAuthSwitches({...base, backend_mode_enabled: true});
  assert.equal(backend.showRegister, false);
  assert.equal(backend.showForgotPassword, false);
  assert.equal(backend.showPasskey, true);

  // Custom OIDC name and aliyun captcha (supported via turnstile_token per official backend).
  const oidcAli = logicMod.getStandaloneAuthSwitches({
    ...base,
    captcha: {provider: "aliyun", key: "scene-1", prefix: "p1", region: "cn"},
    oauth: {linuxdo: false, github: false, google: false, wechat: false, dingtalk: true, oidc: true, oidc_name: "企业单点登录"},
  });
  assert.deepEqual(oidcAli.oauthProviders, [
    {id: "dingtalk", label: "钉钉"},
    {id: "oidc", label: "企业单点登录"},
  ]);
  assert.equal(oidcAli.supportedCaptcha?.provider, "aliyun");
  assert.equal(oidcAli.unsupportedCaptchaProvider, null);

  // Missing / dirty config fails closed.
  for (const dirty of [null, undefined, {}]) {
    const sw = logicMod.getStandaloneAuthSwitches(dirty);
    assert.equal(sw.showRegister, false);
    assert.equal(sw.showForgotPassword, false);
    assert.equal(sw.showPasskey, false);
    assert.equal(sw.showAgreement, false);
    assert.deepEqual(sw.oauthProviders, []);
    assert.equal(sw.supportedCaptcha, null);
  }
});

test("buildCaptchaPayload emits only contracted fields", () => {
  assert.deepEqual(
    logicMod.buildCaptchaPayload({provider: "turnstile", key: "k"}, {token: "tok-1", randstr: ""}),
    {turnstile_token: "tok-1"},
  );
  assert.deepEqual(
    logicMod.buildCaptchaPayload({provider: "tencent", key: "k"}, {token: "tkt", randstr: "rnd"}),
    {tencent_captcha_ticket: "tkt", tencent_captcha_randstr: "rnd"},
  );
  assert.deepEqual(
    logicMod.buildCaptchaPayload({provider: "tencent", key: "k"}, {token: "tkt", randstr: ""}),
    {},
  );
  assert.deepEqual(
    logicMod.buildCaptchaPayload({provider: "aliyun", key: "k"}, {token: "ali-tok", randstr: ""}),
    {turnstile_token: "ali-tok"},
  );
  assert.deepEqual(logicMod.buildCaptchaPayload(null, {token: "tok", randstr: ""}), {});
});

test("reduceTwoFactorState handles complete 2FA state machine cleanly", () => {
  let state = {step: "idle"};
  // Blank challenge id stays idle.
  state = logicMod.reduceTwoFactorState(state, {type: "require", challengeId: "   ", maskedEmail: "a***@b.com"});
  assert.deepEqual(state, {step: "idle"});

  // Enter 2FA step.
  state = logicMod.reduceTwoFactorState(state, {type: "require", challengeId: "ch-1", maskedEmail: "a***@b.com"});
  assert.deepEqual(state, {step: "required", challengeId: "ch-1", maskedEmail: "a***@b.com", submitting: false, error: ""});

  // Submit -> invalid TOTP error preserves challengeId for retry.
  state = logicMod.reduceTwoFactorState(state, {type: "submit"});
  assert.equal(state.submitting, true);
  state = logicMod.reduceTwoFactorState(state, {type: "error", message: "动态码错误"});
  assert.deepEqual(state, {step: "required", challengeId: "ch-1", maskedEmail: "a***@b.com", submitting: false, error: "动态码错误"});

  // Expired challenge returns to idle and drops challengeId.
  state = logicMod.reduceTwoFactorState(state, {type: "error", message: "已过期", expired: true});
  assert.deepEqual(state, {step: "idle"});

  // Authenticated clears state.
  state = logicMod.reduceTwoFactorState(state, {type: "require", challengeId: "ch-2", maskedEmail: ""});
  state = logicMod.reduceTwoFactorState(state, {type: "authenticated"});
  assert.deepEqual(state, {step: "idle"});

  // Reset clears state.
  state = logicMod.reduceTwoFactorState(state, {type: "require", challengeId: "ch-3", maskedEmail: ""});
  state = logicMod.reduceTwoFactorState(state, {type: "reset"});
  assert.deepEqual(state, {step: "idle"});
});

test("filterOAuthCallbackPayload allowlists official keys and strips dirty/unsafe inputs", () => {
  for (const requiredKey of ["mode", "wechat_bind_existing", "bind", "email"]) {
    assert.equal(logicMod.OAUTH_CALLBACK_PAYLOAD_KEYS.has(requiredKey), true, `missing ${requiredKey}`);
  }
  const res = logicMod.filterOAuthCallbackPayload(
    "?code=abc123&state=st456&unexpected=drop&__proto__=pollute&redirect=%2Fdashboard",
    "#pending_oauth_token=pot789&evil=1&redirect=https%3A%2F%2Fevil.com",
  );
  assert.deepEqual(res.payload, {
    code: "abc123",
    state: "st456",
    pending_oauth_token: "pot789",
    redirect: "/dashboard",
  });
  assert.equal(res.redirect, "/dashboard");
  assert.equal(res.hasError, false);

  // Fragment unsafe redirect is stripped.
  const badRedir = logicMod.filterOAuthCallbackPayload("", "#pending_oauth_token=pot&redirect=//evil.com");
  assert.deepEqual(badRedir.payload, {pending_oauth_token: "pot"});
  assert.equal(badRedir.redirect, undefined);

  // Error extraction works.
  const errRes = logicMod.filterOAuthCallbackPayload("?error=access_denied&error_description=User+cancelled", "");
  assert.equal(errRes.hasError, true);
  assert.equal(errRes.errorText, "User cancelled");

  // Oversized values dropped.
  const huge = "x".repeat(9000);
  const hugeRes = logicMod.filterOAuthCallbackPayload(`?code=${huge}&state=ok`, "");
  assert.deepEqual(hugeRes.payload, {state: "ok"});

  // Provider resolution from paths & query.
  assert.equal(logicMod.resolveOAuthProviderFromPath("/auth/linuxdo/callback", ""), "linuxdo");
  assert.equal(logicMod.resolveOAuthProviderFromPath("/auth/wechat/callback", ""), "wechat");
  assert.equal(logicMod.resolveOAuthProviderFromPath("/auth/dingtalk/callback", ""), "dingtalk");
  assert.equal(logicMod.resolveOAuthProviderFromPath("/auth/oidc/callback", ""), "oidc");
  assert.equal(logicMod.resolveOAuthProviderFromPath("/auth/callback", "?provider=github"), "github");
  assert.equal(logicMod.resolveOAuthProviderFromPath("/auth/callback", "?provider=evil"), undefined);
});

test("home content classification, public route gating, and XSS sanitization", () => {
  const cfg = loadFixture("standalone_config.json");

  assert.deepEqual(logicMod.classifyHomeContent(""), {kind: "empty"});
  assert.deepEqual(logicMod.classifyHomeContent("https://example.com/landing"), {kind: "url", url: "https://example.com/landing"});
  assert.equal(logicMod.classifyHomeContent("javascript:alert(1)").kind, "markdown");
  assert.equal(logicMod.classifyHomeContent("<div><h1>Hi</h1></div>").kind, "html");
  assert.equal(logicMod.classifyHomeContent("# Welcome").kind, "markdown");

  // Safe sanitizer strips scripts, iframes, event handlers, and javascript: links.
  const stripped = logicMod.stripUnsafeHtmlToMarkdown(
    '<div><h1>Hello</h1><script>alert(1)</script><iframe src="https://evil"></iframe><a href="javascript:alert(2)" onclick="evil()">Click</a><a href="https://docs.example.com">Docs</a></div>',
  );
  assert.ok(!stripped.includes("alert(1)"));
  assert.ok(!stripped.includes("<script"));
  assert.ok(!stripped.includes("<iframe"));
  assert.ok(!stripped.includes("javascript:"));
  assert.ok(!stripped.includes("onclick"));
  assert.ok(stripped.includes("[Docs](https://docs.example.com)"));

  // Boundary/malformed markdown never loops infinitely.
  assert.deepEqual(logicMod.parseSafeRichBlocks("", "markdown"), []);
  assert.equal(logicMod.parseSafeRichBlocks("```unclosed\nline1", "markdown").length, 1);
  assert.equal(logicMod.parseSafeRichBlocks("\n\n\n", "html").length, 0);

  // Public route gating.
  assert.deepEqual(logicMod.canViewPublicRoute("home", cfg, false), {allowed: true});
  assert.deepEqual(logicMod.canViewPublicRoute("home", {...cfg, backend_mode_enabled: true}, false), {
    allowed: false,
    reason: "backend_mode_redirect",
  });
  assert.deepEqual(logicMod.canViewPublicRoute("home", {...cfg, backend_mode_enabled: true}, true, "user"), {
    allowed: false,
    reason: "backend_mode_redirect",
  });
  assert.deepEqual(logicMod.canViewPublicRoute("home", {...cfg, backend_mode_enabled: true}, true, "admin"), {
    allowed: true,
  });
  assert.deepEqual(logicMod.canViewPublicRoute("model-plaza", cfg, false), {allowed: true});
  assert.deepEqual(
    logicMod.canViewPublicRoute("model-plaza", {...cfg, features: {...cfg.features, model_plaza_require_auth: true}}, false),
    {allowed: false, reason: "auth_required"},
  );
  assert.deepEqual(
    logicMod.canViewPublicRoute("model-plaza", {...cfg, features: {...cfg.features, model_plaza: false}}, true),
    {allowed: false, reason: "feature_disabled"},
  );
});

test("standalone-auth Zod schemas strictly enforce sb2-contract shapes", () => {
  const adminSess = loadFixture("standalone_session_admin.json");

  assert.equal(schemaMod.standaloneLoginResponseSchema.safeParse(adminSess).success, true);
  assert.equal(
    schemaMod.standaloneLoginResponseSchema.safeParse({
      requires_2fa: true,
      challenge_id: "ch-1",
      user_email_masked: "a***@example.com",
    }).success,
    true,
  );
  assert.equal(
    schemaMod.standaloneLoginResponseSchema.safeParse({
      requires_2fa: true,
      challenge_id: "ch-1",
      user_email_masked: "a***@example.com",
      temp_token: "leak",
    }).success,
    false,
  );
  assert.equal(
    schemaMod.standaloneSendCodeResponseSchema.safeParse({ok: true, cooldown_seconds: 60}).success,
    true,
  );
  assert.equal(
    schemaMod.standaloneSendCodeResponseSchema.safeParse({ok: true, cooldown_seconds: -1}).success,
    false,
  );
  assert.equal(
    schemaMod.standaloneRegisterResponseSchema.safeParse({ok: true, requires_login: true}).success,
    true,
  );
  assert.equal(
    schemaMod.standaloneOAuthCompleteResponseSchema.safeParse({requires_email: true, challenge_id: "ch-email"}).success,
    true,
  );
  assert.equal(
    schemaMod.standaloneOAuthCompleteResponseSchema.safeParse({
      requires_email: true,
      challenge_id: "ch-email",
      access_token: "secret",
    }).success,
    false,
  );
  assert.equal(
    schemaMod.standaloneOAuthCompleteEmailResponseSchema.safeParse({
      requires_bind: true,
      challenge_id: "ch-bind",
      email: "bob@example.com",
    }).success,
    true,
  );
  assert.equal(
    schemaMod.standalonePublicKeyUsageSchema.safeParse({
      mode: "quota_limited",
      is_valid: true,
      balance_micros: 1_500_000,
    }).success,
    true,
  );
  assert.equal(
    schemaMod.standalonePublicKeyUsageSchema.safeParse({
      mode: "quota_limited",
      is_valid: true,
      balance_micros: 1_500_000,
      extra: true,
    }).success,
    false,
  );
});
