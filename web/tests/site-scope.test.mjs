import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-site-scope-"));
let scopeMod;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const reactStub = join(tmpRoot, "react-stub.mjs");
  writeFileSync(reactStub, "export const createContext = v => v; export const useContext = v => v;\n", "utf8");
  const jsxStub = join(tmpRoot, "jsx-stub.mjs");
  writeFileSync(jsxStub, "export const jsx = () => null; export const jsxs = () => null; export const Fragment = Symbol('Fragment');\n", "utf8");
  const lucideStub = join(tmpRoot, "lucide-stub.mjs");
  writeFileSync(lucideStub, "export const WifiOff = () => null;\n", "utf8");
  const formatStub = join(tmpRoot, "format-stub.mjs");
  writeFileSync(formatStub, "export const date = v => v ? String(v) : '—';\n", "utf8");
  const navStub = join(tmpRoot, "nav-stub.mjs");
  writeFileSync(navStub, "export const navigatePath = () => {};\n", "utf8");
  const feedbackStub = join(tmpRoot, "feedback-stub.mjs");
  writeFileSync(feedbackStub, "export const EmptyState = () => null; export const PageSkeleton = () => null;\n", "utf8");
  const buttonStub = join(tmpRoot, "button-stub.mjs");
  writeFileSync(buttonStub, "export const Button = () => null;\n", "utf8");
  const layoutStub = join(tmpRoot, "layout-stub.mjs");
  writeFileSync(layoutStub, "export const WorkspaceContent = () => null;\n", "utf8");

  const src = readFileSync(join(webDir, "src", "ui", "domain", "site-scope.tsx"), "utf8");
  const out = ts.transpileModule(src, {
    fileName: "site-scope.tsx",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for site-scope.tsx: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const rewritten = out.outputText
    .replaceAll('"react/jsx-runtime"', JSON.stringify(pathToFileURL(jsxStub).href))
    .replaceAll('"react"', JSON.stringify(pathToFileURL(reactStub).href))
    .replaceAll('"lucide-react"', JSON.stringify(pathToFileURL(lucideStub).href))
    .replaceAll('"@/lib/format"', JSON.stringify(pathToFileURL(formatStub).href))
    .replaceAll('"@/lib/navigation"', JSON.stringify(pathToFileURL(navStub).href))
    .replaceAll('"../patterns/feedback"', JSON.stringify(pathToFileURL(feedbackStub).href))
    .replaceAll('"../primitives/button"', JSON.stringify(pathToFileURL(buttonStub).href))
    .replaceAll('"../primitives/layout"', JSON.stringify(pathToFileURL(layoutStub).href));
  const outPath = join(tmpRoot, "site-scope.mjs");
  writeFileSync(outPath, rewritten, "utf8");
  scopeMod = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("withSiteKey handles no query, existing query, existing site_key, hashes, and boundaries", () => {
  const {withSiteKey} = scopeMod;

  // No query
  assert.equal(withSiteKey("/admin/accounts", "site-caowo"), "/admin/accounts?site_key=site-caowo");

  // Existing query
  assert.equal(
    withSiteKey("/admin/accounts?page=2&search=abc", "site-caowo"),
    "/admin/accounts?page=2&search=abc&site_key=site-caowo",
  );

  // Existing site_key (override, including duplicates)
  assert.equal(
    withSiteKey("/admin/accounts?site_key=old-site&page=1", "site-caowo"),
    "/admin/accounts?site_key=site-caowo&page=1",
  );
  assert.equal(
    withSiteKey("/admin/accounts?site_key=a&site_key=b&page=1", "site-caowo"),
    "/admin/accounts?site_key=site-caowo&page=1",
  );

  // Hash fragment preserved
  assert.equal(
    withSiteKey("/admin/accounts?page=1#top", "site-caowo"),
    "/admin/accounts?page=1&site_key=site-caowo#top",
  );

  // Empty / whitespace boundaries
  assert.equal(withSiteKey("/admin/accounts?page=1", ""), "/admin/accounts?page=1");
  assert.equal(withSiteKey("/admin/accounts?page=1", "   "), "/admin/accounts?page=1");
  assert.equal(withSiteKey("", "site-caowo"), "");

  // Trims siteKey and encodes special characters
  assert.equal(
    withSiteKey("/admin/accounts", "  site alpha/1  "),
    "/admin/accounts?site_key=site+alpha%2F1",
  );

  // Relative path without leading slash and absolute URL
  assert.equal(withSiteKey("admin/accounts?page=1", "site-caowo"), "admin/accounts?page=1&site_key=site-caowo");
  assert.equal(
    withSiteKey("https://panel.example.test/api/admin/accounts?site_key=old&page=1#x", "site-caowo"),
    "https://panel.example.test/api/admin/accounts?site_key=site-caowo&page=1#x",
  );
});

test("buildLiveTableURL merges query params without duplicating '?' or site_key", () => {
  const {buildLiveTableURL} = scopeMod;

  const streamURL = buildLiveTableURL(
    "/admin/accounts/stream",
    "/admin/accounts?site_key=site-caowo&page=1",
    "site-caowo",
  );
  assert.equal(streamURL, "/admin/accounts/stream?site_key=site-caowo&page=1");
  assert.equal((streamURL.match(/\?/g) ?? []).length, 1);

  // livePath already containing site_key and extra query params
  const merged = buildLiveTableURL(
    "/admin/accounts/stream?site_key=stale&mode=fast",
    "/admin/accounts?site_key=site-caowo&search=gpt&page=2",
    "site-caowo",
  );
  assert.equal(merged, "/admin/accounts/stream?site_key=site-caowo&mode=fast&search=gpt&page=2");
  assert.equal((merged.match(/\?/g) ?? []).length, 1);

  // Empty siteKey (outside single-site gate)
  assert.equal(
    buildLiveTableURL("/admin/accounts/stream", "/admin/accounts?status=active&page=3", ""),
    "/admin/accounts/stream?status=active&page=3",
  );
});

test("resolveSiteGateState handles unselected, loading, offline, online, and unknown sites", () => {
  const {resolveSiteGateState} = scopeMod;
  const sites = [
    {site_key: "site-caowo", name: "caowo.fun", gate: {online: true, last_seen: "2026-12-21T01:00:00Z"}},
    {site_key: "site-jp-03", name: "jp-03.example", gate: {online: false, last_seen: "2026-12-20T12:00:00Z"}},
    {site_key: "site-never", name: "never.example", gate: {online: false, last_seen: null}},
  ];

  assert.deepEqual(resolveSiteGateState("", sites, false), {kind: "unselected"});
  assert.deepEqual(resolveSiteGateState("site-jp-03", [], true), {kind: "loading"});
  assert.deepEqual(resolveSiteGateState("site-jp-03", undefined, true), {kind: "loading"});

  const offline = resolveSiteGateState("site-jp-03", sites, false);
  assert.equal(offline.kind, "offline");
  assert.equal(offline.site.site_key, "site-jp-03");
  assert.equal(offline.site.gate.last_seen, "2026-12-20T12:00:00Z");

  const neverSeen = resolveSiteGateState("site-never", sites, false);
  assert.equal(neverSeen.kind, "offline");
  assert.equal(neverSeen.site.gate.last_seen, null);

  assert.deepEqual(resolveSiteGateState("site-caowo", sites, false), {kind: "ready", siteKey: "site-caowo"});
  assert.deepEqual(resolveSiteGateState("site-unknown", sites, false), {kind: "ready", siteKey: "site-unknown"});
});
