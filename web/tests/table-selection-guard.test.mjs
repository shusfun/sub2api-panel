import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";
import {scanTableSelectionViolations} from "../scripts/table-selection-guard.mjs";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-table-sel-"));
let tableMod;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const stub = (name, body) => {
    const file = join(tmpRoot, name);
    writeFileSync(file, body, "utf8");
    return JSON.stringify(pathToFileURL(file).href);
  };
  const reactStub = stub("react.mjs", "export const Fragment = Symbol('Fragment');\n");
  const jsxStub = stub("jsx.mjs", "export const jsx = () => null; export const jsxs = () => null; export const Fragment = Symbol('Fragment');\n");
  const emptyStub = stub("empty.mjs", "export const Checkbox = () => null; export const SortDirectionIcon = () => null; export const EmptyState = () => null; export const Resource = () => null; export const TableSkeleton = () => null; export const Pagination = () => null; export const Table = () => null; export const TableBody = () => null; export const TableCell = () => null; export const TableHead = () => null; export const TableHeader = () => null; export const TableRow = () => null;\n");

  const src = readFileSync(join(webDir, "src", "ui", "data", "data-table.tsx"), "utf8");
  const out = ts.transpileModule(src, {
    fileName: "data-table.tsx",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for data-table.tsx: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const rewritten = out.outputText
    .replaceAll('"react/jsx-runtime"', jsxStub)
    .replaceAll('"react"', reactStub)
    .replaceAll('"../primitives/checkbox"', emptyStub)
    .replaceAll('"../icons/icons"', emptyStub)
    .replaceAll('"../patterns/feedback"', emptyStub)
    .replaceAll('"./pagination"', emptyStub)
    .replaceAll('"./table"', emptyStub);
  const outPath = join(tmpRoot, "data-table.mjs");
  writeFileSync(outPath, rewritten, "utf8");
  tableMod = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("scanTableSelectionViolations accepts valid conditional and per-row selection gates", () => {
  const validSnippets = [
    `<RemoteTable selection={canWrite ? {selected, onChange: setSelected} : undefined} />`,
    `<DataTable selection={canWrite ? {selected, onChange: setSelected} : undefined} />`,
    `<DataTable selection={canSelectAny ? {selected, onChange, canSelectRow: canSelectAccount} : undefined} />`,
    `<DataTable selection={{selected, onChange, canSelectRow: canSelectAccount}} />`,
    `<DataTable selection={{selected, onChange, canSelectRow}} />`,
    `<DataTable selection={{selected, onChange, canSelectRow: row => canActionAt(session, "pool.write", row.site_key)}} />`,
  ];
  for (const snippet of validSnippets) {
    const violations = scanTableSelectionViolations("sample.tsx", snippet);
    assert.deepEqual(violations, [], `expected valid snippet to pass: ${snippet}`);
  }
});

test("scanTableSelectionViolations rejects ungated DataTable and RemoteTable selection props", () => {
  const invalidSnippets = [
    {tag: "DataTable", code: `<DataTable selection={{selected, onChange}} />`},
    {tag: "RemoteTable", code: `<RemoteTable selection={{selected, onChange}} />`},
    {tag: "DataTable", code: `<DataTable selection={rows.length > 0 ? {selected, onChange} : undefined} />`},
    {tag: "DataTable", code: `<DataTable selection={canWrite ? {selected, onChange} : null} />`},
    {tag: "DataTable", code: `<DataTable selection={{selected, onChange, canSelectRow: () => true}} />`},
    {tag: "DataTable", code: `<DataTable selection={{selected, onChange, canSelectRow: true}} />`},
    {tag: "DataTable", code: `<DataTable selection={selectionObj} />`},
  ];
  for (const {tag, code} of invalidSnippets) {
    const violations = scanTableSelectionViolations("sample.tsx", code);
    assert.equal(violations.length, 1, `expected violation for: ${code}`);
    assert.equal(violations[0].tag, tag);
  }
});

test("computeTableSelection hides selection column when all rows lack permission and filters partial views", () => {
  const {computeTableSelection} = tableMod;
  const rows = [
    {id: "alpha:1", writable: true},
    {id: "beta:2", writable: false},
    {id: "alpha:3", writable: true},
  ];

  // No canSelectRow: all rows selectable, column visible.
  const all = computeTableSelection(rows, r => r.id, {selected: ["alpha:1"], onChange: () => {}});
  assert.equal(all.showSelection, true);
  assert.deepEqual(all.selectableIDs, ["alpha:1", "beta:2", "alpha:3"]);
  assert.equal(all.allVisibleSelected, false);

  // Partial write permissions: only writable rows selectable; select-all reflects writable subset.
  const partial = computeTableSelection(rows, r => r.id, {
    selected: ["alpha:1", "alpha:3"],
    onChange: () => {},
    canSelectRow: r => r.writable,
  });
  assert.equal(partial.showSelection, true);
  assert.deepEqual(partial.selectableIDs, ["alpha:1", "alpha:3"]);
  assert.equal(partial.selectableSet.has("beta:2"), false);
  assert.equal(partial.allVisibleSelected, true);

  // All rows read-only: selection column hidden completely.
  const denied = computeTableSelection(rows, r => r.id, {
    selected: ["beta:2"],
    onChange: () => {},
    canSelectRow: () => false,
  });
  assert.equal(denied.showSelection, false);
  assert.deepEqual(denied.selectableIDs, []);
  assert.equal(denied.allVisibleSelected, false);

  // Undefined selection: hidden.
  const none = computeTableSelection(rows, r => r.id, undefined);
  assert.equal(none.showSelection, false);
  assert.deepEqual(none.selectableIDs, []);
});
