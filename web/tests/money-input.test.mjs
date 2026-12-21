import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import ts from "typescript";

function loadTsModule(relPath, mocks = {}) {
  const absPath = path.resolve(process.cwd(), relPath);
  const src = fs.readFileSync(absPath, "utf8");
  const {outputText} = ts.transpileModule(src, {
    fileName: absPath,
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
    },
  });
  const mod = {exports: {}};
  const requireFn = id => {
    if (id in mocks) return mocks[id];
    throw new Error(`Unexpected import ${id} in ${relPath}`);
  };
  new Function("exports", "require", "module", outputText)(mod.exports, requireFn, mod);
  return mod.exports;
}

const money = loadTsModule("src/lib/money.ts");
const moneyInput = loadTsModule("src/ui/primitives/money-input.tsx", {
  react: {useEffect() {}, useRef: v => ({current: v}), useState: v => [typeof v === "function" ? v() : v, () => {}]},
  "react/jsx-runtime": {jsx: () => null, jsxs: () => null},
  "@/lib/money": money,
  "./input": {Input: () => null},
});

test("sanitizeMoneyInput rejects scientific notation, extra dots, and stray signs", () => {
  assert.equal(moneyInput.sanitizeMoneyInput("1e3"), "13");
  assert.equal(moneyInput.sanitizeMoneyInput("1E-6"), "16");
  assert.equal(moneyInput.sanitizeMoneyInput("$12.34.56"), "12.3456");
  assert.equal(moneyInput.sanitizeMoneyInput("-5.25", false), "5.25");
  assert.equal(moneyInput.sanitizeMoneyInput("-5.25", true), "-5.25");
  assert.equal(moneyInput.sanitizeMoneyInput("--5-2.5", true), "-52.5");
  assert.equal(moneyInput.sanitizeMoneyInput("0.000001"), "0.000001");
});

test("formatMicrosInput never produces scientific notation", () => {
  assert.equal(moneyInput.formatMicrosInput(null), "");
  assert.equal(moneyInput.formatMicrosInput(undefined), "");
  assert.equal(moneyInput.formatMicrosInput(0), "0");
  assert.equal(moneyInput.formatMicrosInput(1), "0.000001");
  assert.equal(moneyInput.formatMicrosInput(12_500_000), "12.5");
  assert.equal(moneyInput.formatMicrosInput(-1), "-0.000001");
  assert.equal(moneyInput.formatMicrosInput(29_900_000), "29.9");
});

test("validateMoneyMicros enforces required, zero, precision, and bounds", () => {
  assert.deepEqual(moneyInput.validateMoneyMicros(""), {micros: null, error: ""});
  assert.equal(moneyInput.validateMoneyMicros("", {required: true}).error, "请填写金额。");
  assert.deepEqual(moneyInput.validateMoneyMicros("0"), {micros: 0, error: ""});
  assert.equal(moneyInput.validateMoneyMicros("0", {allowZero: false}).error, "金额必须大于 0。");
  assert.deepEqual(moneyInput.validateMoneyMicros("0.000001"), {micros: 1, error: ""});
  assert.equal(moneyInput.validateMoneyMicros("0.0000001").micros, null);
  assert.equal(moneyInput.validateMoneyMicros("1e3").micros, null);
  assert.equal(moneyInput.validateMoneyMicros("-1").micros, null);
  assert.deepEqual(moneyInput.validateMoneyMicros("-1.5", {allowNegative: true}), {micros: -1_500_000, error: ""});
  assert.equal(moneyInput.validateMoneyMicros("0.5", {minMicros: 1_000_000}).error, "金额不能小于 $1.00。");
  assert.equal(moneyInput.validateMoneyMicros("20", {maxMicros: 10_000_000}).error, "金额不能大于 $10.00。");
});
