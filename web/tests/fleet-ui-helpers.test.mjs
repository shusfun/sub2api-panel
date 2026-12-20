import assert from "node:assert/strict";
import {mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {basename, dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-fleet-ui-helpers-"));
let sharedMod;
let versionDistMod;

function transpileToFile(srcPath, outName, replacements = {}) {
  const src = readFileSync(srcPath, "utf8");
  const out = ts.transpileModule(src, {
    fileName: basename(srcPath),
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for ${outName}: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let code = out.outputText;
  for (const [from, to] of Object.entries(replacements)) {
    code = code.replaceAll(from, to);
  }
  const dest = join(tmpRoot, outName);
  writeFileSync(dest, code, "utf8");
  return dest;
}

test.before(async () => {
  const jsxStub = join(tmpRoot, "jsx-stub.mjs");
  writeFileSync(jsxStub, "export const jsx = () => null; export const jsxs = () => null; export const Fragment = Symbol('Fragment');\n", "utf8");

  const sharedPath = transpileToFile(
    join(webDir, "src", "features", "fleet", "shared.tsx"),
    "shared.mjs",
    {'"react/jsx-runtime"': JSON.stringify(pathToFileURL(jsxStub).href)},
  );
  const versionPath = transpileToFile(
    join(webDir, "src", "features", "fleet", "version.ts"),
    "version.mjs",
  );
  const versionDistPath = transpileToFile(
    join(webDir, "src", "features", "fleet", "upgrade", "version-distribution.ts"),
    "version-distribution.mjs",
    {'"../version"': JSON.stringify(pathToFileURL(versionPath).href)},
  );
  sharedMod = await import(pathToFileURL(sharedPath).href);
  versionDistMod = await import(pathToFileURL(versionDistPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("siteIssueLabel deduplicates issue matching health label and handles boundaries", () => {
  const {siteIssueLabel} = sharedMod;
  assert.equal(siteIssueLabel("offline", "Gate 离线"), undefined);
  assert.equal(siteIssueLabel("offline", "  Gate 离线  "), undefined);
  assert.equal(siteIssueLabel("ok", "正常"), undefined);
  assert.equal(siteIssueLabel("warn", "需关注"), undefined);
  assert.equal(siteIssueLabel("bad", "故障"), undefined);
  assert.equal(siteIssueLabel("offline", ""), undefined);
  assert.equal(siteIssueLabel("offline", "   "), undefined);
  assert.equal(siteIssueLabel("offline", null), undefined);
  assert.equal(siteIssueLabel("offline", undefined), undefined);
  assert.equal(siteIssueLabel("warn", "配置偏差"), "配置偏差");
  assert.equal(siteIssueLabel("bad", "错误率 8.4%"), "错误率 8.4%");
  assert.equal(siteIssueLabel("warn", "配置与默认模板存在 2 项偏差", 2), undefined);
  assert.equal(siteIssueLabel("warn", "错误率过高", 2), "错误率过高");
  assert.equal(siteIssueLabel("warn", "配置与默认模板存在 2 项偏差", 0), "配置与默认模板存在 2 项偏差");
});

test("buildVersionDistributionSegments assigns status tones and unique shades per version", () => {
  const {buildVersionDistributionSegments} = versionDistMod;
  const dist = [
    {version: "0.2.19", count: 1, supported: false},
    {version: "0.2.22", count: 1, supported: true},
    {version: "0.2.23", count: 1, supported: true},
    {version: "0.2.24", count: 1, supported: true},
  ];

  // Remote unavailable: 0.2.19=bad, 0.2.22/23/24=neutral with distinct shades (no collision).
  const offlineSegs = buildVersionDistributionSegments(dist, false, null);
  assert.equal(offlineSegs.length, 4);
  assert.equal(offlineSegs[0].tone, "bad");
  assert.match(offlineSegs[0].label, /不支持/);
  const offlineKeys = new Set(offlineSegs.map(s => `${s.tone}:${s.shade}`));
  assert.equal(offlineKeys.size, offlineSegs.length, "distinct versions must not collide in color");
  assert.deepEqual(offlineSegs.slice(1).map(s => s.tone), ["neutral", "neutral", "neutral"]);

  // Remote available with latest=0.2.24: unsupported=bad, upgradable=accent (distinct shades), latest=ok.
  const onlineSegs = buildVersionDistributionSegments(dist, true, "0.2.24");
  assert.equal(onlineSegs[0].tone, "bad");
  assert.equal(onlineSegs[1].tone, "accent");
  assert.equal(onlineSegs[2].tone, "accent");
  assert.notEqual(onlineSegs[1].shade, onlineSegs[2].shade);
  assert.equal(onlineSegs[3].tone, "ok");
  assert.match(onlineSegs[3].label, /最新/);
  const onlineKeys = new Set(onlineSegs.map(s => `${s.tone}:${s.shade}`));
  assert.equal(onlineKeys.size, onlineSegs.length, "distinct versions must not collide in color");

  // Empty boundary
  assert.deepEqual(buildVersionDistributionSegments([], false, null), []);
});
