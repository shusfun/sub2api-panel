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
const fixturesDir = join(webDir, "scripts", "fixtures");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-standalone-foundation-"));
let commonMod;
let authMod;
let routeTablesMod;
let standaloneNavMod;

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
  transpileFile(join(webDir, "src", "app", "standalone-nav.ts"), "standalone-nav", [
    [/from\s+"\.\.\/schemas\/common"/g, 'from "./common.mjs"'],
  ]);
  commonMod = await import(pathToFileURL(join(tmpRoot, "common.mjs")).href);
  authMod = await import(pathToFileURL(join(tmpRoot, "auth.mjs")).href);
  routeTablesMod = await import(pathToFileURL(join(tmpRoot, "route-tables.mjs")).href);
  standaloneNavMod = await import(pathToFileURL(join(tmpRoot, "standalone-nav.mjs")).href);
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

function parseGoSwitchPaths(goSrc, funcName) {
  const fnMatch = new RegExp(`func ${funcName}\\([^)]*\\) bool \\{([\\s\\S]*?)\\n\\}`).exec(goSrc);
  assert.ok(fnMatch, `function ${funcName} not found in spa.go`);
  const body = fnMatch[1];
  const defaultIdx = body.indexOf("default:");
  const casesPart = defaultIdx >= 0 ? body.slice(0, defaultIdx) : body;
  const set = new Set();
  for (const m of casesPart.matchAll(/"(\/[^"]*)"/g)) {
    set.add(m[1]);
  }
  return set;
}

test("route tables stay in sync with Go router/spa.go for both center and standalone", () => {
  const spaSrc = readFileSync(join(repoDir, "internal", "server", "router", "spa.go"), "utf8");
  const goCenter = parseGoSwitchPaths(spaSrc, "IsCenterDocumentRoute");
  const goStandalone = parseGoSwitchPaths(spaSrc, "IsStandaloneDocumentRoute");

  const feCenter = new Set([
    ...Object.values(routeTablesMod.CENTER_PUBLIC_PATHS),
    ...Object.values(routeTablesMod.CENTER_WORKSPACE_PATHS),
  ]);
  const feStandalone = new Set([
    ...Object.values(routeTablesMod.STANDALONE_PUBLIC_PATHS),
    ...Object.values(routeTablesMod.STANDALONE_USER_PATHS),
    ...Object.values(routeTablesMod.STANDALONE_ADMIN_PATHS),
  ]);

  for (const path of feCenter) {
    assert.ok(goCenter.has(path), `center frontend path ${path} missing from Go IsCenterDocumentRoute`);
  }
  for (const path of goCenter) {
    if (path === "/index.html" || path === "/_ui" || path === "/admin/ops" || path === "/admin/users") continue;
    assert.ok(feCenter.has(path), `Go center path ${path} missing from frontend center table`);
  }

  for (const path of feStandalone) {
    assert.ok(goStandalone.has(path), `standalone frontend path ${path} missing from Go IsStandaloneDocumentRoute`);
  }
  for (const path of goStandalone) {
    if (path === "/index.html" || path === "/_ui") continue;
    assert.ok(feStandalone.has(path), `Go standalone path ${path} missing from frontend standalone table`);
  }

  // Ensure multi-site routes never leak into standalone.
  for (const multiOnly of ["/sites", "/users", "/supply", "/supply/accounts", "/jobs", "/upgrade", "/system", "/admin/backups", "/admin/upstream-rules"]) {
    assert.ok(!feStandalone.has(multiOnly), `${multiOnly} must not be in standalone table`);
    assert.ok(!goStandalone.has(multiOnly), `${multiOnly} must not be in Go standalone routes`);
  }
});

test("matchStandaloneRoute matches official routes, aliases, dynamics, and rejects multi-site routes", () => {
  for (const path of Object.values(routeTablesMod.STANDALONE_PUBLIC_PATHS)) {
    const m = routeTablesMod.matchStandaloneRoute(path);
    assert.ok(m && m.area === "public", `expected public match for ${path}`);
  }
  for (const path of Object.values(routeTablesMod.STANDALONE_USER_PATHS)) {
    const m = routeTablesMod.matchStandaloneRoute(path);
    assert.ok(m && m.area === "user", `expected user match for ${path}`);
  }
  for (const path of Object.values(routeTablesMod.STANDALONE_ADMIN_PATHS)) {
    const m = routeTablesMod.matchStandaloneRoute(path);
    assert.ok(m && m.area === "admin", `expected admin match for ${path}`);
  }

  assert.equal(routeTablesMod.matchStandaloneRoute("/legal/privacy-v2")?.page, "legal");
  assert.equal(routeTablesMod.matchStandaloneRoute("/legal/privacy-v2")?.slug, "privacy-v2");
  assert.equal(routeTablesMod.matchStandaloneRoute("/custom/faq-1")?.page, "custom");
  assert.equal(routeTablesMod.matchStandaloneRoute("/admin/accounts/42")?.page, "admin-accounts");
  assert.equal(routeTablesMod.matchStandaloneRoute("/admin/accounts/42")?.entityId, "42");
  assert.equal(routeTablesMod.matchStandaloneRoute("/admin")?.redirectTo, "/admin/dashboard");
  assert.equal(routeTablesMod.matchStandaloneRoute("/")?.redirectTo, "/home");
  assert.equal(routeTablesMod.matchStandaloneRoute("/admin/channels")?.redirectTo, "/admin/channels/pricing");
  assert.equal(routeTablesMod.matchStandaloneRoute("/admin/affiliates")?.redirectTo, "/admin/affiliates/invites");
  assert.equal(routeTablesMod.matchStandaloneRoute("/auth/oauth/callback")?.redirectTo, "/auth/callback");
  assert.equal(routeTablesMod.matchStandaloneRoute("/docs/batch-image")?.redirectTo, "/batch-image");

  for (const rejected of ["/sites", "/sites/alpha", "/jobs", "/upgrade", "/supply", "/users", "/system", "/admin/accounts/0", "/admin/accounts/abc", "/legal/a/b", "/custom/a/b"]) {
    assert.equal(routeTablesMod.matchStandaloneRoute(rejected), undefined, `expected ${rejected} to be rejected`);
  }
});

