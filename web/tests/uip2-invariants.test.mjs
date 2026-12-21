import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-uip2-"));

let rankingMod;
let userLogicMod;

function transpileFile(srcPath, outName, rewrites = []) {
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
    throw new Error(`Transpile failed for ${srcPath}: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let rewritten = outputText;
  for (const [pattern, replacement] of rewrites) {
    rewritten = rewritten.replace(pattern, replacement);
  }
  const outPath = join(tmpRoot, `${outName}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  transpileFile(join(webDir, "src", "app", "route-tables.ts"), "route-tables");
  transpileFile(join(webDir, "src", "lib", "money.ts"), "money");
  transpileFile(join(webDir, "src", "app", "standalone-nav.ts"), "standalone-nav", [
    [/from\s+"\.\/route-tables"/g, 'from "./route-tables.mjs"'],
  ]);
  transpileFile(join(webDir, "src", "features", "standalone", "user", "logic.ts"), "user-logic", [
    [/from\s+"\.\.\/\.\.\/\.\.\/app\/route-tables"/g, 'from "./route-tables.mjs"'],
    [/from\s+"\.\.\/\.\.\/\.\.\/app\/standalone-nav"/g, 'from "./standalone-nav.mjs"'],
    [/from\s+"\.\.\/\.\.\/\.\.\/lib\/money"/g, 'from "./money.mjs"'],
  ]);
  transpileFile(join(webDir, "src", "features", "observe", "usage", "usage-ranking.ts"), "usage-ranking");
  rankingMod = await import(pathToFileURL(join(tmpRoot, "usage-ranking.mjs")).href);
  userLogicMod = await import(pathToFileURL(join(tmpRoot, "user-logic.mjs")).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("buildUserRankingSlices invariant: top N + other users equals full total across all metrics", () => {
  // Construct 17 users; server truncates ranking to top 12 by cost, while passing full 17-user totals.
  const allUsers = Array.from({length: 17}, (_, idx) => {
    const id = idx + 1;
    return {
      user_id: id,
      email: `user${id}@example.test`,
      requests: id * 10,
      total_tokens: id * 1000,
      actual_cost_micros: (18 - id) * 100_000,
    };
  });
  const total = allUsers.reduce(
    (acc, u) => ({
      requests: acc.requests + u.requests,
      total_tokens: acc.total_tokens + u.total_tokens,
      actual_cost_micros: acc.actual_cost_micros + u.actual_cost_micros,
    }),
    {requests: 0, total_tokens: 0, actual_cost_micros: 0},
  );
  const top12 = allUsers.slice(0, 12);
  const colors = ["#1", "#2", "#3", "#4", "#5", "#6"];

  for (const metric of ["actual_cost_micros", "total_tokens", "requests"]) {
    const slices = rankingMod.buildUserRankingSlices(top12, metric, colors, "#9", total, 6);
    assert.equal(slices.length, 7, `expected 6 top slices + other for ${metric}`);
    assert.equal(slices[6].name, "其他用户");
    const valueSum = slices.reduce((sum, s) => sum + s.value, 0);
    const reqSum = slices.reduce((sum, s) => sum + s.requests, 0);
    assert.equal(valueSum, total[metric], `value invariant failed for ${metric}`);
    assert.equal(reqSum, total.requests, `requests invariant failed for ${metric}`);
  }

  // Empty and exact-6 edge cases.
  assert.deepEqual(rankingMod.buildUserRankingSlices([], "actual_cost_micros", colors, "#9", {requests: 0, total_tokens: 0, actual_cost_micros: 0}, 6), []);
  const six = allUsers.slice(0, 6);
  const sixTotal = six.reduce(
    (acc, u) => ({
      requests: acc.requests + u.requests,
      total_tokens: acc.total_tokens + u.total_tokens,
      actual_cost_micros: acc.actual_cost_micros + u.actual_cost_micros,
    }),
    {requests: 0, total_tokens: 0, actual_cost_micros: 0},
  );
  assert.equal(rankingMod.buildUserRankingSlices(six, "actual_cost_micros", colors, "#9", sixTotal, 6).length, 6);
});

test("redeem history labels and amount formatting cover all official types and dirty boundaries", () => {
  assert.equal(userLogicMod.formatRedeemTypeLabel("balance"), "余额");
  assert.equal(userLogicMod.formatRedeemTypeLabel("admin_balance"), "管理员调整余额");
  assert.equal(userLogicMod.formatRedeemTypeLabel("affiliate_balance"), "返利转入余额");
  assert.equal(userLogicMod.formatRedeemTypeLabel("concurrency"), "并发额度");
  assert.equal(userLogicMod.formatRedeemTypeLabel("admin_concurrency"), "管理员调整并发");
  assert.equal(userLogicMod.formatRedeemTypeLabel("subscription"), "订阅");
  assert.equal(userLogicMod.formatRedeemTypeLabel("invitation"), "邀请码");
  assert.equal(userLogicMod.formatRedeemTypeLabel("payment"), "支付履约");
  assert.equal(userLogicMod.formatRedeemTypeLabel("payment_balance"), "支付充值");
  assert.equal(userLogicMod.formatRedeemTypeLabel("payment_subscription"), "支付订阅");
  assert.equal(userLogicMod.formatRedeemTypeLabel(""), "未知");
  assert.equal(userLogicMod.formatRedeemTypeLabel(null), "未知");
  assert.equal(userLogicMod.formatRedeemTypeLabel("something_else"), "未知");

  assert.equal(userLogicMod.formatRedeemAmount({type: "balance", value_micros: 10_000_000}), "$10.00");
  assert.equal(userLogicMod.formatRedeemAmount({type: "admin_balance", value_micros: 20_500_000}), "$20.50");
  assert.equal(userLogicMod.formatRedeemAmount({type: "admin_balance", value_micros: -5_000_000}), "-$5.00");
  assert.equal(userLogicMod.formatRedeemAmount({type: "affiliate_balance", value_micros: 0}), "$0.00");
  assert.equal(userLogicMod.formatRedeemAmount({type: "payment_balance", value_micros: 100_000_000}), "$100.00");
  assert.equal(userLogicMod.formatRedeemAmount({type: "admin_concurrency", quantity: 5}), "+5 并发");
  assert.equal(userLogicMod.formatRedeemAmount({type: "admin_concurrency", quantity: -2}), "-2 并发");
  assert.equal(userLogicMod.formatRedeemAmount({type: "concurrency", quantity: null}), "未知");
  assert.equal(userLogicMod.formatRedeemAmount({type: "subscription", validity_days: 30}), "30 天");
  assert.equal(userLogicMod.formatRedeemAmount({type: "payment_subscription", validity_days: 0, quantity: 7}), "7 天");
  assert.equal(userLogicMod.formatRedeemAmount({type: "subscription", validity_days: 0, quantity: 0}), "未知");
  assert.equal(userLogicMod.formatRedeemAmount({type: "invitation", quantity: 0}), "注册资格");
  assert.equal(userLogicMod.formatRedeemAmount({type: "admin_balance"}), "未知");
});

test("FormGrid does not use container inline-size containment and code-dialogs removes key={kind} workaround", () => {
  const formsCss = readFileSync(join(webDir, "src", "ui", "styles", "forms.css"), "utf8");
  const containerBlock = formsCss.match(/\.form-grid-container\s*\{[^}]*\}/);
  assert.ok(containerBlock, "expected .form-grid-container rule in forms.css");
  assert.doesNotMatch(containerBlock[0], /container\s*:|container-type\s*:/, ".form-grid-container must not declare inline-size container containment");
  assert.doesNotMatch(formsCss, /@container\s+weir-form-grid/, "forms.css must not depend on @container weir-form-grid");

  const codeDialogs = readFileSync(join(webDir, "src", "features", "billing", "codes", "code-dialogs.tsx"), "utf8");
  assert.doesNotMatch(codeDialogs, /<FormGrid\s+key=/, "GenerateRedeemDialog must not rely on FormGrid key remount workaround");

  const dataTable = readFileSync(join(webDir, "src", "ui", "data", "data-table.tsx"), "utf8");
  assert.doesNotMatch(dataTable, /选择 \$\{String\(id\)\}/, "DataTable selection checkbox must not leak raw row id");
});
