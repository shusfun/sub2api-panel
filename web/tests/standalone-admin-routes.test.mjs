import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-standalone-admin-routes-"));
let routeTablesMod;
let adminMapMod;
let navMod;

function transpile(srcPath, outName) {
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
  const rewritten = outputText.replace(/from\s+"\.\/([\w-]+)"/g, 'from "./$1.mjs"');
  const outPath = join(tmpRoot, `${outName}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

function listTsFiles(dir) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    const st = statSync(full);
    if (st.isDirectory()) out.push(...listTsFiles(full));
    else if (/\.(ts|tsx)$/.test(name)) out.push(full);
  }
  return out;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  transpile(join(webDir, "src", "app", "route-tables.ts"), "route-tables");
  transpile(join(webDir, "src", "app", "admin-page-map.ts"), "admin-page-map");
  transpile(join(webDir, "src", "lib", "navigation.ts"), "navigation");
  routeTablesMod = await import(pathToFileURL(join(tmpRoot, "route-tables.mjs")).href);
  adminMapMod = await import(pathToFileURL(join(tmpRoot, "admin-page-map.mjs")).href);
  navMod = await import(pathToFileURL(join(tmpRoot, "navigation.mjs")).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("every STANDALONE_ADMIN_PATHS route is mapped to a component, redirect, or unimplemented state", () => {
  const adminIds = Object.keys(routeTablesMod.STANDALONE_ADMIN_PATHS);
  const mapIds = Object.keys(adminMapMod.STANDALONE_ADMIN_ROUTE_MAP);
  assert.deepEqual([...mapIds].sort(), [...adminIds].sort());

  const adminPagesSrc = readFileSync(join(webDir, "src", "app", "admin-pages.tsx"), "utf8");
  const validPaths = new Set(Object.values(routeTablesMod.STANDALONE_ADMIN_PATHS));

  for (const id of adminIds) {
    const entry = adminMapMod.STANDALONE_ADMIN_ROUTE_MAP[id];
    assert.ok(entry, `missing mapping for ${id}`);
    if (entry.kind === "redirect") {
      assert.ok(validPaths.has(entry.to), `redirect target ${entry.to} for ${id} must be a valid standalone admin path`);
    } else if (entry.kind === "page") {
      assert.ok(entry.feature, `page ${id} must declare feature title`);
      assert.ok(
        adminPagesSrc.includes(`"${entry.component}":`) || adminPagesSrc.includes(`${entry.component}:`),
        `admin-pages.tsx missing renderer for component "${entry.component}" (used by ${id})`,
      );
    } else if (entry.kind === "unimplemented") {
      assert.ok(entry.feature && entry.reason, `unimplemented entry ${id} must declare feature and reason`);
    } else {
      assert.fail(`unexpected kind ${entry.kind} for ${id}`);
    }
  }
});

test("CENTER_ADMIN_ROUTE_MAP maps every legacy center route without duplication", () => {
  const centerIds = new Set(Object.keys(routeTablesMod.CENTER_WORKSPACE_PATHS));
  const legacyIds = Object.keys(adminMapMod.CENTER_ADMIN_ROUTE_MAP);
  assert.equal(legacyIds.length, 18);
  const adminPagesSrc = readFileSync(join(webDir, "src", "app", "admin-pages.tsx"), "utf8");

  for (const id of legacyIds) {
    assert.ok(centerIds.has(id), `CENTER_ADMIN_ROUTE_MAP key ${id} missing from CENTER_WORKSPACE_PATHS`);
    const entry = adminMapMod.CENTER_ADMIN_ROUTE_MAP[id];
    const expectedPermPage = id === "plugins" ? "gateway-plugins" : id;
    assert.equal(entry.permissionPage, expectedPermPage, `permissionPage mismatch for ${id}`);
    assert.ok(
      adminPagesSrc.includes(`"${entry.component}":`) || adminPagesSrc.includes(`${entry.component}:`),
      `admin-pages.tsx missing renderer for component "${entry.component}" (used by ${id})`,
    );
  }
});

test("resolveStandaloneAdminPath never leaks center-only or end-user paths", () => {
  const validAdminPaths = new Set(Object.values(routeTablesMod.STANDALONE_ADMIN_PATHS));
  const forbidden = new Set(["/sites", "/users", "/supply", "/supply/accounts", "/jobs", "/upgrade", "/system", "/usage", "/admin/backups", "/admin/upstream-rules"]);

  for (const id of Object.keys(routeTablesMod.CENTER_WORKSPACE_PATHS)) {
    const resolved = adminMapMod.resolveStandaloneAdminPath(id);
    assert.ok(!forbidden.has(resolved), `resolveStandaloneAdminPath(${id}) leaked forbidden path ${resolved}`);
    assert.ok(
      validAdminPaths.has(resolved) || resolved === "/profile",
      `resolveStandaloneAdminPath(${id}) returned unknown path ${resolved}`,
    );
  }

  assert.equal(adminMapMod.resolveStandaloneAdminPath("affiliates", {view: "invites"}), "/admin/affiliates/invites");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("affiliates", {view: "rebates"}), "/admin/affiliates/rebates");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("affiliates", {view: "transfers"}), "/admin/affiliates/transfers");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("users"), "/admin/users");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("usage"), "/admin/usage");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("overview"), "/admin/dashboard");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("channels"), "/admin/channels/pricing");
  assert.equal(adminMapMod.resolveStandaloneAdminPath("patrol"), "/admin/channels/monitor");
});

test("entityHref respects navigation mode for user, key, model, and request links", () => {
  navMod.setNavigationMode("center");
  assert.equal(navMod.entityHref("user", 12), "/users");
  assert.equal(navMod.entityHref("key", 34), "/users");
  assert.equal(navMod.entityHref("model", "gpt-4"), "/usage?model=gpt-4");
  assert.equal(navMod.entityHref("request", "req-1"), "/usage?request_id=req-1");

  navMod.setNavigationMode("standalone");
  assert.equal(navMod.entityHref("user", 12), "/admin/users");
  assert.equal(navMod.entityHref("key", 34), "/admin/users");
  assert.equal(navMod.entityHref("model", "gpt-4"), "/admin/usage?model=gpt-4");
  assert.equal(navMod.entityHref("request", "req-1"), "/admin/usage?request_id=req-1");
  assert.equal(navMod.entityHref("account", 7), "/admin/accounts/7");
  assert.equal(navMod.entityHref("group", 8), "/admin/groups/8");
  assert.equal(navMod.entityHref("proxy", 9), "/admin/proxies/9");

  navMod.setNavigationMode("center");
});

test("reused feature pages contain no scattered mode === standalone checks", () => {
  const dirs = [
    join(webDir, "src", "features", "pool"),
    join(webDir, "src", "features", "billing"),
    join(webDir, "src", "features", "users"),
    join(webDir, "src", "features", "system"),
    join(webDir, "src", "features", "observe"),
    join(webDir, "src", "features", "fleet", "overview"),
    join(webDir, "src", "features", "fleet", "users"),
  ];
  for (const dir of dirs) {
    for (const file of listTsFiles(dir)) {
      const src = readFileSync(file, "utf8");
      assert.doesNotMatch(
        src,
        /mode\s*===\s*["']standalone["']/,
        `${file} must not scatter mode === "standalone" checks`,
      );
    }
  }
});