test("standalone user nav gates entries by official config switches and fails closed", () => {
  const fullCfg = loadFixture("standalone_config.json");
  const allIds = sections => sections.flatMap(s => s.items.map(i => i.id));

  // Default: batch-image hidden when group flag not provided.
  const defaultNav = standaloneNavMod.buildStandaloneUserNav(fullCfg);
  const defaultIds = allIds(defaultNav);
  assert.ok(defaultIds.includes("dashboard"));
  assert.ok(defaultIds.includes("keys"));
  assert.ok(defaultIds.includes("usage"));
  assert.ok(!defaultIds.includes("batch-image"));
  assert.ok(defaultIds.includes("model-plaza"));
  assert.ok(defaultIds.includes("available-channels"));
  assert.ok(defaultIds.includes("monitor"));
  assert.ok(defaultIds.includes("purchase"));
  assert.ok(defaultIds.includes("subscriptions"));
  assert.ok(defaultIds.includes("redeem"));
  assert.ok(defaultIds.includes("affiliate"));
  assert.ok(defaultIds.includes("profile"));
  assert.ok(defaultIds.includes("custom-faq"));

  // Explicit group batch-image capability shows batch-image when not in backend mode.
  const batchIds = allIds(standaloneNavMod.buildStandaloneUserNav(fullCfg, {allowBatchImage: true}));
  assert.ok(batchIds.includes("batch-image"));

  // Backend mode hides keys and batch-image.
  const backendIds = allIds(
    standaloneNavMod.buildStandaloneUserNav({...fullCfg, backend_mode_enabled: true}, {allowBatchImage: true}),
  );
  assert.ok(!backendIds.includes("keys"));
  assert.ok(!backendIds.includes("batch-image"));

  // All features false: discover section is pruned completely (no orphan heading).
  const offCfg = {
    ...fullCfg,
    features: {
      payment: false,
      payment_balance_disabled: false,
      subscription: false,
      purchase: false,
      purchase_url: "",
      affiliate: false,
      available_channels: false,
      model_plaza: false,
      model_plaza_require_auth: false,
      channel_monitor: false,
      channel_monitor_mode: "",
      mcp: false,
      allow_user_view_error_requests: false,
    },
    custom_menu_items: [],
  };
  const offNav = standaloneNavMod.buildStandaloneUserNav(offCfg);
  assert.ok(!offNav.some(s => s.id === "discover"), "empty discover section must be pruned");
  const offIds = allIds(offNav);
  assert.deepEqual(offIds, ["dashboard", "keys", "usage", "redeem", "profile"]);

  // Dirty / missing config fails closed without throwing.
  for (const dirty of [undefined, null, {}, {features: null}]) {
    const ids = allIds(standaloneNavMod.buildStandaloneUserNav(dirty));
    assert.deepEqual(ids, ["dashboard", "keys", "usage", "redeem", "profile"]);
  }

  // Custom menu items drop invalid slugs, duplicates, and admin-only items, and sort ascending.
  const customNav = standaloneNavMod.buildStandaloneUserNav({
    ...fullCfg,
    custom_menu_items: [
      {id: "b", label: "Second", url: "https://example.com/2", page_slug: "second", visibility: "user", sort_order: 2},
      {id: "bad", label: "Bad", url: "https://example.com/bad", page_slug: "bad/slug", visibility: "user", sort_order: 0},
      {id: "adm", label: "AdminOnly", url: "https://example.com/a", page_slug: "admin-only", visibility: "admin", sort_order: 0},
      {id: "a", label: "First", url: "https://example.com/1", page_slug: "first", visibility: "", sort_order: 1},
      {id: "dup", label: "Dup", url: "https://example.com/dup", page_slug: "first", visibility: "user", sort_order: 3},
    ],
  });
  const customSection = customNav.find(s => s.id === "custom");
  assert.deepEqual(customSection.items.map(i => i.label), ["First", "Second"]);
});

