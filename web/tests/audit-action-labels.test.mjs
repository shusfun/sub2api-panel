import assert from "node:assert/strict";
import {mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const repoDir = resolve(webDir, "..");

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-audit-labels-"));
let labelsMod;

function walkGoFiles(dir) {
  const out = [];
  for (const entry of readdirSync(dir, {withFileTypes: true})) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      out.push(...walkGoFiles(full));
    } else if (full.endsWith(".go") && !full.endsWith("_test.go")) {
      out.push(full);
    }
  }
  return out;
}

function collectGoPathConstants(files) {
  const constants = new Map();
  // Seed simple string constants first, then iterate to resolve concatenations like imageStoragePath = backupPath + "/image-storage".
  const defs = [];
  for (const file of files) {
    const src = readFileSync(file, "utf8");
    for (const m of src.matchAll(/\bconst\s+([A-Za-z_]\w*)\s*=\s*([^\r\n]+)/g)) {
      defs.push({name: m[1], expr: m[2].replace(/\/\/.*$/, "").trim()});
    }
  }
  for (let pass = 0; pass < 4; pass += 1) {
    for (const {name, expr} of defs) {
      const value = evalStringConcat(expr, constants);
      if (value !== undefined) constants.set(name, value);
    }
  }
  return constants;
}

function evalStringConcat(expr, constants) {
  const parts = expr.split("+").map(s => s.trim());
  if (!parts.length) return undefined;
  let result = "";
  for (const part of parts) {
    if (part.startsWith('"') && part.endsWith('"') && part.length >= 2) {
      result += part.slice(1, -1);
    } else if (constants.has(part)) {
      result += constants.get(part);
    } else {
      return undefined;
    }
  }
  return result;
}

function extractBackendWriteRoutesAndActions() {
  const files = [
    ...walkGoFiles(join(repoDir, "internal", "server")),
    ...walkGoFiles(join(repoDir, "internal", "center")),
  ];
  const globalConsts = collectGoPathConstants(files);
  const routes = new Set();
  const namedActions = new Set();

  for (const file of files) {
    const src = readFileSync(file, "utf8");
    const localConsts = new Map(globalConsts);
    for (const m of src.matchAll(/\bbase\s*:=\s*([^\r\n]+)/g)) {
      const val = evalStringConcat(m[1].replace(/\/\/.*$/, "").trim(), localConsts);
      if (val !== undefined) localConsts.set("base", val);
    }

    // Match Route/Public/mount(mux, pattern, ...) and HandleFunc(pattern, ...)
    const routePatterns = [
      /\b(?:Route|Public|mount)\s*\([^,]+,\s*([^,]+),/g,
      /\bHandleFunc\s*\(\s*([^,]+),/g,
    ];
    for (const re of routePatterns) {
      for (const m of src.matchAll(re)) {
        const expr = m[1].trim();
        const resolved = evalStringConcat(expr, localConsts);
        if (resolved === undefined) continue;
        const match = resolved.match(/^(POST|PUT|PATCH|DELETE)\s+(\/api\/\S+)$/);
        if (!match) continue;
        const path = match[2];
        // Gate machine-to-machine endpoints do not create console operator audit rows.
        if (path.startsWith("/api/v1/gate/")) continue;
        routes.add(`${match[1]} ${path}`);
      }
    }

    // Match explicitly named audit action strings emitted by handlers/services.
    const actionPatterns = [
      /AuditTarget\s*\{[^}]*\bAction:\s*"([^"]+)"/g,
      /\bs\.audit\([^,]+,[^,]+,\s*"([^"]+)"/g,
      /\baccountAction\("([^"]+)"\)/g,
      /\bbatchAccountIDsAction\("([^"]+)"\)/g,
      /\bruleDelete\("([^"]+)"\)/g,
      /\bopsErrorResolve\([^,]+,\s*"([^"]+)"\)/g,
      /\bs\.transition\([^,]+,[^,]+,[^,]+,[^,]+,\s*"([^"]+)"/g,
    ];
    for (const re of actionPatterns) {
      for (const m of src.matchAll(re)) {
        namedActions.add(m[1]);
      }
    }
  }

  return {routes: [...routes].sort(), namedActions: [...namedActions].sort()};
}

