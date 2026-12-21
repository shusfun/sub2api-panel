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
const repoDir = resolve(webDir, "..");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;

const truthTablePath = join(repoDir, "internal", "platform", "testdata", "permission_truth_table.json");
const truthTable = JSON.parse(readFileSync(truthTablePath, "utf8"));
const pageWriteActionsPath = join(repoDir, "internal", "platform", "testdata", "page_write_actions.json");
const pageWriteActions = JSON.parse(readFileSync(pageWriteActionsPath, "utf8"));

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-page-perms-"));
let permMod;
let authMod;
let affTablesMod;

function transpile(srcPath, outName, replacements = {}) {
  const src = readFileSync(srcPath, "utf8");
  const {outputText, diagnostics} = ts.transpileModule(src, {
    fileName: srcPath,
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (diagnostics?.length) {
    throw new Error(`Transpile failed for ${outName}: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let code = outputText;
  for (const [from, to] of Object.entries(replacements)) {
    code = code.replaceAll(from, to);
  }
  const outPath = join(tmpRoot, outName);
  writeFileSync(outPath, code, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const fleetIdUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "fleet-id.ts"), "fleet-id.mjs", {'"zod"': JSON.stringify(zodUrl)})).href;
  const commonUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "common.ts"), "common.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./fleet-id"': JSON.stringify(fleetIdUrl),
  })).href;
  const authPath = transpile(join(webDir, "src", "schemas", "auth.ts"), "auth.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./common"': JSON.stringify(commonUrl),
    '"./fleet-id"': JSON.stringify(fleetIdUrl),
  });
  const authUrl = pathToFileURL(authPath).href;
  const permPath = transpile(join(webDir, "src", "app", "page-permissions.ts"), "page-permissions.mjs", {
    '"../schemas/auth"': JSON.stringify(authUrl),
  });

  const jsxStub = pathToFileURL(join(tmpRoot, "jsx-stub.mjs")).href;
  writeFileSync(join(tmpRoot, "jsx-stub.mjs"), "export const jsx = () => null; export const jsxs = () => null; export const Fragment = Symbol('Fragment');\n", "utf8");
  const formatUrl = pathToFileURL(transpile(join(webDir, "src", "lib", "format.ts"), "format.mjs")).href;
  const moneyUrl = pathToFileURL(transpile(join(webDir, "src", "lib", "money.ts"), "money.mjs")).href;
  const currencyUrl = pathToFileURL(transpile(join(webDir, "src", "features", "billing", "currency-display.ts"), "currency-display.mjs", {
    '"@/lib/money"': JSON.stringify(moneyUrl),
  })).href;
  const uiStub = pathToFileURL(join(tmpRoot, "ui-stub.mjs")).href;
  writeFileSync(join(tmpRoot, "ui-stub.mjs"), "export const Badge = () => null; export const EntityLink = () => null;\n", "utf8");
  const affiliatesSchemaUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "affiliates.ts"), "affiliates.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./common"': JSON.stringify(commonUrl),
  })).href;
  const affTablesPath = transpile(join(webDir, "src", "features", "users", "affiliates", "affiliate-tables.tsx"), "affiliate-tables.mjs", {
    '"react/jsx-runtime"': JSON.stringify(jsxStub),
    '"zod"': JSON.stringify(zodUrl),
    '"@/features/billing/currency-display"': JSON.stringify(currencyUrl),
    '"@/lib/format"': JSON.stringify(formatUrl),
    '"@/lib/money"': JSON.stringify(moneyUrl),
    '"@/ui"': JSON.stringify(uiStub),
    '"@/schemas"': JSON.stringify(affiliatesSchemaUrl),
  });

  authMod = await import(authUrl);
  permMod = await import(pathToFileURL(permPath).href);
  affTablesMod = await import(pathToFileURL(affTablesPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

function buildSession(op) {
  return {
    mode: "center",
    authenticated: true,
    setup_required: false,
    operator_id: op.id,
    email: `${op.role_code}@panel.test`,
    display_name: op.role_code,
    role_code: op.role_code,
    csrf: "csrf-test",
    step_up_enabled: false,
    totp_enabled: false,
    permissions: {
      all_actions: [...truthTable.all_actions],
      role_rules: structuredClone(truthTable.role_rules),
      effective: op.expected_effective.map(rule => ({
        role_code: rule.role_code,
        site_key: rule.site_key,
        actions: [...(truthTable.role_rules[rule.role_code] ?? [])],
      })),
    },
    session_id: 1,
    remember: false,
    expires_at: "2026-12-21T00:00:00Z",
    absolute_expires_at: "2026-12-27T00:00:00Z",
  };
}

function truthTableCanAccess(op, rule, siteKey) {
  if (rule.kind === "public") return true;
  if (!op || op.status !== "active" || op.id <= 0) return false;
  const matchRule = (effRule, action, targetSiteKey) => {
    const allowedActions = truthTable.role_rules[effRule.role_code];
    if (!allowedActions || !allowedActions.includes(action)) return false;
    if (effRule.site_key === "") return true;
    return targetSiteKey !== "" && effRule.site_key === targetSiteKey;
  };
  if (rule.kind === "global") {
    return op.expected_effective.some(eff => matchRule(eff, rule.action, ""));
  }
  if (rule.kind === "any") {
    return rule.actions.some(action =>
      op.expected_effective.some(eff => {
        const allowed = truthTable.role_rules[eff.role_code];
        return Boolean(allowed && allowed.includes(action));
      }),
    );
  }
  if (siteKey) {
    return rule.actions.some(action => op.expected_effective.some(eff => matchRule(eff, action, siteKey)));
  }
  return rule.actions.some(action =>
    op.expected_effective.some(eff => {
      const allowed = truthTable.role_rules[eff.role_code];
      return Boolean(allowed && allowed.includes(action));
    }),
  );
}

test("PAGE_PERMISSIONS matches truth table across 4 roles, issuer, disabled ops, and site scopes", () => {
  const {PAGE_PERMISSIONS, canAccessPage} = permMod;
  const operatorKeys = [
    "owner",
    "op_all",
    "op_site_alpha",
    "viewer_site_alpha",
    "issuer_site_beta",
    "disabled_operator",
    "no_grant_op",
  ];
  const siteKeys = ["", "site-alpha", "site-beta"];
  const pages = Object.keys(PAGE_PERMISSIONS);
  assert.ok(pages.length >= 17, "expected all legacy and system pages to declare permissions");

  for (const opKey of operatorKeys) {
    const op = truthTable.operators[opKey];
    assert.ok(op, `missing operator ${opKey}`);
    const session = buildSession(op);
    assert.equal(authMod.centerSessionSchema.safeParse(session).success, true, `${opKey} session should match strict schema without admin field`);

    for (const pageId of pages) {
      const rule = PAGE_PERMISSIONS[pageId];
      for (const siteKey of siteKeys) {
        const got = canAccessPage(session, pageId, siteKey);
        const want = truthTableCanAccess(op, rule, siteKey);
        assert.equal(
          got,
          want,
          `canAccessPage(${opKey}, ${pageId}, ${JSON.stringify(siteKey)}) = ${got}, want ${want}`,
        );
      }
    }
  }

  // Spot-check key D1/D2 scenarios explicitly:
  const ops = buildSession(truthTable.operators.op_all);
  const opsSite = buildSession(truthTable.operators.op_site_alpha);
  const viewer = buildSession(truthTable.operators.viewer_site_alpha);
  const issuer = buildSession(truthTable.operators.issuer_site_beta);

  // ops / ops-site / viewer can open legacy management pages on authorized sites (no blank screen).
  for (const pageId of ["accounts", "groups", "proxies", "codes", "manage-announcements", "risk-control", "subscriptions", "channels", "upstream-rules", "affiliates", "usage", "patrol", "audit-logs", "site-settings"]) {
    assert.equal(canAccessPage(ops, pageId, "site-alpha"), true, `ops should access ${pageId}`);
    assert.equal(canAccessPage(opsSite, pageId, "site-alpha"), true, `ops-site should access ${pageId} at site-alpha`);
    assert.equal(canAccessPage(viewer, pageId, "site-alpha"), true, `viewer should access ${pageId} at site-alpha (read-only)`);
  }
  // ops-site & viewer are denied on unauthorized site-beta.
  for (const pageId of ["accounts", "groups", "proxies", "codes", "usage", "patrol", "affiliates"]) {
    assert.equal(canAccessPage(opsSite, pageId, "site-beta"), false, `ops-site must be denied ${pageId} at site-beta`);
    assert.equal(canAccessPage(viewer, pageId, "site-beta"), false, `viewer must be denied ${pageId} at site-beta`);
  }
  // plugins requires global system.settings (owner only).
  assert.equal(canAccessPage(buildSession(truthTable.operators.owner), "plugins", ""), true);
  assert.equal(canAccessPage(ops, "plugins", ""), false);
  assert.equal(canAccessPage(opsSite, "plugins", "site-alpha"), false);
  assert.equal(canAccessPage(viewer, "plugins", "site-alpha"), false);

  // issuer can access codes at site-beta, denied at site-alpha and denied on pool/user/audit pages.
  assert.equal(canAccessPage(issuer, "codes", "site-beta"), true);
  assert.equal(canAccessPage(issuer, "codes", "site-alpha"), false);
  assert.equal(canAccessPage(issuer, "accounts", "site-beta"), false);
  assert.equal(canAccessPage(issuer, "affiliates", "site-beta"), false);
  assert.equal(canAccessPage(issuer, "audit-logs", ""), false);
});

test("canAccessPage treats standalone admin as owner and denies standalone user on all pages", () => {
  const {PAGE_PERMISSIONS, canAccessPage} = permMod;
  const pages = Object.keys(PAGE_PERMISSIONS);
  const standaloneAdmin = {
    mode: "standalone",
    authenticated: true,
    official_role: "admin",
    site_key: "site-alpha",
    user_id: "1",
    email: "admin@site.test",
    username: "admin",
    display_name: "Admin",
    balance_micros: 0,
    csrf: "csrf-test",
    totp_enabled: false,
    step_up_enabled: false,
    permissions: {all_actions: [], role_rules: {}, effective: []},
    expires_at: "2026-12-21T00:00:00Z",
    absolute_expires_at: "2026-12-27T00:00:00Z",
  };
  const standaloneUser = {...standaloneAdmin, official_role: "user", user_id: "2", email: "user@site.test"};
  assert.equal(authMod.standaloneSessionSchema.safeParse(standaloneAdmin).success, true);
  assert.equal(authMod.standaloneSessionSchema.safeParse(standaloneUser).success, true);

  for (const pageId of pages) {
    for (const siteKey of ["", "site-alpha", "site-beta"]) {
      assert.equal(canAccessPage(standaloneAdmin, pageId, siteKey), true, `standalone admin must access ${pageId}`);
      assert.equal(canAccessPage(standaloneUser, pageId, siteKey), false, `standalone user must be denied ${pageId}`);
      assert.equal(canAccessPage(null, pageId, siteKey), false);
      assert.equal(canAccessPage(undefined, pageId, siteKey), false);
    }
  }
});

test("PAGE_PERMISSIONS writeActions match backend fixture and 4-role x site scope matrix", () => {
  const {PAGE_PERMISSIONS, getPageAccess, canActionAt, canActionAny} = permMod;
  const declaredPages = Object.keys(PAGE_PERMISSIONS).sort();
  const fixturePages = Object.keys(pageWriteActions.pages).sort();
  assert.deepEqual(declaredPages, fixturePages, "PAGE_PERMISSIONS keys must match page_write_actions.json");

  for (const pageId of fixturePages) {
    const got = PAGE_PERMISSIONS[pageId].writeActions;
    const want = Object.fromEntries(
      Object.entries(pageWriteActions.pages[pageId].write_actions).map(([key, spec]) => [
        key,
        {action: spec.action, scope: spec.scope},
      ]),
    );
    assert.deepEqual(got, want, `writeActions mismatch for page ${pageId}`);
  }

  const roles = ["owner", "op_all", "op_site_alpha", "viewer_site_alpha", "issuer_site_beta", "disabled_operator", "no_grant_op"];
  const siteKeys = ["", "site-alpha", "site-beta"];
  const matchAt = (op, action, targetSiteKey) => {
    if (!op || op.status !== "active" || op.id <= 0) return false;
    return op.expected_effective.some(eff => {
      const allowed = truthTable.role_rules[eff.role_code];
      if (!allowed || !allowed.includes(action)) return false;
      if (eff.site_key === "") return true;
      return targetSiteKey !== "" && eff.site_key === targetSiteKey;
    });
  };

  for (const opKey of roles) {
    const op = truthTable.operators[opKey];
    const session = buildSession(op);
    for (const pageId of fixturePages) {
      const writeActions = PAGE_PERMISSIONS[pageId].writeActions;
      for (const siteKey of siteKeys) {
        const access = getPageAccess(session, pageId, siteKey);
        assert.equal(access.can("unknown_write_key"), false);
        for (const [writeKey, spec] of Object.entries(writeActions)) {
          const want = spec.scope === "global"
            ? matchAt(op, spec.action, "")
            : (siteKey !== "" && matchAt(op, spec.action, siteKey));
          assert.equal(
            access.can(writeKey),
            want,
            `getPageAccess(${opKey}, ${pageId}, ${JSON.stringify(siteKey)}).can(${writeKey}) = ${access.can(writeKey)}, want ${want}`,
          );
        }
      }
    }
    assert.equal(canActionAt(session, "pool.write", "site-alpha"), matchAt(op, "pool.write", "site-alpha"));
    assert.equal(canActionAny(session, "batch.execute"), op.expected_effective.some(eff => truthTable.role_rules[eff.role_code]?.includes("batch.execute")));
  }

  // Explicit V6 N1 viewer regression assertions across all write pages including users.
  const viewer = buildSession(truthTable.operators.viewer_site_alpha);
  for (const pageId of ["accounts", "groups", "proxies", "codes", "manage-announcements", "risk-control", "subscriptions", "users", "channels", "upstream-rules"]) {
    const access = getPageAccess(viewer, pageId, "site-alpha");
    assert.equal(access.canRead, true, `viewer should still read ${pageId} at authorized site`);
    for (const writeKey of Object.keys(PAGE_PERMISSIONS[pageId].writeActions)) {
      assert.equal(access.can(writeKey), false, `viewer must NOT be allowed ${pageId}.${writeKey}`);
    }
  }

  // Standalone admin acts as owner for every write action; standalone user is denied all.
  const standaloneAdmin = {
    mode: "standalone",
    authenticated: true,
    official_role: "admin",
    site_key: "site-alpha",
    user_id: "1",
    email: "admin@site.test",
    username: "admin",
    display_name: "Admin",
    balance_micros: 0,
    csrf: "csrf-test",
    totp_enabled: false,
    step_up_enabled: false,
    permissions: {all_actions: [], role_rules: {}, effective: []},
    expires_at: "2026-12-21T00:00:00Z",
    absolute_expires_at: "2026-12-27T00:00:00Z",
  };
  const standaloneUser = {...standaloneAdmin, official_role: "user"};
  for (const pageId of fixturePages) {
    for (const writeKey of Object.keys(PAGE_PERMISSIONS[pageId].writeActions)) {
      assert.equal(getPageAccess(standaloneAdmin, pageId, "site-alpha").can(writeKey), true);
      assert.equal(getPageAccess(standaloneUser, pageId, "site-alpha").can(writeKey), false);
    }
  }
});

test("workspace and standalone-workspace share admin-pages registry guarded by canAccessPage", () => {
  const workspaceSrc = readFileSync(join(webDir, "src", "app", "workspace.tsx"), "utf8");
  const standaloneSrc = readFileSync(join(webDir, "src", "app", "standalone-workspace.tsx"), "utf8");
  const adminPagesSrc = readFileSync(join(webDir, "src", "app", "admin-pages.tsx"), "utf8");
  const adminMapSrc = readFileSync(join(webDir, "src", "app", "admin-page-map.ts"), "utf8");

  for (const [name, src] of [
    ["workspace.tsx", workspaceSrc],
    ["standalone-workspace.tsx", standaloneSrc],
    ["admin-pages.tsx", adminPagesSrc],
  ]) {
    assert.doesNotMatch(src, /session\.admin\b/, `${name} must not reference session.admin`);
    assert.doesNotMatch(src, /session\[["']admin["']\]/, `${name} must not reference session['admin']`);
  }
  assert.match(workspaceSrc, /renderCenterAdminPage/);
  assert.match(standaloneSrc, /renderStandaloneAdminPage/);
  assert.match(adminPagesSrc, /NoPermissionState/);
  assert.match(adminPagesSrc, /canAccessPage/);
  for (const pageId of Object.keys(permMod.PAGE_PERMISSIONS)) {
    if (pageId === "users") continue;
    if (pageId === "plugins") {
      // Built-in modules live under /admin/settings (system.settings), while /admin/plugins serves gateway-plugins.
      continue;
    }
    assert.match(
      adminMapSrc,
      new RegExp(`permissionPage:\\s*"${pageId}"`),
      `admin-page-map.ts must declare permissionPage "${pageId}"`,
    );
  }

  const systemSrc = readFileSync(join(webDir, "src", "features", "fleet", "system", "index.tsx"), "utf8");
  assert.doesNotMatch(systemSrc, /adminOnly/);
  assert.doesNotMatch(systemSrc, /session\.admin/);
  assert.match(systemSrc, /canAccessPage/);
});

test("usage dashboard never branches to terminal-user /api/usage endpoints", () => {
  const usageIndex = readFileSync(join(webDir, "src", "features", "observe", "usage", "index.tsx"), "utf8");
  assert.doesNotMatch(usageIndex, /["']\/usage["']/);
  assert.match(usageIndex, /const root = "\/admin\/usage";/);
  assert.doesNotMatch(usageIndex, /\badmin\s*[:=?]|!\s*admin\b|\badmin\s*&&/);
  const usageResults = readFileSync(join(webDir, "src", "features", "observe", "usage", "usage-results.tsx"), "utf8");
  assert.doesNotMatch(usageResults, /\badmin\s*[:=?]|!\s*admin\b|\badmin\s*&&/);
  const planPicker = readFileSync(join(webDir, "src", "ui", "domain", "plan-picker.tsx"), "utf8");
  assert.doesNotMatch(planPicker, /\/key-groups/);
});

test("affiliate order status and transfer action formatters translate known values and fall back to 未知", () => {
  const {formatAffiliateOrderStatus, formatAffiliateTransferAction} = affTablesMod;
  assert.equal(formatAffiliateOrderStatus("paid"), "已付款");
  assert.equal(formatAffiliateOrderStatus("PAID"), "已付款");
  assert.equal(formatAffiliateOrderStatus("pending"), "待支付");
  assert.equal(formatAffiliateOrderStatus("refunded"), "已退款");
  assert.equal(formatAffiliateOrderStatus(""), "未知");
  assert.equal(formatAffiliateOrderStatus(null), "未知");
  assert.equal(formatAffiliateOrderStatus(undefined), "未知");
  assert.equal(formatAffiliateOrderStatus("mystery_state"), "未知");
  assert.equal(formatAffiliateOrderStatus("toString"), "未知");

  assert.equal(formatAffiliateTransferAction("transfer_to_balance"), "转出至余额");
  assert.equal(formatAffiliateTransferAction("withdraw"), "转出至余额");
  assert.equal(formatAffiliateTransferAction("rebate"), "推广返利");
  assert.equal(formatAffiliateTransferAction("clear"), "清除记录");
  assert.equal(formatAffiliateTransferAction(""), "未知");
  assert.equal(formatAffiliateTransferAction(null), "未知");
  assert.equal(formatAffiliateTransferAction("unknown_action"), "未知");
  assert.equal(formatAffiliateTransferAction("constructor"), "未知");

  const {formatAffiliatePayAmount} = affTablesMod;
  assert.equal(formatAffiliatePayAmount(32_500_000, "USD"), "$32.50");
  assert.equal(formatAffiliatePayAmount(0, "usd"), "$0.00");
  assert.equal(formatAffiliatePayAmount(32_500_000, "CNY"), "未知");
  assert.equal(formatAffiliatePayAmount(32_500_000, undefined), "未知");
  assert.equal(formatAffiliatePayAmount(32_500_000, ""), "未知");
  assert.equal(formatAffiliatePayAmount(null, "USD"), "未知");
  assert.equal(formatAffiliatePayAmount(Number.NaN, "USD"), "未知");
});