test("standalone admin nav covers official admin menu and excludes multi-site items", () => {
  const adminNav = standaloneNavMod.buildStandaloneAdminNav();
  const items = adminNav.flatMap(s => s.items);
  const hrefs = new Set(items.map(i => i.href));
  for (const forbidden of ["/sites", "/users", "/supply", "/jobs", "/upgrade", "/system", "/admin/backups"]) {
    assert.ok(!hrefs.has(forbidden), `standalone admin nav must not contain ${forbidden}`);
  }
  for (const required of [
    "/admin/dashboard",
    "/admin/ops",
    "/admin/audit-logs",
    "/admin/users",
    "/admin/groups",
    "/admin/channels/pricing",
    "/admin/channels/monitor",
    "/admin/subscriptions",
    "/admin/accounts",
    "/admin/plugins",
    "/admin/announcements",
    "/admin/proxies",
    "/admin/redeem",
    "/admin/promo-codes",
    "/admin/settings",
    "/admin/risk-control",
    "/admin/prompt-audit",
    "/admin/usage",
    "/admin/affiliates/invites",
    "/admin/affiliates/rebates",
    "/admin/affiliates/transfers",
    "/admin/orders/dashboard",
    "/admin/orders",
    "/admin/orders/plans",
  ]) {
    assert.ok(hrefs.has(required), `standalone admin nav missing ${required}`);
  }

  const dashItem = items.find(i => i.id === "admin-dashboard");
  assert.equal(standaloneNavMod.isNavItemActive(dashItem, "/admin"), true);
  const accItem = items.find(i => i.id === "admin-accounts");
  assert.equal(standaloneNavMod.isNavItemActive(accItem, "/admin/accounts/12"), true);
});

test("configSchema and sessionSchema strictly discriminate on mode and reject dirty/mixed fields", () => {
  const centerCfg = loadFixture("center_config.json");
  const standaloneCfg = loadFixture("standalone_config.json");
  const adminSess = loadFixture("standalone_session_admin.json");
  const userSess = loadFixture("standalone_session_user.json");
  const unauthSess = loadFixture("standalone_session_unauthenticated.json");

  assert.equal(commonMod.configSchema.safeParse(centerCfg).success, true);
  assert.equal(commonMod.configSchema.safeParse(standaloneCfg).success, true);
  assert.equal(commonMod.configSchema.safeParse({...standaloneCfg, captcha: null}).success, true);
  assert.equal(authMod.sessionSchema.safeParse(adminSess).success, true);
  assert.equal(authMod.sessionSchema.safeParse(userSess).success, true);
  assert.equal(authMod.sessionProbeSchema.safeParse(unauthSess).success, true);

  const centerCfgNoMode = {...centerCfg};
  delete centerCfgNoMode.mode;
  assert.equal(commonMod.configSchema.safeParse(centerCfgNoMode).success, false);
  assert.equal(commonMod.configSchema.safeParse({...centerCfg, mode: "unknown"}).success, false);
  assert.equal(commonMod.configSchema.safeParse(null).success, false);
  assert.equal(commonMod.configSchema.safeParse({}).success, false);

  // Missing required fields in standalone config.
  for (const key of ["site_key", "site_name", "features", "oauth", "agreement", "captcha", "platforms"]) {
    const copy = {...standaloneCfg};
    delete copy[key];
    assert.equal(commonMod.configSchema.safeParse(copy).success, false, `missing ${key} must fail`);
  }

  // Cross-branch pollution and unknown keys rejected.
  assert.equal(commonMod.configSchema.safeParse({...standaloneCfg, dev_accounts: []}).success, false);
  assert.equal(commonMod.configSchema.safeParse({...standaloneCfg, setup_required: false}).success, false);
  assert.equal(commonMod.configSchema.safeParse({...standaloneCfg, unknown_field: 1}).success, false);
  assert.equal(commonMod.configSchema.safeParse({...centerCfg, site_key: "site-alpha"}).success, false);
  assert.equal(commonMod.configSchema.safeParse({...centerCfg, features: standaloneCfg.features}).success, false);
  assert.equal(commonMod.configSchema.safeParse({...centerCfg, extra: true}).success, false);

  // Session strict validation & token leakage protection.
  const adminNoMode = {...adminSess};
  delete adminNoMode.mode;
  assert.equal(authMod.sessionSchema.safeParse(adminNoMode).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...adminSess, operator_id: 1}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...adminSess, role_code: "owner"}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...adminSess, admin: true}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...adminSess, access_token: "tok"}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...adminSess, refresh_token: "rtok"}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...adminSess, site_key: "bad key!"}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...userSess, official_role: "superadmin"}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...userSess, user_id: 101}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...userSess, user_id: "0"}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...userSess, user_id: ""}).success, false);
  assert.equal(authMod.sessionSchema.safeParse({...userSess, balance_micros: 12.34}).success, false);
  assert.equal(authMod.sessionProbeSchema.safeParse({authenticated: false}).success, false);
  assert.equal(authMod.sessionProbeSchema.safeParse({...unauthSess, email: "a@b.com"}).success, false);
});
