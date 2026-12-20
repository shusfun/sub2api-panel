import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-ui-layout-"));
let filterBarMod;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const reactStub = join(tmpRoot, "react-stub.mjs");
  writeFileSync(reactStub, "export const Children = { toArray: v => (v == null ? [] : Array.isArray(v) ? v : [v]) }; export const isValidElement = () => false;\n", "utf8");
  const jsxStub = join(tmpRoot, "jsx-stub.mjs");
  writeFileSync(jsxStub, "export const jsx = () => null; export const jsxs = () => null; export const Fragment = Symbol('Fragment');\n", "utf8");
  const lucideStub = join(tmpRoot, "lucide-stub.mjs");
  writeFileSync(lucideStub, "export const RotateCcw = () => null; export const Search = () => null; export const X = () => null;\n", "utf8");
  const cnStub = join(tmpRoot, "cn-stub.mjs");
  writeFileSync(cnStub, "export function cn(...args) { return args.filter(Boolean).join(' '); }\n", "utf8");

  const src = readFileSync(join(webDir, "src", "ui", "patterns", "filter-bar.tsx"), "utf8");
  const out = ts.transpileModule(src, {
    fileName: "filter-bar.tsx",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for filter-bar.tsx: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const rewritten = out.outputText
    .replaceAll('"react/jsx-runtime"', JSON.stringify(pathToFileURL(jsxStub).href))
    .replaceAll('"react"', JSON.stringify(pathToFileURL(reactStub).href))
    .replaceAll('"lucide-react"', JSON.stringify(pathToFileURL(lucideStub).href))
    .replaceAll('"cn"', JSON.stringify(pathToFileURL(cnStub).href));
  const outPath = join(tmpRoot, "filter-bar.mjs");
  writeFileSync(outPath, rewritten, "utf8");
  filterBarMod = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("estimatePlaceholderEm handles boundaries and protects /users placeholder width", () => {
  const {estimatePlaceholderEm} = filterBarMod;
  assert.equal(estimatePlaceholderEm(""), 0);
  assert.ok(estimatePlaceholderEm(" ") > 0);
  assert.ok(estimatePlaceholderEm("abc") < estimatePlaceholderEm("搜索邮箱"));

  // Measured at 13px desktop font: "搜索邮箱、用户名或 Key" is ~141px wide.
  const usersEm = estimatePlaceholderEm("搜索邮箱、用户名或 Key");
  assert.ok(usersEm * 13 >= 141, `expected ${usersEm * 13}px >= 141px`);
  assert.ok(usersEm * 13 + 29 + 29 + 9 <= 241, `expected reserved width <= default search width 241px`);

  // Sites placeholder should also fit cleanly inside default search width.
  const sitesEm = estimatePlaceholderEm("搜索站点、域名、标签");
  assert.ok(sitesEm * 13 >= 120);
  assert.ok(sitesEm * 13 + 29 + 29 + 9 <= 241);
});

test("entities.css layers .feedback/.muted inside @layer components so Tailwind nowrap utilities win", () => {
  const entitiesCss = readFileSync(join(webDir, "src", "ui", "styles", "entities.css"), "utf8");
  assert.match(
    entitiesCss,
    /@layer\s+components\s*\{[\s\S]*?\.feedback,\s*\.muted\s*\{/,
    ".feedback, .muted must stay inside @layer components",
  );
});

test("controls.css defines table width rules for every non-primary ColumnWidth strategy", () => {
  const controlsCss = readFileSync(join(webDir, "src", "ui", "styles", "controls.css"), "utf8");
  for (const width of ["short", "status", "number", "time", "meter", "action", "text"]) {
    assert.match(
      controlsCss,
      new RegExp(`\\[data-width="${width}"\\]`),
      `controls.css missing [data-width="${width}"] rule`,
    );
  }
  assert.match(controlsCss, /text-wrap-mode:\s*nowrap/);
  assert.match(controlsCss, /overflow-wrap:\s*normal/);
  assert.match(controlsCss, /--weir-table-col-text-min/);
  assert.match(controlsCss, /\.plan-identity\s*>\s*strong[\s\S]*?white-space:\s*nowrap/);
  assert.match(controlsCss, /\.weir-segmented\s*\{[\s\S]*?min-block-size:\s*max-content/);
});

test("fleet shell resets WorkspaceContent height and protects section scroll margin", () => {
  const layoutCss = readFileSync(join(webDir, "src", "ui", "styles", "layout.css"), "utf8");
  assert.match(
    layoutCss,
    /\.fleet-main-scroll\s+\.workspace-content-grid\s*\{[\s\S]*?height:\s*auto[\s\S]*?overflow:\s*visible/,
  );
  const formsCss = readFileSync(join(webDir, "src", "ui", "styles", "forms.css"), "utf8");
  assert.match(formsCss, /\.swift-group\s*\{[\s\S]*?scroll-margin-top:/);
  assert.match(formsCss, /\.swift-group-head\s*\{[\s\S]*?scroll-margin-top:/);
});

test("observability.css keeps DateRange on one row inside FilterBar on desktop and wraps on mobile", () => {
  const obsCss = readFileSync(join(webDir, "src", "ui", "styles", "observability.css"), "utf8");
  assert.match(
    obsCss,
    /\.obs-filter-controls\s*>\s*form:has\(\.obs-date-range\)\s*\{[\s\S]*?flex:\s*0\s+0\s+auto/,
  );
  assert.match(
    obsCss,
    /\.form-fields\.obs-date-range\s*\{[\s\S]*?flex-wrap:\s*nowrap[\s\S]*?align-items:\s*flex-end/,
  );
  assert.match(
    obsCss,
    /@media\s*\(max-width:\s*767\.98px\)\s*\{[\s\S]*?\.form-fields\.obs-date-range\s*\{[\s\S]*?flex-wrap:\s*wrap/,
  );
});

test("forms.css defines common medium field width token rule for single-column controls", () => {
  const tokensCss = readFileSync(join(webDir, "src", "ui", "styles", "tokens.css"), "utf8");
  const formsCss = readFileSync(join(webDir, "src", "ui", "styles", "forms.css"), "utf8");
  assert.match(tokensCss, /--weir-field-md-width:\s*365px/);
  assert.match(formsCss, /\.field\[data-width="md"\]\s*\{[\s\S]*?--weir-field-md-width/);
});
