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
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-dm-test-"));

let systemMod;
let httpMod;

function transpile(srcPath, outName, replacements = {}) {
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
    throw new Error(`Transpile failed for ${outName}: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let code = outputText;
  for (const [from, to] of Object.entries(replacements)) {
    code = code.replaceAll(from, to);
  }
  const outPath = join(tmpRoot, outName);
  writeFileSync(outPath, code, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const fleetIdUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "fleet-id.ts"), "fleet-id.mjs", {'"zod"': JSON.stringify(zodUrl)})).href;
  const commonUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "common.ts"), "common.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./fleet-id"': JSON.stringify(fleetIdUrl),
  })).href;
  const authUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "auth.ts"), "auth.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./common"': JSON.stringify(commonUrl),
    '"./fleet-id"': JSON.stringify(fleetIdUrl),
  })).href;
  const systemUrl = pathToFileURL(transpile(join(webDir, "src", "schemas", "system.ts"), "system.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"./common"': JSON.stringify(commonUrl),
    '"./auth"': JSON.stringify(authUrl),
  })).href;
  const schemasStubUrl = pathToFileURL(join(tmpRoot, "schemas-stub.mjs")).href;
  writeFileSync(
    join(tmpRoot, "schemas-stub.mjs"),
    `import {z} from ${JSON.stringify(zodUrl)}; export const instant = z.string(); export const opsLiveSchema = z.any(); export const probeReportSchema = z.any(); export const usageStreamEvent = z.any(); export const usageSummary = z.any();\n`,
    "utf8",
  );
  const httpUrl = pathToFileURL(transpile(join(webDir, "src", "lib", "http.ts"), "http.mjs", {
    '"zod"': JSON.stringify(zodUrl),
    '"@/schemas"': JSON.stringify(schemasStubUrl),
  })).href;
  systemMod = await import(systemUrl);
  httpMod = await import(httpUrl);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test results.
  }
});

test("site_step_up_required uses unified human-readable hint", () => {
  const expected = "该站点开启了官方敏感操作二次验证，中控台无法代为执行，请在该站点的单站面板中操作。";
  assert.equal(httpMod.ERROR_CODE_HINTS.site_step_up_required, expected);
  assert.equal(httpMod.resolveErrorHint("site_step_up_required", "generic server hint"), expected);
  assert.equal(httpMod.resolveErrorHint("other_code", "server hint"), "server hint");
});

test("data management Zod schemas reject leaked host paths and credentials", () => {
  assert.equal(
    systemMod.dmAgentHealthSchema.safeParse({enabled: false, status: "unavailable", reason_code: "DATA_MANAGEMENT_DEPRECATED"}).success,
    true,
  );
  assert.equal(
    systemMod.dmAgentHealthSchema.safeParse({enabled: false, status: "unavailable", socket_path: "/tmp/dm.sock"}).success,
    false,
  );

  const validCfg = {
    source_mode: "direct",
    retention_days: 14,
    keep_last: 10,
    active_postgres_profile_id: "pg-1",
    active_redis_profile_id: "rd-1",
    active_s3_profile_id: "s3-1",
    postgres: {host: "127.0.0.1", port: 5432, user: "u", password_configured: true, database: "sub2api", ssl_mode: "disable", container_name: ""},
    redis: {addr: "127.0.0.1:6379", username: "", password_configured: true, db: 0, container_name: ""},
    s3: {enabled: true, endpoint: "https://s3.test", region: "us-east-1", bucket: "b", access_key_id: "AK", secret_access_key_configured: true, prefix: "p/", force_path_style: true, use_ssl: true},
  };
  assert.equal(systemMod.dmConfigSchema.safeParse(validCfg).success, true);
  assert.equal(systemMod.dmConfigSchema.safeParse({...validCfg, backup_root: "/var/backups"}).success, false);
  assert.equal(systemMod.dmConfigSchema.safeParse({...validCfg, sqlite_path: "/var/legacy.db"}).success, false);
  assert.equal(systemMod.dmConfigSchema.safeParse({...validCfg, postgres: {...validCfg.postgres, password: "leak"}}).success, false);
  assert.equal(systemMod.dmConfigSchema.safeParse({...validCfg, s3: {...validCfg.s3, secret_access_key: "leak"}}).success, false);

  const validJob = {
    job_id: "job-1",
    backup_type: "full",
    status: "succeeded",
    triggered_by: "admin:1",
    artifact: {file_name: "full.tar.gz.enc", size_bytes: 1024, sha256: "abc"},
  };
  assert.equal(systemMod.dmBackupJobSchema.safeParse(validJob).success, true);
  assert.equal(systemMod.dmBackupJobSchema.safeParse({...validJob, artifact: {...validJob.artifact, local_path: "/var/backups/full.tar.gz.enc"}}).success, false);
  assert.equal(systemMod.dmBackupJobSchema.safeParse({...validJob, idempotency_key: "secret"}).success, false);
});
