import assert from "node:assert/strict";
import {mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {createRequire} from "node:module";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testsDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testsDir, "..");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-patrol-scope-"));

function transpile(relPath, outName, rewrites = {}) {
  const srcPath = join(webDir, relPath);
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
    throw new Error(`Transpile failed for ${relPath}: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let code = outputText;
  for (const [from, to] of Object.entries(rewrites)) {
    code = code.replaceAll(from, to);
  }
  const outPath = join(tmpRoot, outName);
  writeFileSync(outPath, code, "utf8");
  return outPath;
}

let scopeMod;
test.before(async () => {
  transpile("src/schemas/fleet-id.ts", "fleet-id.mjs", {'"zod"': JSON.stringify(zodUrl)});
  transpile("src/schemas/common.ts", "common.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./fleet-id"': '"./fleet-id.mjs"',
  });
  transpile("src/schemas/auth.ts", "auth.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./common"': '"./common.mjs"',
    '"./fleet-id"': '"./fleet-id.mjs"',
  });
  transpile("src/app/page-permissions.ts", "page-permissions.mjs", {
    '"../schemas/auth"': '"./auth.mjs"',
  });
  const out = transpile("src/features/observe/patrol/patrol-scope.ts", "patrol-scope.mjs", {
    '"../../../app/page-permissions"': '"./page-permissions.mjs"',
    '"../../../schemas/auth"': '"./auth.mjs"',
  });
  scopeMod = await import(pathToFileURL(out).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test results.
  }
});

const centerSession = (role, grants) => ({
  mode: "center",
  authenticated: true,
  operator_id: 1,
  email: `${role}@example.test`,
  display_name: role,
  role_code: role,
  status: "active",
  totp_enabled: false,
  step_up_enabled: false,
  permissions: {
    all_actions: ["site.read", "pool.read", "pool.write"],
    role_rules: {
      owner: ["site.read", "pool.read", "pool.write"],
      operator: ["site.read", "pool.read", "pool.write"],
      viewer: ["site.read", "pool.read"],
    },
    effective: grants,
  },
});

test("buildPatrolPath follows global all/group/site scopes and standalone fixedSiteKey", () => {
  const {buildPatrolPath, patrolSingleSiteKey} = scopeMod;
  assert.equal(buildPatrolPath("/patrol", {kind: "all"}), "/patrol");
  assert.equal(buildPatrolPath("/patrol", {kind: "group", id: "prod"}), "/patrol?tag=prod");
  assert.equal(buildPatrolPath("/patrol", {kind: "site", id: "site-caowo"}), "/patrol?site_key=site-caowo");
  assert.equal(buildPatrolPath("/admin/patrol/policies?group_id=8", {kind: "site", id: "site-hk-01"}), "/admin/patrol/policies?group_id=8&site_key=site-hk-01");
  assert.equal(buildPatrolPath("/patrol", {kind: "group", id: "prod"}, "site-local"), "/patrol?site_key=site-local");
  assert.equal(patrolSingleSiteKey({kind: "all"}, "site-local"), "site-local");
  assert.equal(patrolSingleSiteKey({kind: "group", id: "prod"}), "");
  assert.equal(patrolSingleSiteKey({kind: "site", id: "site-caowo"}), "site-caowo");
});

test("patrol write permissions are strictly isolated per site_key", () => {
  const {canWritePatrolAtSite, listWritablePatrolSites} = scopeMod;
  const sites = [
    {site_key: "site-caowo", name: "Caowo"},
    {site_key: "site-hk-01", name: "HK-01"},
  ];
  const opsSite = centerSession("operator", [
    {role_code: "operator", site_key: "site-caowo", actions: ["site.read", "pool.read", "pool.write"]},
  ]);
  const viewerSite = centerSession("viewer", [
    {role_code: "viewer", site_key: "site-caowo", actions: ["site.read", "pool.read"]},
  ]);
  const owner = centerSession("owner", [
    {role_code: "owner", site_key: "", actions: ["site.read", "pool.read", "pool.write"]},
  ]);

  assert.equal(canWritePatrolAtSite(opsSite, "site-caowo"), true);
  assert.equal(canWritePatrolAtSite(opsSite, "site-hk-01"), false);
  assert.equal(canWritePatrolAtSite(opsSite, ""), false);
  assert.deepEqual(listWritablePatrolSites(opsSite, sites).map(s => s.site_key), ["site-caowo"]);

  assert.equal(canWritePatrolAtSite(viewerSite, "site-caowo"), false);
  assert.deepEqual(listWritablePatrolSites(viewerSite, sites), []);

  assert.equal(canWritePatrolAtSite(owner, "site-caowo"), true);
  assert.equal(canWritePatrolAtSite(owner, "site-hk-01"), true);
  assert.deepEqual(listWritablePatrolSites(owner, sites).map(s => s.site_key), ["site-caowo", "site-hk-01"]);

  assert.equal(canWritePatrolAtSite({mode: "standalone", official_role: "admin"}, "site-caowo"), true);
  assert.equal(canWritePatrolAtSite({mode: "standalone", official_role: "user"}, "site-caowo"), false);
});
