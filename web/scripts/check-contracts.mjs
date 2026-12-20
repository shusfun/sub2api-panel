import {execFileSync} from "node:child_process";
import {mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {createRequire} from "node:module";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(scriptDir, "..");
const repoDir = resolve(webDir, "..");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;

const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-fleet-contracts-"));
const fixturesDir = join(tmpRoot, "fixtures");
const compiledDir = join(tmpRoot, "schemas");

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
  const outPath = join(compiledDir, `${name}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

try {
  execFileSync(
    "go",
    ["test", "-run", "^TestFleetContractFixtures$", "./internal/center"],
    {
      cwd: repoDir,
      stdio: "inherit",
      env: {
        ...process.env,
        GOMEMLIMIT: "8GiB",
        CONTRACT_OUT_DIR: fixturesDir,
      },
    },
  );

  // Transpile the fleet schema graph into ESM modules under tmpdir.
  const {mkdirSync} = await import("node:fs");
  mkdirSync(compiledDir, {recursive: true});
  const schemaNames = [
    "common",
    "fleet-id",
    "auth",
    "fleet-overview",
    "fleet-sites",
    "fleet-jobs",
    "fleet-upgrade",
    "fleet-supply",
    "fleet-users",
  ];
  const mods = {};
  for (const name of schemaNames) {
    const outPath = transpileSchema(name);
    mods[name] = await import(pathToFileURL(outPath).href);
  }

  const cases = [
    ["session_owner.json", mods["auth"].sessionSchema],
    ["session_owner.json", mods["auth"].sessionProbeSchema],
    ["session_operator_site.json", mods["auth"].sessionSchema],
    ["session_operator_global.json", mods["auth"].sessionSchema],
    ["audit.json", mods["auth"].auditPageSchema],
    ["overview.json", mods["fleet-overview"].fleetOverviewSchema],
    ["todos.json", mods["fleet-overview"].fleetTodosResponseSchema],
    ["todos_upgrade_unknown.json", mods["fleet-overview"].fleetTodosResponseSchema],
    ["sites.json", mods["fleet-sites"].fleetSitesResponseSchema],
    ["sites_upgrade_unknown.json", mods["fleet-sites"].fleetSitesResponseSchema],
    ["site_detail.json", mods["fleet-sites"].fleetSiteDetailSchema],
    ["site_detail_upgrade_unknown.json", mods["fleet-sites"].fleetSiteDetailSchema],
    ["command_status.json", mods["fleet-sites"].fleetCommandStatusSchema],
    ["suppliers.json", mods["fleet-supply"].fleetSuppliersResponseSchema],
    ["accounts.json", mods["fleet-supply"].fleetAccountsResponseSchema],
    ["account_detail.json", mods["fleet-supply"].fleetAccountDetailSchema],
    ["groups.json", mods["fleet-supply"].fleetGroupsResponseSchema],
    ["users.json", mods["fleet-users"].fleetUsersResponseSchema],
    ["users_merged.json", mods["fleet-users"].fleetUsersResponseSchema],
    ["user_keys.json", mods["fleet-users"].fleetUserKeysResponseSchema],
    ["jobs_list.json", mods["fleet-jobs"].fleetJobsResponseSchema],
    ["job_plan.json", mods["fleet-jobs"].fleetJobPlanResponseSchema],
    ["job_detail.json", mods["fleet-jobs"].fleetJobDetailSchema],
    ["templates.json", mods["fleet-jobs"].fleetTemplatesResponseSchema],
    ["drifts.json", mods["fleet-jobs"].fleetDriftsResponseSchema],
    ["upgrades_releases.json", mods["fleet-upgrade"].fleetReleasesResponseSchema],
    ["upgrades_releases_unavailable.json", mods["fleet-upgrade"].fleetReleasesResponseSchema],
    ["upgrades_list.json", mods["fleet-upgrade"].fleetUpgradeListResponseSchema],
    ["upgrade_detail.json", mods["fleet-upgrade"].fleetUpgradeDetailSchema],
  ];

  const failures = [];
  for (const [file, schema] of cases) {
    const raw = readFileSync(join(fixturesDir, file), "utf8");
    const parsed = JSON.parse(raw);
    const res = schema.safeParse(parsed);
    if (!res.success) {
      failures.push(`${file}: ${JSON.stringify(res.error.issues, null, 2)}`);
    }
  }

  // Also ensure unknown keys and numeric site IDs are strictly rejected.
  const siteFixture = JSON.parse(readFileSync(join(fixturesDir, "sites.json"), "utf8"));
  if (mods["fleet-sites"].fleetSitesResponseSchema.safeParse({...siteFixture, unexpected: 1}).success) {
    failures.push("sites.json: strict schema unexpectedly accepted unknown top-level field");
  }
  const mutatedItem = {...siteFixture.items[0], site_key: 1};
  if (mods["fleet-sites"].fleetSiteItemSchema.safeParse(mutatedItem).success) {
    failures.push("sites.json: strict schema unexpectedly accepted numeric site_key");
  }
  const accountsFixture = JSON.parse(readFileSync(join(fixturesDir, "accounts.json"), "utf8"));
  const mutatedAcc = {...accountsFixture.items[0], account_id: 10};
  if (mods["fleet-supply"].fleetAccountSchema.safeParse(mutatedAcc).success) {
    failures.push("accounts.json: strict schema unexpectedly accepted numeric account_id");
  }
  const templatesFixture = JSON.parse(readFileSync(join(fixturesDir, "templates.json"), "utf8"));
  const mutatedTpl = {...templatesFixture.items[0], id: 1};
  if (mods["fleet-jobs"].fleetTemplateSchema.safeParse(mutatedTpl).success) {
    failures.push("templates.json: strict schema unexpectedly accepted numeric template id");
  }
  const sessionSiteFixture = JSON.parse(readFileSync(join(fixturesDir, "session_operator_site.json"), "utf8"));
  let negativeCases = 4;
  if (mods["auth"].permissionRuleSchema.safeParse({...sessionSiteFixture.permissions.effective[0], site_id: 1}).success) {
    failures.push("session_operator_site.json: permissionRuleSchema unexpectedly accepted legacy site_id");
  }
  negativeCases++;
  if (mods["auth"].permissionRuleSchema.safeParse({...sessionSiteFixture.permissions.effective[0], site_key: 1}).success) {
    failures.push("session_operator_site.json: permissionRuleSchema unexpectedly accepted numeric site_key");
  }
  negativeCases++;
  if (mods["auth"].permissionRuleSchema.safeParse({...sessionSiteFixture.permissions.effective[0], site_key: "bad key!"}).success) {
    failures.push("session_operator_site.json: permissionRuleSchema unexpectedly accepted invalid site_key");
  }
  negativeCases++;
  if (mods["auth"].permissionSnapshotSchema.safeParse({...sessionSiteFixture.permissions, extra: true}).success) {
    failures.push("session_operator_site.json: permissionSnapshotSchema unexpectedly accepted unknown field");
  }
  negativeCases++;
  const auditFixture = JSON.parse(readFileSync(join(fixturesDir, "audit.json"), "utf8"));
  if (mods["auth"].auditEventSchema.safeParse({...auditFixture.items[0], site_id: 1}).success) {
    failures.push("audit.json: auditEventSchema unexpectedly accepted legacy site_id");
  }
  negativeCases++;
  if (mods["auth"].auditEventSchema.safeParse({...auditFixture.items[0], site_key: 1}).success) {
    failures.push("audit.json: auditEventSchema unexpectedly accepted numeric site_key");
  }
  negativeCases++;
  if (mods["auth"].auditEventSchema.safeParse({...auditFixture.items[0], site_key: "bad key!"}).success) {
    failures.push("audit.json: auditEventSchema unexpectedly accepted invalid site_key");
  }
  negativeCases++;
  if (mods["auth"].auditEventSchema.safeParse({...auditFixture.items[0], extra: true}).success) {
    failures.push("audit.json: auditEventSchema unexpectedly accepted unknown field");
  }
  negativeCases++;
  const userKeysFixture = JSON.parse(readFileSync(join(fixturesDir, "user_keys.json"), "utf8"));
  if (mods["fleet-users"].fleetUserKeySchema.safeParse({...userKeysFixture.items[0], key: "sk-plaintext"}).success) {
    failures.push("user_keys.json: fleetUserKeySchema unexpectedly accepted plaintext key field");
  }
  negativeCases++;
  if (mods["fleet-users"].fleetUserKeySchema.safeParse({...userKeysFixture.items[0], site_id: 1}).success) {
    failures.push("user_keys.json: fleetUserKeySchema unexpectedly accepted legacy site_id");
  }
  negativeCases++;
  if (mods["fleet-users"].fleetUserKeySchema.safeParse({...userKeysFixture.items[0], key_id: 1}).success) {
    failures.push("user_keys.json: fleetUserKeySchema unexpectedly accepted numeric key_id");
  }
  negativeCases++;

  const releasesOkFixture = JSON.parse(readFileSync(join(fixturesDir, "upgrades_releases.json"), "utf8"));
  if (releasesOkFixture.remote_status !== "ok" || typeof releasesOkFixture.latest !== "string" || releasesOkFixture.latest.length === 0) {
    failures.push("upgrades_releases.json: expected remote_status='ok' with non-empty latest version");
  }
  const releasesOfflineFixture = JSON.parse(readFileSync(join(fixturesDir, "upgrades_releases_unavailable.json"), "utf8"));
  if (
    releasesOfflineFixture.remote_status !== "unavailable" ||
    releasesOfflineFixture.latest !== null ||
    !Array.isArray(releasesOfflineFixture.releases) ||
    releasesOfflineFixture.releases.length !== 0 ||
    !Array.isArray(releasesOfflineFixture.distribution) ||
    releasesOfflineFixture.distribution.length === 0
  ) {
    failures.push("upgrades_releases_unavailable.json: expected remote_status='unavailable', latest=null, empty releases, and non-empty distribution");
  }
  if (mods["fleet-upgrade"].fleetReleasesResponseSchema.safeParse({...releasesOfflineFixture, remote_status: "down"}).success) {
    failures.push("upgrades_releases_unavailable.json: strict schema unexpectedly accepted unknown remote_status");
  }
  negativeCases++;
  const {remote_status: _droppedRemoteStatus, ...missingRemoteStatus} = releasesOfflineFixture;
  if (mods["fleet-upgrade"].fleetReleasesResponseSchema.safeParse(missingRemoteStatus).success) {
    failures.push("upgrades_releases_unavailable.json: strict schema unexpectedly accepted missing remote_status");
  }
  negativeCases++;
  if (mods["fleet-upgrade"].fleetReleasesResponseSchema.safeParse({...releasesOfflineFixture, unexpected: 1}).success) {
    failures.push("upgrades_releases_unavailable.json: strict schema unexpectedly accepted unknown top-level field");
  }
  negativeCases++;

  // Verify three-state upgrade_available across known and unknown latest release fixtures.
  if (!siteFixture.items.some(i => i.upgrade_available === true) || !siteFixture.items.some(i => i.upgrade_available === false)) {
    failures.push("sites.json: expected both upgrade_available=true and upgrade_available=false items");
  }
  const sitesUnknownFixture = JSON.parse(readFileSync(join(fixturesDir, "sites_upgrade_unknown.json"), "utf8"));
  if (!sitesUnknownFixture.items.length || !sitesUnknownFixture.items.every(i => Object.hasOwn(i, "upgrade_available") && i.upgrade_available === null)) {
    failures.push("sites_upgrade_unknown.json: expected explicit upgrade_available=null on all items");
  }
  const siteDetailUnknownFixture = JSON.parse(readFileSync(join(fixturesDir, "site_detail_upgrade_unknown.json"), "utf8"));
  if (!Object.hasOwn(siteDetailUnknownFixture, "upgrade_available") || siteDetailUnknownFixture.upgrade_available !== null) {
    failures.push("site_detail_upgrade_unknown.json: expected explicit upgrade_available=null");
  }
  const todosUnknownFixture = JSON.parse(readFileSync(join(fixturesDir, "todos_upgrade_unknown.json"), "utf8"));
  if (todosUnknownFixture.items.some(i => i.id === "upgrade_available")) {
    failures.push("todos_upgrade_unknown.json: upgrade_available todo must not be emitted when latest is unknown");
  }
  if (mods["fleet-sites"].fleetSiteItemSchema.safeParse({...siteFixture.items[0], upgrade_available: "unknown"}).success) {
    failures.push("sites.json: strict schema unexpectedly accepted string upgrade_available");
  }
  negativeCases++;
  const {upgrade_available: _droppedUpgradeAvail, ...missingUpgradeAvail} = siteFixture.items[0];
  if (mods["fleet-sites"].fleetSiteItemSchema.safeParse(missingUpgradeAvail).success) {
    failures.push("sites.json: strict schema unexpectedly accepted missing upgrade_available");
  }
  negativeCases++;
  if (mods["fleet-sites"].fleetSiteDetailSchema.safeParse({...siteDetailUnknownFixture, upgrade_available: 0}).success) {
    failures.push("site_detail_upgrade_unknown.json: strict schema unexpectedly accepted numeric upgrade_available");
  }
  negativeCases++;

  if (failures.length > 0) {
    console.error("Contract verification FAILED:\n" + failures.join("\n"));
    process.exitCode = 1;
  } else {
    console.log(`前后端契约测试通过：已严格校验 ${cases.length} 个真实后端 JSON 响应及 ${negativeCases} 个反向拒绝用例。`);
  }
} finally {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask original contract failures.
  }
}
