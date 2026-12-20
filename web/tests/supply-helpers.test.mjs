import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-supply-helpers-"));
let helpersMod;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const moneySrc = readFileSync(join(webDir, "src", "lib", "money.ts"), "utf8");
  const moneyOut = ts.transpileModule(moneySrc, {
    fileName: "money.ts",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (moneyOut.diagnostics?.length) {
    throw new Error(`Transpile failed for money.ts: ${moneyOut.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const moneyPath = join(tmpRoot, "money.mjs");
  writeFileSync(moneyPath, moneyOut.outputText, "utf8");

  const reactStubPath = join(tmpRoot, "react-stub.mjs");
  writeFileSync(reactStubPath, "export function useEffect() {} export function useState(v) { return [v, () => {}]; }\n", "utf8");

  const useLocationStubPath = join(tmpRoot, "use-location-stub.mjs");
  writeFileSync(useLocationStubPath, "export function useLocation() { return '/'; }\n", "utf8");

  const helperSrc = readFileSync(join(webDir, "src", "features", "fleet", "supply", "supply-helpers.ts"), "utf8");
  const helperOut = ts.transpileModule(helperSrc, {
    fileName: "supply-helpers.ts",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (helperOut.diagnostics?.length) {
    throw new Error(`Transpile failed for supply-helpers.ts: ${helperOut.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const rewritten = helperOut.outputText
    .replaceAll('"@/lib/use-location"', JSON.stringify(pathToFileURL(useLocationStubPath).href))
    .replaceAll('"@/lib/money"', JSON.stringify(pathToFileURL(moneyPath).href));
  const helperPath = join(tmpRoot, "supply-helpers.mjs");
  writeFileSync(helperPath, rewritten, "utf8");
  helpersMod = await import(pathToFileURL(helperPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("hasOfficialRateDeviation matches backend exact >20% threshold", () => {
  const {hasOfficialRateDeviation} = helpersMod;
  // Exact boundary: |1.2 - 1.0| / 1.0 === 20% -> NOT deviated
  assert.equal(hasOfficialRateDeviation(1_000_000, 1_200_000, true), false);
  assert.equal(hasOfficialRateDeviation(1_000_000, 800_000, true), false);
  // Strictly > 20% -> deviated
  assert.equal(hasOfficialRateDeviation(1_000_000, 1_200_001, true), true);
  assert.equal(hasOfficialRateDeviation(1_000_000, 799_999, true), true);
  // Real v1 screenshot case: Anthropic-Max-官号 local=1x, effective=3.624x
  assert.equal(hasOfficialRateDeviation(1_000_000, 3_624_000, true), true);
  // Non-official account never triggers official effective-rate deviation
  assert.equal(hasOfficialRateDeviation(1_000_000, 3_624_000, false), false);
  // Dirty/missing boundaries: null, 0, negative local rate
  assert.equal(hasOfficialRateDeviation(null, 3_624_000, true), false);
  assert.equal(hasOfficialRateDeviation(1_000_000, null, true), false);
  assert.equal(hasOfficialRateDeviation(0, 3_624_000, true), false);
  assert.equal(hasOfficialRateDeviation(-1_000_000, 3_624_000, true), false);
});

test("hasRateMismatch only applies to non-official accounts", () => {
  const {hasRateMismatch} = helpersMod;
  assert.equal(hasRateMismatch(650_000, 500_000, false), true);
  assert.equal(hasRateMismatch(500_000, 500_000, false), false);
  assert.equal(hasRateMismatch(650_000, 500_000, true), false);
  assert.equal(hasRateMismatch(null, 500_000, false), false);
  assert.equal(hasRateMismatch(650_000, null, false), false);
});