test.before(async () => {
  const formatSrc = readFileSync(join(webDir, "src", "lib", "format.ts"), "utf8");
  const formatOut = ts.transpileModule(formatSrc, {
    fileName: "format.ts",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (formatOut.diagnostics?.length) {
    throw new Error(`Transpile failed for format.ts: ${formatOut.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const formatPath = join(tmpRoot, "format.mjs");
  writeFileSync(formatPath, formatOut.outputText, "utf8");

  const src = readFileSync(join(webDir, "src", "features", "system", "audit-action-labels.ts"), "utf8");
  const out = ts.transpileModule(src, {
    fileName: "audit-action-labels.ts",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for audit-action-labels.ts: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const outPath = join(tmpRoot, "audit-action-labels.mjs");
  writeFileSync(
    outPath,
    out.outputText.replaceAll('"@/lib/format"', JSON.stringify(pathToFileURL(formatPath).href)),
    "utf8",
  );
  labelsMod = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("every backend mutating route and named audit action has a Chinese label", () => {
  const {routes, namedActions} = extractBackendWriteRoutesAndActions();
  assert.ok(routes.length >= 200, `expected >= 200 mutating routes, got ${routes.length}`);
  assert.ok(namedActions.length >= 20, `expected >= 20 named actions, got ${namedActions.length}`);

  const {formatAuditAction, routeActionLabels} = labelsMod;
  const missingRoutes = [];
  for (const route of routes) {
    const label = routeActionLabels[route];
    if (!label || !/[\u4e00-\u9fa5]/.test(label)) {
      missingRoutes.push(route);
      continue;
    }
    const method = route.split(" ")[0];
    const formatted = formatAuditAction(route, method);
    if (!/[\u4e00-\u9fa5]/.test(formatted) || formatted === route) {
      missingRoutes.push(`${route} (formatted=${formatted})`);
    }
  }
  assert.deepEqual(missingRoutes, [], `Missing Chinese audit labels for backend write routes:\n${missingRoutes.join("\n")}`);

  const missingActions = [];
  for (const action of namedActions) {
    const formatted = formatAuditAction(action, "POST");
    if (!/[\u4e00-\u9fa5]/.test(formatted) || formatted === action) {
      missingActions.push(`${action} (formatted=${formatted})`);
    }
  }
  assert.deepEqual(missingActions, [], `Missing Chinese audit labels for named actions:\n${missingActions.join("\n")}`);
});

test("formatAuditAction matches concrete paths, V3 regressions, and boundaries", () => {
  const {formatAuditAction} = labelsMod;
  // Exact routes seen in V3 02_audit_logs_list.png
  assert.equal(formatAuditAction("PUT /api/settings/profile", "PUT"), "更新个人资料");
  assert.equal(formatAuditAction("POST /api/settings/totp/setup", "POST"), "发起两步验证绑定");
  assert.equal(formatAuditAction("POST /api/settings/totp/enable", "POST"), "启用两步验证");
  assert.equal(formatAuditAction("POST /api/settings/totp/disable", "POST"), "停用两步验证");
  // Concrete parameterized paths & static precedence
  assert.equal(formatAuditAction("PUT /api/admin/users/42", "PUT"), "更新用户");
  assert.equal(formatAuditAction("POST /api/admin/accounts/123/balance", "POST"), "刷新上游账号余额");
  assert.equal(formatAuditAction("POST /api/admin/accounts/batch-delete", "POST"), "批量删除上游账号");
  assert.equal(formatAuditAction("PATCH /api/fleet/sites/site-alpha", "PATCH"), "更新站点信息");
  assert.equal(formatAuditAction("PUT /api/fleet/keys/site-alpha/99/purpose", "PUT"), "修改 Key 用途");
  // Boundaries
  assert.equal(formatAuditAction("", "POST"), "提交操作");
  assert.equal(formatAuditAction("   ", "PUT"), "更新配置");
  assert.equal(formatAuditAction("已自定义中文", "POST"), "已自定义中文");
});
