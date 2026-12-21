import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-polish3-"));

function loadFnFromSource(srcPath, fnName, outName) {
  const src = readFileSync(srcPath, "utf8");
  const sf = ts.createSourceFile(srcPath, src, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  let decl;
  for (const stmt of sf.statements) {
    if (ts.isFunctionDeclaration(stmt) && stmt.name?.text === fnName) {
      decl = src.slice(stmt.pos, stmt.end);
      break;
    }
  }
  assert.ok(decl, `function ${fnName} not found in ${srcPath}`);
  const preamble = `const FLEET_NAV = [{id:"overview"},{id:"sites"},{id:"users"},{id:"supply"},{id:"jobs"},{id:"upgrade"},{id:"system"}];\n`;
  const {outputText} = ts.transpileModule(preamble + decl, {
    compilerOptions: {module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022},
  });
  const outPath = join(tmpRoot, `${outName}.mjs`);
  writeFileSync(outPath, outputText, "utf8");
  return import(pathToFileURL(outPath).href);
}

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("isIssueInFlight detects pending/unknown and active invite bonus rows only", async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const {isIssueInFlight} = await loadFnFromSource(
    join(webDir, "src", "features", "billing", "codes", "issue-panel.tsx"),
    "isIssueInFlight",
    "is-issue-in-flight",
  );
  assert.equal(isIssueInFlight({state: "pending", kind: "balance", bonus_micros: 0, bonus_status: ""}), true);
  assert.equal(isIssueInFlight({state: "unknown", kind: "balance", bonus_micros: 0, bonus_status: ""}), true);
  assert.equal(isIssueInFlight({state: "issued", kind: "balance", bonus_micros: 0, bonus_status: ""}), false);
  assert.equal(isIssueInFlight({state: "rejected", kind: "balance", bonus_micros: 0, bonus_status: ""}), false);
  assert.equal(isIssueInFlight({state: "issued", kind: "invitation", bonus_micros: 0, bonus_status: "inactive"}), false);
  assert.equal(isIssueInFlight({state: "issued", kind: "invitation", bonus_micros: 5_000_000, bonus_status: "inactive"}), true);
  assert.equal(isIssueInFlight({state: "issued", kind: "invitation", bonus_micros: 5_000_000, bonus_status: "pending"}), true);
  assert.equal(isIssueInFlight({state: "issued", kind: "invitation", bonus_micros: 5_000_000, bonus_status: "credited"}), false);
  assert.equal(isIssueInFlight({state: "issued", kind: "invitation", bonus_micros: 5_000_000, bonus_status: "failed"}), false);
});

test("resolveCenterActiveNavId highlights overview for usage and supply for pool pages", async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const {resolveCenterActiveNavId} = await loadFnFromSource(
    join(webDir, "src", "app", "workspace.tsx"),
    "resolveCenterActiveNavId",
    "resolve-nav-id",
  );
  assert.equal(resolveCenterActiveNavId("usage"), "overview");
  assert.equal(resolveCenterActiveNavId("overview"), "overview");
  assert.equal(resolveCenterActiveNavId("sites"), "sites");
  assert.equal(resolveCenterActiveNavId("accounts"), "supply");
  assert.equal(resolveCenterActiveNavId("groups"), "supply");
  assert.equal(resolveCenterActiveNavId("channels"), "supply");
  assert.equal(resolveCenterActiveNavId("proxies"), "supply");
  assert.equal(resolveCenterActiveNavId("upstream-rules"), "supply");
  assert.equal(resolveCenterActiveNavId("account"), "supply");
  assert.equal(resolveCenterActiveNavId("audit-logs"), "system");
});

test("standalone enables code issues and issue panel uses code_mask instead of raw code_id", () => {
  const adminPages = readFileSync(join(webDir, "src", "app", "admin-pages.tsx"), "utf8");
  assert.doesNotMatch(adminPages, /showCodeIssues:\s*false/);
  const issuePanel = readFileSync(join(webDir, "src", "features", "billing", "codes", "issue-panel.tsx"), "utf8");
  assert.match(issuePanel, /r\.code_mask/);
  assert.doesNotMatch(issuePanel, /title:\s*"官方码 ID"/);
  assert.match(issuePanel, /access\.can\("issue"\)/);
  assert.match(issuePanel, /access\.can\("admin_write"\)/);
  assert.match(issuePanel, /visibilitychange/);
  assert.match(issuePanel, /INFLIGHT_POLL_MAX_TICKS/);
});

test("usage results hides empty API Key and latency columns on rollup rows", () => {
  const src = readFileSync(join(webDir, "src", "features", "observe", "usage", "usage-results.tsx"), "utf8");
  assert.match(src, /if \(hasKeyData\)/);
  assert.match(src, /if \(hasLatencyData\)/);
  const billingSchema = readFileSync(join(webDir, "src", "schemas", "billing.ts"), "utf8");
  assert.match(billingSchema, /code_mask:\s*z\.string\(\)\.optional\(\)\.default\(""\)/);
});
