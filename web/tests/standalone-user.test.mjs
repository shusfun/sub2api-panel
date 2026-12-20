import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const fixturesDir = join(webDir, "scripts", "fixtures");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-standalone-user-"));

let userLogicMod;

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
  let rewritten = outputText;
  for (const [pattern, replacement] of rewrites) {
    rewritten = rewritten.replace(pattern, replacement);
  }
  const outPath = join(tmpRoot, `${outName}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  transpileFile(join(webDir, "src", "app", "route-tables.ts"), "route-tables");
  transpileFile(join(webDir, "src", "app", "standalone-nav.ts"), "standalone-nav", [
    [/from\s+"\.\/route-tables"/g, 'from "./route-tables.mjs"'],
  ]);
  transpileFile(join(webDir, "src", "lib", "money.ts"), "money");
  transpileFile(join(webDir, "src", "features", "standalone", "user", "logic.ts"), "user-logic", [
    [/from\s+"\.\.\/\.\.\/\.\.\/app\/route-tables"/g, 'from "./route-tables.mjs"'],
    [/from\s+"\.\.\/\.\.\/\.\.\/app\/standalone-nav"/g, 'from "./standalone-nav.mjs"'],
    [/from\s+"\.\.\/\.\.\/\.\.\/lib\/money"/g, 'from "./money.mjs"'],
  ]);
  userLogicMod = await import(pathToFileURL(join(tmpRoot, "user-logic.mjs")).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

function loadConfigFixture() {
  return JSON.parse(readFileSync(join(fixturesDir, "standalone_config.json"), "utf8"));
}

test("key plaintext reveal state is populated only on reveal and wiped immediately on close", () => {
  let state = userLogicMod.INITIAL_KEY_REVEAL_STATE;
  assert.equal(state.open, false);
  assert.equal(state.key, null);

  state = userLogicMod.reduceKeyRevealState(state, {
    type: "reveal",
    key: "  sk-one-time-secret-1234  ",
    name: "Prod Key",
    keyMasked: "••••••••1234",
  });
  assert.equal(state.open, true);
  assert.equal(state.key, "sk-one-time-secret-1234");
  assert.equal(state.keyMasked, "••••••••1234");

  state = userLogicMod.reduceKeyRevealState(state, {type: "close"});
  assert.equal(state.open, false);
  assert.equal(state.key, null);
  assert.equal(state.name, "");
  assert.equal(state.keyMasked, "");

  // Blank or whitespace-only plaintext never opens the reveal dialog.
  state = userLogicMod.reduceKeyRevealState(state, {
    type: "reveal",
    key: "   ",
    name: "Empty",
    keyMasked: "",
  });
  assert.equal(state.open, false);
  assert.equal(state.key, null);

  // Reset also clears any lingering secret.
  state = userLogicMod.reduceKeyRevealState(
    {open: true, key: "sk-secret", name: "X", keyMasked: "••••"},
    {type: "reset"},
  );
  assert.equal(state.open, false);
  assert.equal(state.key, null);
});

test("buildImplementedStandaloneUserNav enforces feature switches and hides deferred routes", () => {
  const fullCfg = loadConfigFixture();
  const ids = sections => sections.flatMap(s => s.items.map(i => i.id));

  const fullNav = userLogicMod.buildImplementedStandaloneUserNav(fullCfg);
  const fullIds = ids(fullNav);
  assert.deepEqual(
    fullIds,
    ["dashboard", "keys", "usage", "model-plaza", "available-channels", "subscriptions", "redeem", "profile"],
  );
  for (const hidden of ["batch-image", "monitor", "purchase", "orders", "affiliate", "custom-faq"]) {
    assert.ok(!fullIds.includes(hidden), `deferred item ${hidden} must stay hidden in nav`);
  }

  // Backend mode hides keys.
  const backendIds = ids(userLogicMod.buildImplementedStandaloneUserNav({
    ...fullCfg,
    backend_mode_enabled: true,
  }));
  assert.ok(!backendIds.includes("keys"));

  // Disabling discover flags removes the whole discover section heading.
  const noDiscover = userLogicMod.buildImplementedStandaloneUserNav({
    ...fullCfg,
    features: {
      ...fullCfg.features,
      model_plaza: false,
      available_channels: false,
      subscription: false,
    },
  });
  assert.ok(!noDiscover.some(s => s.id === "discover"));
  assert.deepEqual(ids(noDiscover), ["dashboard", "keys", "usage", "redeem", "profile"]);

  // Missing / dirty config fails closed.
  for (const dirty of [undefined, null, {}, {features: null}]) {
    assert.deepEqual(
      ids(userLogicMod.buildImplementedStandaloneUserNav(dirty)),
      ["dashboard", "keys", "usage", "redeem", "profile"],
    );
  }
});

test("checkUserRouteAccess gates implemented, switch-controlled, and deferred routes", () => {
  const fullCfg = loadConfigFixture();
  const offCfg = {
    ...fullCfg,
    backend_mode_enabled: true,
    features: {
      ...fullCfg.features,
      available_channels: false,
      model_plaza: false,
      subscription: false,
    },
  };

  for (const always of ["dashboard", "usage", "redeem", "profile"]) {
    assert.equal(userLogicMod.checkUserRouteAccess(always, fullCfg), "render");
    assert.equal(userLogicMod.checkUserRouteAccess(always, offCfg), "render");
  }

  assert.equal(userLogicMod.checkUserRouteAccess("keys", fullCfg), "render");
  assert.equal(userLogicMod.checkUserRouteAccess("keys", offCfg), "feature_disabled");
  assert.equal(userLogicMod.checkUserRouteAccess("subscriptions", fullCfg), "render");
  assert.equal(userLogicMod.checkUserRouteAccess("subscriptions", offCfg), "feature_disabled");
  assert.equal(userLogicMod.checkUserRouteAccess("available-channels", fullCfg), "render");
  assert.equal(userLogicMod.checkUserRouteAccess("available-channels", offCfg), "feature_disabled");
  assert.equal(userLogicMod.checkUserRouteAccess("model-plaza", fullCfg), "render");
  assert.equal(userLogicMod.checkUserRouteAccess("model-plaza", offCfg), "feature_disabled");

  const deferred = [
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
  ];
  for (const page of deferred) {
    assert.equal(userLogicMod.checkUserRouteAccess(page, fullCfg), "deferred", `${page} must be deferred`);
  }
});

test("money formatting uses single USD '$' format and never emits 'US$' or falls back to 0", () => {
  assert.equal(userLogicMod.formatUserMoneyMicros(12_340_000), "$12.34");
  assert.equal(userLogicMod.formatUserMoneyMicros(0), "$0.00");
  assert.equal(userLogicMod.formatUserMoneyMicros(-5_000_000), "-$5.00");
  assert.equal(userLogicMod.formatUserMoneyMicros(null), "未知");
  assert.equal(userLogicMod.formatUserMoneyMicros(undefined), "未知");
  assert.equal(userLogicMod.formatUserMoneyMicros(Number.NaN), "未知");
  assert.equal(userLogicMod.formatUserMoneyMicros(Number.POSITIVE_INFINITY), "未知");

  assert.equal(userLogicMod.formatUserMoney(12.345), "$12.35");
  assert.equal(userLogicMod.formatUserMoney(0.001234, true), "$0.001234");
  assert.equal(userLogicMod.formatUserMoney(0), "$0.00");
  assert.equal(userLogicMod.formatUserMoney(-1.5), "-$1.50");
  assert.equal(userLogicMod.formatUserMoney(null), "未知");
  assert.equal(userLogicMod.formatUserMoney(undefined), "未知");
  assert.equal(userLogicMod.formatUserMoney(Number.NaN), "未知");
  assert.ok(!userLogicMod.formatUserMoney(10).includes("US$"));
  assert.ok(!userLogicMod.formatUserMoneyMicros(10_000_000).includes("US$"));
});

test("error code and status labels return Chinese or '未知' without leaking raw codes", () => {
  assert.equal(userLogicMod.formatUserErrorCode("rate_limited"), "请求过于频繁，请稍后再试。");
  assert.equal(userLogicMod.formatUserErrorCode("totp_invalid"), "动态验证码不正确，请重新输入。");
  assert.equal(userLogicMod.formatUserErrorCode("invalid_upstream"), "站点返回数据异常，请稍后重试。");
  assert.equal(userLogicMod.formatUserErrorCode("totally_unknown_code"), "未知");
  assert.equal(userLogicMod.formatUserErrorCode(""), "未知");
  assert.equal(userLogicMod.formatUserErrorCode(null), "未知");

  assert.equal(userLogicMod.formatUserStatusLabel("active"), "正常");
  assert.equal(userLogicMod.formatUserStatusLabel("quota_exhausted"), "额度耗尽");
  assert.equal(userLogicMod.formatUserStatusLabel("weird_status"), "未知");
  assert.equal(userLogicMod.formatUserStatusLabel(null), "未知");
  assert.equal(userLogicMod.formatRedeemTypeLabel("balance"), "余额");
  assert.equal(userLogicMod.formatRedeemTypeLabel("other"), "未知");
  assert.equal(userLogicMod.formatSubscriptionTypeLabel("subscription"), "订阅");
  assert.equal(userLogicMod.formatSubscriptionTypeLabel("mystery"), "未知");
});

test("classifyTotpQrUrl accepts safe image URLs and otpauth URIs while rejecting unsafe schemes", () => {
  assert.equal(
    userLogicMod.classifyTotpQrUrl("data:image/png;base64,iVBORw0KGgo=").kind,
    "image",
  );
  assert.equal(
    userLogicMod.classifyTotpQrUrl("https://example.com/totp-qr.png").kind,
    "image",
  );
  assert.equal(
    userLogicMod.classifyTotpQrUrl("otpauth://totp/Sub2API:user@example.com?secret=BASE32").kind,
    "otpauth",
  );
  for (const unsafe of ["", "  ", null, undefined, "javascript:alert(1)", "data:text/html,<script>", "ftp://example.com/qr"]) {
    assert.equal(userLogicMod.classifyTotpQrUrl(unsafe).kind, "invalid");
  }
});

test("key payload builders stay within allowlist and countUnreadAnnouncements counts missing read_at", () => {
  const created = userLogicMod.buildCreateKeyPayload({
    name: "  My App  ",
    groupId: "12",
    customKey: "",
    quota: "50",
    expiresInDays: "30",
    ipWhitelist: ["1.2.3.4"],
    ipBlacklist: [],
    rateLimit5h: "5",
    rateLimit1d: "",
    rateLimit7d: "0",
  });
  assert.equal(created.name, "My App");
  assert.equal(created.group_id, "12");
  assert.equal(created.quota, 50);
  assert.equal(created.expires_in_days, 30);
  assert.equal(created.rate_limit_5h, 5);
  assert.equal(created.rate_limit_7d, 0);
  assert.ok(!("key" in created));
  assert.ok(!("custom_key" in created));

  const updated = userLogicMod.buildUpdateKeyPayload({
    name: "Updated",
    groupId: "",
    status: "inactive",
    quota: "0",
    resetQuota: true,
    expiresAt: "",
    ipWhitelist: [],
    ipBlacklist: ["10.0.0.0/8"],
    rateLimit5h: "0",
    rateLimit1d: "0",
    rateLimit7d: "0",
    resetRateLimitUsage: false,
  });
  assert.equal(updated.group_id, null);
  assert.equal(updated.status, "inactive");
  assert.equal(updated.reset_quota, true);
  assert.equal(updated.expires_at, null);
  assert.ok(!("key" in updated));
  assert.ok(!("reset_rate_limit_usage" in updated));

  assert.throws(() => userLogicMod.buildCreateKeyPayload({
    name: "",
    groupId: "",
    customKey: "",
    quota: "",
    expiresInDays: "",
    ipWhitelist: [],
    ipBlacklist: [],
    rateLimit5h: "",
    rateLimit1d: "",
    rateLimit7d: "",
  }));
  assert.throws(() => userLogicMod.buildCreateKeyPayload({
    name: "Bad Quota",
    groupId: "",
    customKey: "",
    quota: "-1",
    expiresInDays: "",
    ipWhitelist: [],
    ipBlacklist: [],
    rateLimit5h: "",
    rateLimit1d: "",
    rateLimit7d: "",
  }));

  assert.equal(userLogicMod.countUnreadAnnouncements([{read_at: null}, {read_at: "2026-01-01"}, {}]), 2);
});

test("buildUpdateProfilePayload keeps exact allowlist and buildTotpProofPayload handles email/password branches", () => {
  const profilePayload = userLogicMod.buildUpdateProfilePayload({
    username: "  alice  ",
    avatarUrl: "https://cdn.example.test/a.png",
    balanceNotifyEnabled: true,
    balanceNotifyThreshold: "12.5",
  });
  assert.deepEqual(profilePayload, {
    username: "alice",
    avatar_url: "https://cdn.example.test/a.png",
    balance_notify_enabled: true,
    balance_notify_threshold: 12.5,
  });
  assert.ok(!("balance_notify_threshold_type" in profilePayload));
  assert.ok(!("balance_notify_extra_emails" in profilePayload));

  const clearedThreshold = userLogicMod.buildUpdateProfilePayload({
    username: "bob",
    avatarUrl: "",
    balanceNotifyEnabled: false,
    balanceNotifyThreshold: "",
  });
  assert.equal(clearedThreshold.balance_notify_threshold, null);

  assert.throws(() => userLogicMod.buildUpdateProfilePayload({
    username: "bad",
    avatarUrl: "javascript:alert(1)",
    balanceNotifyEnabled: false,
    balanceNotifyThreshold: "",
  }));
  assert.throws(() => userLogicMod.buildUpdateProfilePayload({
    username: "bad",
    avatarUrl: "",
    balanceNotifyEnabled: true,
    balanceNotifyThreshold: "-1",
  }));

  assert.deepEqual(
    userLogicMod.buildTotpProofPayload("email", {emailCode: " 123456 ", password: "ignored"}),
    {email_code: "123456"},
  );
  assert.deepEqual(
    userLogicMod.buildTotpProofPayload("password", {password: "secret", emailCode: "123456"}),
    {password: "secret"},
  );
  assert.throws(() => userLogicMod.buildTotpProofPayload("email", {emailCode: "12345"}));
  assert.throws(() => userLogicMod.buildTotpProofPayload("email", {emailCode: "abcdef"}));
  assert.throws(() => userLogicMod.buildTotpProofPayload("password", {password: ""}));
});
