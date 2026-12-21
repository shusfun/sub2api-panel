import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-pay-currency-"));
let currencyMod;

function transpile(srcPath, outName, replacements = {}) {
  const src = readFileSync(srcPath, "utf8");
  const out = ts.transpileModule(src, {
    fileName: srcPath,
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for ${outName}: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let text = out.outputText;
  for (const [from, to] of Object.entries(replacements)) {
    text = text.replaceAll(from, to);
  }
  const dest = join(tmpRoot, outName);
  writeFileSync(dest, text, "utf8");
  return dest;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const moneyUrl = pathToFileURL(transpile(join(webDir, "src", "lib", "money.ts"), "money.mjs")).href;
  const currencyPath = transpile(
    join(webDir, "src", "features", "billing", "currency-display.ts"),
    "currency-display.mjs",
    {'"@/lib/money"': JSON.stringify(moneyUrl)},
  );
  currencyMod = await import(pathToFileURL(currencyPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("formatUsdPaymentAmount formats only USD and returns 未知 for non-USD currencies", () => {
  const {formatUsdPaymentAmount, isUsdCurrency} = currencyMod;
  assert.equal(isUsdCurrency("USD"), true);
  assert.equal(isUsdCurrency(" usd "), true);
  assert.equal(isUsdCurrency("CNY"), false);
  assert.equal(isUsdCurrency(""), false);
  assert.equal(isUsdCurrency(null), false);
  assert.equal(isUsdCurrency(undefined), false);

  assert.equal(formatUsdPaymentAmount(19_900_000, "USD"), "$19.90");
  assert.equal(formatUsdPaymentAmount(0, "usd"), "$0.00");
  assert.equal(formatUsdPaymentAmount(19_900_000, "CNY"), "未知");
  assert.equal(formatUsdPaymentAmount(19_900_000, "EUR"), "未知");
  assert.equal(formatUsdPaymentAmount(19_900_000, ""), "未知");
  assert.equal(formatUsdPaymentAmount(19_900_000, undefined), "未知");
});

test("formatUsdPaymentMap never formats CNY buckets as USD and deduplicates 未知", () => {
  const {formatUsdPaymentMap} = currencyMod;
  assert.equal(formatUsdPaymentMap({}), "$0.00");
  assert.equal(formatUsdPaymentMap({USD: 25_000_000}), "$25.00");
  assert.equal(formatUsdPaymentMap({CNY: 19_900_000}), "未知");
  assert.equal(formatUsdPaymentMap({CNY: 19_900_000, EUR: 5_000_000}), "未知");
  assert.equal(formatUsdPaymentMap({USD: 25_000_000, CNY: 100_000_000}), "$25.00 · 未知");
});

test("affiliate rebate table formats pay_amount_micros via formatUsdPaymentAmount so missing/CNY shows 未知", () => {
  const src = readFileSync(join(webDir, "src", "features", "users", "affiliates", "affiliate-tables.tsx"), "utf8");
  assert.match(src, /from\s+"@\/features\/billing\/currency-display"/);
  assert.match(src, /formatAffiliatePayAmount\(row\.pay_amount_micros,\s*row\.currency\)/);
  assert.doesNotMatch(src, /money\(row\.pay_amount\)/);
  assert.doesNotMatch(src, /moneyMicros\(row\.pay_amount_micros\)/);
  assert.match(src, /formatUsdPaymentAmount\(amount,\s*currency\)/);
});
