import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-money-"));

let moneyMod;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const srcPath = join(webDir, "src", "lib", "money.ts");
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
    throw new Error(`Transpile failed for money.ts: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const outPath = join(tmpRoot, "money.mjs");
  writeFileSync(outPath, outputText, "utf8");
  moneyMod = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("money exports only unified entrypoints (no formatMicros or precision flags)", () => {
  assert.equal(typeof moneyMod.money, "function");
  assert.equal(typeof moneyMod.moneyMicros, "function");
  assert.equal(moneyMod.money.length, 1);
  assert.equal(moneyMod.moneyMicros.length, 1);
  assert.equal("formatMicros" in moneyMod, false);
  assert.equal("formatUserMoney" in moneyMod, false);
  assert.equal("formatUserMoneyMicros" in moneyMod, false);
});

test("money formats zero, sub-cent, standard, negative, and missing boundaries", () => {
  const {money} = moneyMod;
  const cases = [
    [0, "$0.00"],
    [-0, "$0.00"],
    [0.0005, "$0.0005"],
    [0.001, "$0.001"],
    [0.001234, "$0.001234"],
    [0.009999, "$0.009999"],
    [0.0099996, "$0.01"],
    [0.01, "$0.01"],
    [0.35, "$0.35"],
    [12.345, "$12.35"],
    [1234.5, "$1,234.50"],
    [-0.0012, "-$0.0012"],
    [-0.0000001, "$0.00"],
    [-0.0099996, "-$0.01"],
    [-1.5, "-$1.50"],
    [-1234.5, "-$1,234.50"],
    [null, "未知"],
    [undefined, "未知"],
    [Number.NaN, "未知"],
    [Number.POSITIVE_INFINITY, "未知"],
    [Number.NEGATIVE_INFINITY, "未知"],
  ];
  for (const [input, expected] of cases) {
    const actual = money(input);
    assert.equal(actual, expected, `money(${String(input)}) expected ${expected}, got ${actual}`);
    assert.ok(!actual.includes("US$"), `money(${String(input)}) must never emit US$`);
    assert.notEqual(actual, "—", `money(${String(input)}) must use 未知, not —`);
  }
});

test("moneyMicros converts micro-units through the exact same money formatter", () => {
  const {money, moneyMicros, MICROS} = moneyMod;
  const cases = [
    [0, "$0.00"],
    [500, "$0.0005"],
    [1234, "$0.001234"],
    [9999, "$0.009999"],
    [10_000, "$0.01"],
    [350_000, "$0.35"],
    [12_340_000, "$12.34"],
    [1_234_500_000, "$1,234.50"],
    [-1200, "-$0.0012"],
    [-5_000_000, "-$5.00"],
    [null, "未知"],
    [undefined, "未知"],
    [Number.NaN, "未知"],
    [Number.POSITIVE_INFINITY, "未知"],
    [Number.NEGATIVE_INFINITY, "未知"],
  ];
  for (const [input, expected] of cases) {
    const actual = moneyMicros(input);
    assert.equal(actual, expected, `moneyMicros(${String(input)}) expected ${expected}, got ${actual}`);
    if (typeof input === "number" && Number.isFinite(input)) {
      assert.equal(actual, money(input / MICROS));
    }
    assert.ok(!actual.includes("US$"));
    assert.notEqual(actual, "—");
  }
});

test("moneyPerMillion converts per-token unit prices to per-million token USD labels", () => {
  const {moneyPerMillion} = moneyMod;
  const cases = [
    [0.000005, "$5.00 / 百万 Token"],
    [0.000015, "$15.00 / 百万 Token"],
    [0.000003, "$3.00 / 百万 Token"],
    [0.00000014, "$0.14 / 百万 Token"],
    [0.000000005, "$0.005 / 百万 Token"],
    [0, "$0.00 / 百万 Token"],
    [null, "未知"],
    [undefined, "未知"],
    [Number.NaN, "未知"],
    [Number.POSITIVE_INFINITY, "未知"],
  ];
  for (const [input, expected] of cases) {
    assert.equal(moneyPerMillion(input), expected, `moneyPerMillion(${String(input)}) expected ${expected}`);
  }
});

test("formatModelPricing unifies token per-million and per-request pricing labels", () => {
  const {formatModelPricing} = moneyMod;
  assert.equal(formatModelPricing(null), "按分组费率计费");
  assert.equal(formatModelPricing(undefined), "按分组费率计费");
  assert.equal(
    formatModelPricing({input_price: null, output_price: null, per_request_price: null}),
    "按分组费率计费",
  );
  assert.equal(
    formatModelPricing({input_price: 0.000005, output_price: 0.000015, per_request_price: null}),
    "输入 $5.00 / 百万 Token · 输出 $15.00 / 百万 Token",
  );
  assert.equal(
    formatModelPricing({input_price: 0.000003, output_price: 0.000015}),
    "输入 $3.00 / 百万 Token · 输出 $15.00 / 百万 Token",
  );
  assert.equal(
    formatModelPricing({input_price: 0.000005, output_price: null, per_request_price: null}),
    "输入 $5.00 / 百万 Token · 输出 未知",
  );
  assert.equal(
    formatModelPricing({input_price: 0.000005, output_price: 0.000015, per_request_price: 0.02}),
    "$0.02 / 次",
  );
  assert.equal(
    formatModelPricing({input_price: null, output_price: null, per_request_price: 0}),
    "$0.00 / 次",
  );
});

test("parseUsdToMicros parses exact decimal strings using BigInt without float drift", () => {
  const {parseUsdToMicros} = moneyMod;
  const ok = [
    ["0", false, 0],
    ["0.000000", false, 0],
    ["-0", true, 0],
    ["1", false, 1_000_000],
    ["0.000001", false, 1],
    ["19.99", false, 19_990_000],
    ["0.1", false, 100_000],
    ["12.345678", false, 12_345_678],
    ["-5.25", true, -5_250_000],
    ["  1000000  ", false, 1_000_000_000_000],
  ];
  for (const [input, allowNeg, expected] of ok) {
    assert.equal(parseUsdToMicros(input, allowNeg), expected, `parseUsdToMicros(${JSON.stringify(input)}, ${allowNeg})`);
  }
  const bad = [
    ["", false],
    ["   ", false],
    ["-1", false],
    ["1.1234567", false],
    ["1e5", false],
    ["abc", false],
    ["NaN", false],
    ["Infinity", false],
    ["9007199254.740992", false], // exceeds MAX_SAFE_INTEGER micros
    ["1.2.3", false],
    [".5", false],
  ];
  for (const [input, allowNeg] of bad) {
    assert.equal(parseUsdToMicros(input, allowNeg), null, `expected null for ${JSON.stringify(input)}`);
  }
});
