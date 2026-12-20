import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {createRequire} from "node:module";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const repoDir = resolve(webDir, "..");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;

const truthTablePath = join(repoDir, "internal", "platform", "testdata", "permission_truth_table.json");
const truthTable = JSON.parse(readFileSync(truthTablePath, "utf8"));

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-auth-perms-"));
let authMod;

function transpileSchema(name) {
  const srcPath = join(webDir, "src", "schemas", `${name}.ts`);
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
    throw new Error(`Transpile failed for ${name}.ts: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const rewritten = outputText
    .replaceAll('"zod"', JSON.stringify(zodUrl))
    .replace(/from\s+"\.\/([\w-]+)"/g, 'from "./$1.mjs"');
  const outPath = join(tmpRoot, `${name}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  for (const name of ["common", "fleet-id", "auth"]) {
    transpileSchema(name);
  }
  authMod = await import(pathToFileURL(join(tmpRoot, "auth.mjs")).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

function buildSession(op) {
  return {
    mode: "center",
    authenticated: true,
    setup_required: false,
    operator_id: op.id,
    email: "test@panel.test",
    display_name: "Test",
    role_code: op.role_code,
    admin: op.role_code === "owner",
    csrf: "csrf-test",
    step_up_enabled: false,
    totp_enabled: false,
    permissions: {
      all_actions: [...truthTable.all_actions],
      role_rules: structuredClone(truthTable.role_rules),
      effective: op.expected_effective.map(rule => ({
        role_code: rule.role_code,
        site_key: rule.site_key,
        actions: [...(truthTable.role_rules[rule.role_code] ?? [])],
      })),
    },
    session_id: 1,
    remember: false,
    expires_at: "2026-12-21T00:00:00Z",
    absolute_expires_at: "2026-12-27T00:00:00Z",
  };
}

test("canOperatorAt matches backend CheckAccess shared truth table", () => {
  for (const tc of truthTable.cases) {
    const op = truthTable.operators[tc.op];
    assert.ok(op, `missing operator fixture ${tc.op}`);
    const session = buildSession(op);
    const got = authMod.canOperatorAt(session, tc.action, tc.site_key);
    assert.equal(
      got,
      tc.want,
      `canOperatorAt(${tc.op}, ${JSON.stringify(tc.action)}, ${JSON.stringify(tc.site_key)}) = ${got}, want ${tc.want}`,
    );
  }
});

test("canOperatorAny matches backend CanAny shared truth table", () => {
  for (const tc of truthTable.can_any_cases) {
    const op = truthTable.operators[tc.op];
    assert.ok(op, `missing operator fixture ${tc.op}`);
    const session = buildSession(op);
    const got = authMod.canOperatorAny(session, tc.action);
    assert.equal(
      got,
      tc.want,
      `canOperatorAny(${tc.op}, ${JSON.stringify(tc.action)}) = ${got}, want ${tc.want}`,
    );
  }
});

test("canOperatorAt fails closed on dirty, unknown, and tampered inputs", () => {
  const owner = buildSession(truthTable.operators.owner);
  assert.equal(authMod.canOperatorAt(null, "site.read", ""), false);
  assert.equal(authMod.canOperatorAt(undefined, "site.read", "site-alpha"), false);
  assert.equal(authMod.canOperatorAt(owner, "", ""), false);
  assert.equal(authMod.canOperatorAt(owner, "unknown.action", "site-alpha"), false);
  assert.equal(authMod.canOperatorAt(owner, "site.read", "bad key!"), false);
  assert.equal(authMod.canOperatorAt(owner, "site.read", null), false);
  assert.equal(authMod.canOperatorAt(owner, "site.read", undefined), false);

  // Even if role_code === "owner", an empty effective list must fail closed.
  const emptyOwner = {
    ...owner,
    permissions: {...owner.permissions, effective: []},
  };
  assert.equal(authMod.canOperatorAt(emptyOwner, "site.read", ""), false);
  assert.equal(authMod.canOperatorAny(emptyOwner, "site.read"), false);

  // Tampered effective rule with unknown role or invalid site_key must be ignored.
  const tampered = {
    ...owner,
    role_code: "operator",
    permissions: {
      ...owner.permissions,
      effective: [
        {role_code: "superadmin", site_key: "", actions: ["site.read"]},
        {role_code: "operator", site_key: "bad key!", actions: ["site.read"]},
      ],
    },
  };
  assert.equal(authMod.canOperatorAt(tampered, "site.read", ""), false);
  assert.equal(authMod.canOperatorAt(tampered, "site.read", "site-alpha"), false);
  assert.equal(authMod.canOperatorAny(tampered, "site.read"), false);
});

test("permissionRuleSchema accepts site_key and global empty string, rejects legacy site_id", () => {
  assert.equal(
    authMod.permissionRuleSchema.safeParse({
      role_code: "operator",
      site_key: "site-alpha",
      actions: ["site.read"],
    }).success,
    true,
  );
  assert.equal(
    authMod.permissionRuleSchema.safeParse({
      role_code: "owner",
      site_key: "",
      actions: ["site.read"],
    }).success,
    true,
  );
  assert.equal(
    authMod.permissionRuleSchema.safeParse({
      role_code: "operator",
      site_id: 1,
      actions: ["site.read"],
    }).success,
    false,
  );
  assert.equal(
    authMod.permissionRuleSchema.safeParse({
      role_code: "operator",
      site_key: 1,
      actions: ["site.read"],
    }).success,
    false,
  );
  assert.equal(
    authMod.permissionRuleSchema.safeParse({
      role_code: "operator",
      site_key: "bad key!",
      actions: ["site.read"],
    }).success,
    false,
  );
});
