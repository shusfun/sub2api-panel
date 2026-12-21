import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";
import {exprReferencesId, scanIdExposureViolations} from "../scripts/id-exposure-guard.mjs";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-id-guard-"));
let formatMod;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const formatSrc = readFileSync(join(webDir, "src", "lib", "format.ts"), "utf8");
  const {outputText} = ts.transpileModule(formatSrc, {
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
    },
  });
  const outPath = join(tmpRoot, "format.mjs");
  writeFileSync(outPath, outputText, "utf8");
  formatMod = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("entityLabel returns first non-empty trimmed candidate and falls back to 未知", () => {
  assert.equal(formatMod.entityLabel("alice@example.com"), "alice@example.com");
  assert.equal(formatMod.entityLabel("  alice@example.com  "), "alice@example.com");
  assert.equal(formatMod.entityLabel("", "   ", "alice"), "alice");
  assert.equal(formatMod.entityLabel(null, undefined, ""), "未知");
  assert.equal(formatMod.entityLabel("   "), "未知");
  assert.equal(formatMod.entityLabel(), "未知");
});

test("scanIdExposureViolations flags template, concat, and JSX ID fallbacks", () => {
  const cases = [
    ["template hash", 'const a = <span aria-label={`用户 #${row.user_id}`} />;'],
    ["template bare hash", 'const a = `#${groupID}`;'],
    ["template user", 'const a = row.user_email || `用户 ${row.user_id}`;'],
    ["template group", 'const a = `分组 ${sub.group_id}`;'],
    ["template channel group", 'const a = `渠道分组 ${row.group_id}`;'],
    ["template account", 'const a = `账号 #${accID}`;'],
    ["template upstream account", 'const a = `上游账号 ${item.account_id}`;'],
    ["template key", 'const a = `Key ${f.api_key_id}`;'],
    ["template secret key", 'const a = `密钥 ${row.api_key_id}`;'],
    ["template title attr", 'const a = <div title={`订阅进度 · #${sub.id}`} />;'],
    ["string concat", 'const a = row.user_email || "用户 #" + row.user_id;'],
    ["jsx text hash", 'const a = <span>#{row.id}</span>;'],
    ["bare exemption without reason", '// id-fallback-ok\nconst a = <span>#{row.id}</span>;'],
    ["empty reason exemption", '// id-fallback-ok:   \nconst a = <span>#{row.id}</span>;'],
  ];
  for (const [name, src] of cases) {
    const hits = scanIdExposureViolations("sample.tsx", src);
    assert.ok(hits.length >= 1, `expected violation for ${name}: ${src}`);
  }
});

test("scanIdExposureViolations allows display names, URLs, SVG masks, and reasoned exemptions", () => {
  const allowed = [
    'const a = <Checkbox label={`选择用户 ${row.email}`} />;',
    'const a = <Button aria-label={`移除用户 ${labels[id] || "未知"}`} />;',
    'const a = <Button aria-label={`移除 ${entityLabel(r.user_email)} 专属倍率`} />;',
    'const a = <g mask={`url(#${maskID})`} />;',
    'const a = `/admin/users/${row.id}/subscriptions`;',
    'const a = <span>{`第 ${idx + 1} 次上游尝试`}</span>;',
    'const a = <span key={`item-${row.id}`}>{entityLabel(row.name)}</span>;',
    '// id-fallback-ok: 清理任务自身编号\nconst a = <span>#{row.id}</span>;',
    'const a = <span>#{row.id}</span>; // id-fallback-ok: 订单自身编号',
    'const a = `用户 ${moneyMicros(ov.revenue.users_micros)}`;',
  ];
  for (const src of allowed) {
    const hits = scanIdExposureViolations("sample.tsx", src);
    assert.deepEqual(hits, [], `unexpected violation for: ${src}`);
  }
});

test("exprReferencesId distinguishes ID identifiers from display fields", () => {
  const check = code => {
    const ast = ts.createSourceFile("x.ts", `const _ = (${code});`, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
    const stmt = ast.statements[0];
    return exprReferencesId(stmt.declarationList.declarations[0].initializer);
  };
  assert.equal(check("row.id"), true);
  assert.equal(check("row.user_id"), true);
  assert.equal(check("accID"), true);
  assert.equal(check("String(row.group_id)"), true);
  assert.equal(check("deleting?.id ?? ''"), true);
  assert.equal(check("row.email"), false);
  assert.equal(check("labels[id]"), false);
  assert.equal(check("idx + 1"), false);
  assert.equal(check("entityLabel(row.name)"), false);
});
