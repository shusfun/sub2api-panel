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
    ["test", "-run", "^(TestFleetContractFixtures|TestSystemContractFixtures)$", "./internal/center"],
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
  execFileSync(
    "go",
    [
      "test",
      "-run",
      "^(TestStandaloneAuthContractFixtures|TestUserProxyContractFixtures)$",
      "./internal/standalone/auth",
      "./internal/standalone/userproxy",
    ],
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

  // Transpile the fleet and system schema graphs into ESM modules under tmpdir.
  const {mkdirSync, readdirSync} = await import("node:fs");
  mkdirSync(compiledDir, {recursive: true});
  const schemaNames = [
    "fleet-id",
    "common",
    "auth",
    "fleet-overview",
    "fleet-sites",
    "fleet-jobs",
    "fleet-upgrade",
    "fleet-supply",
    "fleet-users",
    "system",
    "ledger",
    "pool",
    "billing",
    "users",
    "affiliates",
    "observe",
    "user",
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
    ["session_devices.json", mods["auth"].sessionDevicesSchema],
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
    ["settings_profile.json", mods["system"].operatorProfileSchema],
    ["settings_totp.json", mods["system"].totpStatusSchema],
    ["settings_totp_method.json", mods["system"].totpMethodSchema],
    ["settings_totp_setup.json", mods["system"].totpSetupSchema],
    ["admin_audit_logs.json", mods["system"].adminAuditPageSchema],
    ["admin_audit_log_detail.json", mods["system"].adminAuditEntrySchema],
    ["admin_builtin_modules.json", mods["system"].adminPluginsBundleSchema],
    ["admin_ledger_settings.json", mods["ledger"].ledgerSettings],
    ["admin_settings_sections.json", mods["system"].adminSettingSectionsSchema],
    ["admin_connection.json", mods["system"].adminConnectionInfoSchema],
    ["admin_system_version.json", mods["system"].adminSystemVersionSchema],
    ["admin_mail_templates.json", mods["system"].adminMailTemplatesSchema],
    ["admin_mail_template.json", mods["system"].adminMailTemplateSchema],
    ["admin_legacy_key.json", mods["system"].adminLegacyKeyStatusSchema],
    ["admin_access_keys.json", mods["system"].adminAccessKeysSchema],
    ["admin_backups.json", mods["system"].adminBackupRowSchema.array()],
    ["admin_backups_s3.json", mods["system"].adminBackupStorageSchema],
    ["admin_backups_schedule.json", mods["system"].adminBackupScheduleSchema],
    ["admin_image_storage.json", mods["system"].adminImageStorageStateSchema],
    ["admin_announcements.json", mods["common"].page(mods["system"].adminAnnouncementSummarySchema)],
    ["admin_risk_config.json", mods["system"].adminRiskConfigSchema],
    ["admin_risk_logs.json", mods["common"].page(mods["system"].adminRiskLogSchema)],
    ["admin_payment_orders.json", mods["common"].page(mods["system"].adminPaymentOrderSchema)],
    ["admin_accounts.json", mods["common"].page(mods["pool"].account)],
    ["admin_accounts_batch_create.json", mods["pool"].accountBatchCreateResultSchema],
    ["admin_groups.json", mods["common"].page(mods["pool"].adminGroupRow)],
    ["admin_proxies.json", mods["common"].page(mods["pool"].proxyRow)],
    ["admin_proxies_export.json", mods["pool"].proxyExportBundleSchema],
    ["admin_proxies_import.json", mods["pool"].proxyImportResultSchema],
    ["admin_channels.json", mods["common"].page(mods["pool"].channelRowSchema)],
    ["admin_passthrough_rules.json", mods["common"].page(mods["pool"].passthroughRuleSchema)],
    ["admin_channel_monitors.json", mods["common"].page(mods["common"].named.extend({provider: mods["common"].named.shape.name, primary_model: mods["common"].named.shape.name}))],
    ["admin_redeem_codes.json", mods["common"].page(mods["billing"].redeemCodeRow)],
    ["admin_subscriptions.json", mods["common"].page(mods["users"].adminSubscriptionRow)],
    ["admin_affiliates_users.json", mods["common"].page(mods["affiliates"].affiliateUserRow)],
    ["admin_affiliates_rebates.json", mods["common"].page(mods["affiliates"].affiliateRebateRow)],
    ["admin_usage.json", mods["common"].page(mods["observe"].usageRecord)],
    ["admin_usage_summary.json", mods["observe"].usageSummary],
    ["admin_subscription_progress.json", mods["users"].subscriptionProgressSchema],
    ["admin_group_live_capability.json", mods["pool"].groupLiveCapabilitySchema],
    ["admin_users.json", mods["common"].page(mods["users"].userRow)],
    ["admin_user_detail.json", mods["users"].adminUserDetailSchema],
    ["admin_user_balance_history.json", mods["common"].page(mods["users"].balanceHistoryRow)],
    ["admin_user_keys.json", mods["common"].page(mods["users"].keyRow)],
    ["admin_user_rpm_status.json", mods["users"].userRpmStatusSchema],
    ["admin_dashboard_user_breakdown.json", mods["observe"].dashboardUserBreakdownSchema],
    ["admin_payment_dashboard.json", mods["billing"].paymentDashboardSchema],
    ["admin_payment_config.json", mods["billing"].paymentConfigSchema],
    ["admin_payment_plans.json", mods["billing"].paymentPlanSchema.array()],
    ["admin_payment_providers.json", mods["billing"].paymentProviderInstanceSchema.array()],
    ["patrol_board.json", mods["observe"].patrolBoardSchema],
    ["patrol_policies.json", mods["observe"].patrolPolicySchema.array()],
    ["patrol_run_detail.json", mods["observe"].patrolRunDetailSchema],
    ["patrol_templates.json", mods["observe"].probeTemplateSchema.array()],
    ["standalone_login_ok.json", mods["auth"].standaloneLoginResponseSchema],
    ["standalone_login_ok.json", mods["auth"].standaloneSessionSchema],
    ["standalone_login_2fa.json", mods["auth"].standaloneLoginResponseSchema],
    ["standalone_login_2fa.json", mods["auth"].standaloneChallenge2FASchema],
    ["standalone_login_2fa_ok.json", mods["auth"].standaloneLogin2FAResponseSchema],
    ["standalone_err_invalid_creds.json", mods["auth"].standaloneAuthErrorSchema],
    ["standalone_err_challenge_exp.json", mods["auth"].standaloneAuthErrorSchema],
    ["standalone_config_degraded.json", mods["common"].standaloneConfigSchema],
    ["standalone_oauth_complete_email_bind.json", mods["auth"].standaloneOAuthCompleteEmailResponseSchema],
    ["standalone_oauth_complete_email_bind.json", mods["auth"].standaloneChallengeBindSchema],
    ["up_profile.json", mods["user"].userProfileSchema],
    ["up_message.json", mods["user"].userMessageSchema],
    ["up_keys.json", mods["user"].userKeyPageSchema],
    ["up_key_detail.json", mods["user"].userKeySchema],
    ["up_key_created.json", mods["user"].userKeyCreatedSchema],
    ["up_usage.json", mods["user"].userUsagePageSchema],
    ["up_usage_stats.json", mods["user"].userUsageStatsSchema],
    ["up_usage_trend.json", mods["user"].userUsageTrendSchema],
    ["up_redeem.json", mods["user"].userRedeemCodeSchema],
    ["up_redeem_history.json", mods["user"].userRedeemHistorySchema],
    ["up_subscriptions.json", mods["user"].userSubscriptionsListSchema],
    ["up_subscription_progress.json", mods["user"].userSubscriptionProgressListSchema],
    ["up_groups.json", mods["user"].userGroupsListSchema],
    ["up_announcements.json", mods["user"].userAnnouncementsListSchema],
    ["up_totp_status.json", mods["user"].userTOTPStatusSchema],
    ["up_totp_verification_method.json", mods["user"].userTOTPVerificationMethodSchema],
    ["up_totp_setup.json", mods["user"].userTOTPSetupSchema],
    ["up_totp_success.json", mods["user"].userSuccessSchema],
    ["up_channels.json", mods["user"].userChannelsListSchema],
    ["up_models.json", mods["user"].userModelPlazaSchema],
    ["up_mcp_config.json", mods["user"].userMCPConfigSchema],
    ["up_mcp_grants.json", mods["user"].userMCPGrantsListSchema],
    ["up_mcp_revoke.json", mods["user"].userMCPRevokeSchema],
    ["up_mcp_consent.json", mods["user"].userMCPConsentSchema],
    ["up_mcp_authorize_result.json", mods["user"].userMCPAuthorizeResultSchema],
    ["up_public_key_usage_quota.json", mods["auth"].standalonePublicKeyUsageSchema],
    ["up_public_key_usage_unrestricted.json", mods["auth"].standalonePublicKeyUsageSchema],
  ];
  for (const file of readdirSync(fixturesDir)) {
    if (file.startsWith("admin_setting_section_") && file.endsWith(".json")) {
      cases.push([file, mods["system"].adminSettingSectionSchema]);
    }
  }

  const failures = [];
  const staticFixturesDir = join(scriptDir, "fixtures");
  for (const [file, schema] of cases) {
    const raw = readFileSync(join(fixturesDir, file), "utf8");
    const parsed = JSON.parse(raw);
    const res = schema.safeParse(parsed);
    if (!res.success) {
      failures.push(`${file}: ${JSON.stringify(res.error.issues, null, 2)}`);
    }
  }

  // Validate hand-authored standalone & center config/session sample fixtures (until S-B2 generates real ones).
  const staticCases = [
    ["center_config.json", mods["common"].configSchema],
    ["center_config.json", mods["common"].centerConfigSchema],
    ["standalone_config.json", mods["common"].configSchema],
    ["standalone_config.json", mods["common"].standaloneConfigSchema],
    ["standalone_session_admin.json", mods["auth"].sessionSchema],
    ["standalone_session_admin.json", mods["auth"].standaloneSessionSchema],
    ["standalone_session_admin.json", mods["auth"].sessionProbeSchema],
    ["standalone_session_user.json", mods["auth"].sessionSchema],
    ["standalone_session_user.json", mods["auth"].standaloneSessionSchema],
    ["standalone_session_user.json", mods["auth"].sessionProbeSchema],
    ["standalone_session_unauthenticated.json", mods["auth"].sessionProbeSchema],
    ["standalone_session_unauthenticated.json", mods["auth"].standaloneSessionUnauthSchema],
  ];
  for (const [file, schema] of staticCases) {
    const parsed = JSON.parse(readFileSync(join(staticFixturesDir, file), "utf8"));
    const res = schema.safeParse(parsed);
    if (!res.success) {
      failures.push(`fixtures/${file}: ${JSON.stringify(res.error.issues, null, 2)}`);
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

  // Strict rejection checks for system, settings, and admin audit contracts.
  const profileFixture = JSON.parse(readFileSync(join(fixturesDir, "settings_profile.json"), "utf8"));
  if (mods["system"].operatorProfileSchema.safeParse({...profileFixture, balance: 100}).success) {
    failures.push("settings_profile.json: strict schema unexpectedly accepted legacy terminal-user balance field");
  }
  negativeCases++;
  if (mods["system"].operatorProfileSchema.safeParse({...profileFixture, username: "dup"}).success) {
    failures.push("settings_profile.json: strict schema unexpectedly accepted duplicate username field");
  }
  negativeCases++;
  const adminAuditFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_audit_logs.json"), "utf8"));
  if (mods["system"].adminAuditEntrySchema.safeParse({...adminAuditFixture.items[0], auth_method: "session"}).success) {
    failures.push("admin_audit_logs.json: strict schema unexpectedly accepted legacy auth_method field");
  }
  negativeCases++;
  if (mods["system"].adminAuditEntrySchema.safeParse({...adminAuditFixture.items[0], site_id: 1}).success) {
    failures.push("admin_audit_logs.json: strict schema unexpectedly accepted legacy site_id field");
  }
  negativeCases++;
  const pluginsFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_builtin_modules.json"), "utf8"));
  if (mods["system"].adminPluginsBundleSchema.safeParse({...pluginsFixture, upstream_enabled: true}).success) {
    failures.push("admin_builtin_modules.json: strict schema unexpectedly accepted removed upstream_enabled field");
  }
  negativeCases++;
  const connFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_connection.json"), "utf8"));
  if (mods["system"].adminConnectionInfoSchema.safeParse({...connFixture, upstream: "http://legacy"}).success) {
    failures.push("admin_connection.json: strict schema unexpectedly accepted legacy upstream field");
  }
  negativeCases++;
  if (mods["system"].totpMethodSchema.safeParse({method: "email"}).success) {
    failures.push("settings_totp_method.json: strict schema unexpectedly accepted unsupported email method");
  }
  negativeCases++;

  // Strict rejection checks for proxy export credential stripping.
  const proxyExportFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_proxies_export.json"), "utf8"));
  if (JSON.stringify(proxyExportFixture).includes("password") || JSON.stringify(proxyExportFixture).includes("username") || JSON.stringify(proxyExportFixture).includes("proxy_key")) {
    failures.push("admin_proxies_export.json: response leaked credential field");
  }
  if (mods["pool"].proxyExportRowSchema.safeParse({...proxyExportFixture.proxies[0], password: "leak"}).success) {
    failures.push("admin_proxies_export.json: strict schema unexpectedly accepted password field");
  }
  negativeCases++;
  if (mods["pool"].proxyExportRowSchema.safeParse({...proxyExportFixture.proxies[0], proxy_key: "socks5://u:p@h:1"}).success) {
    failures.push("admin_proxies_export.json: strict schema unexpectedly accepted proxy_key field");
  }
  negativeCases++;
  const proxyImportFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_proxies_import.json"), "utf8"));
  if (mods["pool"].proxyImportResultSchema.safeParse({...proxyImportFixture, site_id: 1}).success) {
    failures.push("admin_proxies_import.json: strict schema unexpectedly accepted legacy site_id field");
  }
  negativeCases++;
  const batchCreateFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_accounts_batch_create.json"), "utf8"));
  if (mods["pool"].accountBatchCreateResultSchema.safeParse({...batchCreateFixture, site_id: 1}).success) {
    failures.push("admin_accounts_batch_create.json: strict schema unexpectedly accepted legacy site_id field");
  }
  negativeCases++;

  // Ensure no legacy fixture exposes site_id and strict row schemas reject site_id.
  for (const file of readdirSync(fixturesDir)) {
    if (!file.endsWith(".json")) continue;
    const raw = readFileSync(join(fixturesDir, file), "utf8");
    if (raw.includes('"site_id"')) {
      failures.push(`${file}: response leaked forbidden site_id field`);
    }
  }
  const legacySiteIdChecks = [
    ["admin_payment_orders.json", mods["system"].adminPaymentOrderSchema, true],
    ["admin_accounts.json", mods["pool"].account, true],
    ["admin_groups.json", mods["pool"].adminGroupRow, true],
    ["admin_proxies.json", mods["pool"].proxyRow, true],
    ["admin_channels.json", mods["pool"].channelRowSchema, true],
    ["admin_passthrough_rules.json", mods["pool"].passthroughRuleSchema, true],
    ["admin_redeem_codes.json", mods["billing"].redeemCodeRow, true],
    ["admin_subscriptions.json", mods["users"].adminSubscriptionRow, true],
    ["admin_affiliates_users.json", mods["affiliates"].affiliateUserRow, true],
    ["admin_affiliates_rebates.json", mods["affiliates"].affiliateRebateRow, true],
    ["admin_usage.json", mods["observe"].usageRecord, true],
    ["admin_backups.json", mods["system"].adminBackupRowSchema, false],
    ["admin_announcements.json", mods["system"].adminAnnouncementSummarySchema, true],
    ["admin_risk_logs.json", mods["system"].adminRiskLogSchema, true],
  ];
  for (const [file, rowSchema, isPage] of legacySiteIdChecks) {
    const parsed = JSON.parse(readFileSync(join(fixturesDir, file), "utf8"));
    const sample = isPage ? parsed.items[0] : parsed[0];
    if (!sample) {
      failures.push(`${file}: expected at least one fixture row for negative site_id check`);
      continue;
    }
    if (rowSchema.strict().safeParse({...sample, site_id: 1}).success) {
      failures.push(`${file}: strict schema unexpectedly accepted legacy site_id field`);
    }
    negativeCases++;
  }
  const rebateFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_affiliates_rebates.json"), "utf8"));
  const rebateSample = rebateFixture.items[0];
  for (const badCur of ["USD", "CNY", 123, null]) {
    if (mods["affiliates"].affiliateRebateRow.strict().safeParse({...rebateSample, currency: badCur}).success) {
      failures.push(`admin_affiliates_rebates.json: strict schema unexpectedly accepted currency=${JSON.stringify(badCur)}`);
    }
    negativeCases++;
  }
  if (mods["affiliates"].affiliateRebateRow.strict().safeParse({...rebateSample, extra: "leak"}).success) {
    failures.push("admin_affiliates_rebates.json: strict schema unexpectedly accepted unknown field");
  }
  negativeCases++;

  // Strict rejection checks for mode-discriminated config/session schemas and token leakage.
  const centerCfg = JSON.parse(readFileSync(join(staticFixturesDir, "center_config.json"), "utf8"));
  const standaloneCfg = JSON.parse(readFileSync(join(staticFixturesDir, "standalone_config.json"), "utf8"));
  const standaloneAdmin = JSON.parse(readFileSync(join(staticFixturesDir, "standalone_session_admin.json"), "utf8"));
  const standaloneUser = JSON.parse(readFileSync(join(staticFixturesDir, "standalone_session_user.json"), "utf8"));
  const standaloneUnauth = JSON.parse(readFileSync(join(staticFixturesDir, "standalone_session_unauthenticated.json"), "utf8"));

  const {mode: _droppedMode, ...standaloneCfgNoMode} = standaloneCfg;
  const modeRejectChecks = [
    ["standalone_config missing mode", mods["common"].configSchema, standaloneCfgNoMode],
    ["standalone_config unknown field", mods["common"].configSchema, {...standaloneCfg, extra: true}],
    ["standalone_config with center dev_accounts", mods["common"].configSchema, {...standaloneCfg, dev_accounts: []}],
    ["standalone_config with center setup_required", mods["common"].configSchema, {...standaloneCfg, setup_required: false}],
    ["center_config with standalone site_key", mods["common"].configSchema, {...centerCfg, site_key: "site-alpha"}],
    ["center_config with standalone features", mods["common"].configSchema, {...centerCfg, features: standaloneCfg.features}],
    ["standalone_session_admin with operator_id", mods["auth"].sessionSchema, {...standaloneAdmin, operator_id: 1}],
    ["standalone_session_admin with role_code", mods["auth"].sessionSchema, {...standaloneAdmin, role_code: "owner"}],
    ["standalone_session_admin with access_token leak", mods["auth"].sessionSchema, {...standaloneAdmin, access_token: "secret"}],
    ["standalone_session_admin with refresh_token leak", mods["auth"].sessionSchema, {...standaloneAdmin, refresh_token: "secret"}],
    ["standalone_session_user invalid official_role", mods["auth"].sessionSchema, {...standaloneUser, official_role: "owner"}],
    ["standalone_session_user float balance_micros", mods["auth"].sessionSchema, {...standaloneUser, balance_micros: 1.5}],
    ["standalone_session_user numeric user_id", mods["auth"].sessionSchema, {...standaloneUser, user_id: 101}],
    ["standalone_session_unauthenticated with user_id", mods["auth"].sessionProbeSchema, {...standaloneUnauth, user_id: "101"}],
    ["standalone_login_2fa with temp_token leak", mods["auth"].standaloneChallenge2FASchema, {requires_2fa: true, challenge_id: "cid", user_email_masked: "a***@b.com", temp_token: "leak"}],
    ["standalone_login_ok with access_token leak", mods["auth"].standaloneLoginResponseSchema, {...standaloneAdmin, access_token: "leak"}],
    ["standalone_auth_error unknown code", mods["auth"].standaloneAuthErrorSchema, {code: "raw_upstream_error", hint: "x", request_id: "1"}],
  ];
  for (const [label, schema, sample] of modeRejectChecks) {
    if (schema.safeParse(sample).success) {
      failures.push(`${label}: strict schema unexpectedly accepted invalid payload`);
    }
    negativeCases++;
  }

  // Verify frontend OAUTH_CALLBACK_PAYLOAD_KEYS matches backend allowedOAuthPayloadKeys exactly.
  const routeTablesSrc = readFileSync(join(webDir, "src", "app", "route-tables.ts"), "utf8");
  const routeTablesOut = ts.transpileModule(routeTablesSrc, {
    fileName: "route-tables.ts",
    compilerOptions: {module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022},
  }).outputText;
  writeFileSync(join(compiledDir, "route-tables.mjs"), routeTablesOut, "utf8");
  const logicSrc = readFileSync(join(webDir, "src", "features", "standalone", "auth", "logic.ts"), "utf8");
  const logicOut = ts.transpileModule(logicSrc, {
    fileName: "logic.ts",
    compilerOptions: {module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022},
  }).outputText
    .replace(/from\s+"\.\.\/\.\.\/\.\.\/app\/route-tables"/g, 'from "./route-tables.mjs"')
    .replace(/from\s+"\.\.\/\.\.\/\.\.\/schemas\/auth"/g, 'from "./auth.mjs"')
    .replace(/from\s+"\.\.\/\.\.\/\.\.\/schemas\/common"/g, 'from "./common.mjs"');
  writeFileSync(join(compiledDir, "logic.mjs"), logicOut, "utf8");
  const logicMod = await import(pathToFileURL(join(compiledDir, "logic.mjs")).href);
  const backendOAuthKeys = JSON.parse(readFileSync(join(fixturesDir, "standalone_oauth_payload_keys.json"), "utf8"));
  const frontendOAuthKeys = [...logicMod.OAUTH_CALLBACK_PAYLOAD_KEYS].sort();
  if (JSON.stringify(frontendOAuthKeys) !== JSON.stringify(backendOAuthKeys)) {
    failures.push(`OAUTH_CALLBACK_PAYLOAD_KEYS mismatch: frontend=${JSON.stringify(frontendOAuthKeys)} backend=${JSON.stringify(backendOAuthKeys)}`);
  }

  // Strict rejection checks for standalone public key usage and center omitted dev_accounts.
  const {dev_accounts: _droppedDevAccounts, ...centerCfgNoDev} = centerCfg;
  if (!mods["common"].centerConfigSchema.safeParse(centerCfgNoDev).success) {
    failures.push("center_config without dev_accounts: centerConfigSchema unexpectedly rejected omitted dev_accounts");
  }
  const quotaFixture = JSON.parse(readFileSync(join(fixturesDir, "up_public_key_usage_quota.json"), "utf8"));
  const publicRejectChecks = [
    ["public_key_usage echoed key leak", mods["auth"].standalonePublicKeyUsageSchema, {...quotaFixture, key: "sk-leak"}],
    ["public_key_usage echoed api_key leak", mods["auth"].standalonePublicKeyUsageSchema, {...quotaFixture, api_key: "sk-leak"}],
    ["public_key_usage account_cost leak", mods["auth"].standalonePublicKeyUsageSchema, {...quotaFixture, model_stats: [{...quotaFixture.model_stats[0], account_cost: 0.5}]}],
    ["public_key_usage float limit_micros", mods["auth"].standalonePublicKeyUsageSchema, {...quotaFixture, limit_micros: 1.5}],
    ["oauth_complete_email_bind temp_token leak", mods["auth"].standaloneOAuthCompleteEmailResponseSchema, {requires_bind: true, challenge_id: "c1", temp_token: "leak"}],
  ];
  for (const [label, schema, sample] of publicRejectChecks) {
    if (schema.safeParse(sample).success) {
      failures.push(`${label}: strict schema unexpectedly accepted invalid payload`);
    }
    negativeCases++;
  }

  // Strict rejection checks for standalone /api/user/* schemas.
  const userProfile = JSON.parse(readFileSync(join(fixturesDir, "up_profile.json"), "utf8"));
  const userKeys = JSON.parse(readFileSync(join(fixturesDir, "up_keys.json"), "utf8"));
  const userKeyDetail = JSON.parse(readFileSync(join(fixturesDir, "up_key_detail.json"), "utf8"));
  const userKeyCreated = JSON.parse(readFileSync(join(fixturesDir, "up_key_created.json"), "utf8"));
  const userUsage = JSON.parse(readFileSync(join(fixturesDir, "up_usage.json"), "utf8"));
  const userUsageStats = JSON.parse(readFileSync(join(fixturesDir, "up_usage_stats.json"), "utf8"));
  const userRedeem = JSON.parse(readFileSync(join(fixturesDir, "up_redeem.json"), "utf8"));
  const userGroups = JSON.parse(readFileSync(join(fixturesDir, "up_groups.json"), "utf8"));
  const userChannels = JSON.parse(readFileSync(join(fixturesDir, "up_channels.json"), "utf8"));
  const userModels = JSON.parse(readFileSync(join(fixturesDir, "up_models.json"), "utf8"));

  const userRedeemHistory = JSON.parse(readFileSync(join(fixturesDir, "up_redeem_history.json"), "utf8"));
  const userMCPGrants = JSON.parse(readFileSync(join(fixturesDir, "up_mcp_grants.json"), "utf8"));
  const userMCPConsent = JSON.parse(readFileSync(join(fixturesDir, "up_mcp_consent.json"), "utf8"));
  const userRejectChecks = [
    ["user_profile unknown field", mods["user"].userProfileSchema, {...userProfile, password_hash: "leak"}],
    ["user_profile legacy threshold_type", mods["user"].userProfileSchema, {...userProfile, balance_notify_threshold_type: "fixed"}],
    ["user_profile legacy extra_emails", mods["user"].userProfileSchema, {...userProfile, balance_notify_extra_emails: ["a@example.test"]}],
    ["user_profile numeric id", mods["user"].userProfileSchema, {...userProfile, id: 42}],
    ["user_profile numeric allowed_groups", mods["user"].userProfileSchema, {...userProfile, allowed_groups: [1]}],
    ["user_profile zero allowed_groups", mods["user"].userProfileSchema, {...userProfile, allowed_groups: ["0"]}],
    ["user_keys legacy page_size", mods["user"].userKeyPageSchema, {...userKeys, page: 1, page_size: 20}],
    ["user_keys plaintext key leak", mods["user"].userKeySchema, {...userKeys.items[0], key: "sk-plaintext"}],
    ["user_keys zero group_id", mods["user"].userKeySchema, {...userKeys.items[0], group_id: "0"}],
    ["user_key_detail plaintext key leak", mods["user"].userKeySchema, {...userKeyDetail, key: "sk-plaintext"}],
    ["user_key_detail numeric id", mods["user"].userKeySchema, {...userKeyDetail, id: 101}],
    ["user_key_created empty key", mods["user"].userKeyCreatedSchema, {...userKeyCreated, key: ""}],
    ["user_usage legacy page_size", mods["user"].userUsagePageSchema, {...userUsage, page: 1, page_size: 20}],
    ["user_usage leaked account_id", mods["user"].userUsageLogSchema, {...userUsage.items[0], account_id: "777"}],
    ["user_usage leaked upstream_endpoint", mods["user"].userUsageLogSchema, {...userUsage.items[0], upstream_endpoint: "https://x"}],
    ["user_usage numeric id", mods["user"].userUsageLogSchema, {...userUsage.items[0], id: 9001}],
    ["user_usage zero group_id", mods["user"].userUsageLogSchema, {...userUsage.items[0], group_id: "0"}],
    ["user_usage zero api_key_id", mods["user"].userUsageLogSchema, {...userUsage.items[0], api_key_id: "0"}],
    ["user_usage zero subscription_id", mods["user"].userUsageLogSchema, {...userUsage.items[0], subscription_id: "0"}],
    ["user_usage_stats leaked total_account_cost", mods["user"].userUsageStatsSchema, {...userUsageStats, total_account_cost: 0.5}],
    ["user_redeem plaintext code leak", mods["user"].userRedeemCodeSchema, {...userRedeem, code: "RDM-PLAINTEXT"}],
    ["user_redeem zero group_id", mods["user"].userRedeemCodeSchema, {...userRedeem, group_id: "0"}],
    ["user_redeem_history zero group_id", mods["user"].userRedeemHistorySchema, {items: [{...userRedeemHistory.items[0], group_id: "0"}]}],
    ["user_groups unknown field", mods["user"].userGroupSchema, {...userGroups.items[0], internal: true}],
    ["user_channels leaked channel id", mods["user"].userChannelSchema, {...userChannels.items[0], id: "99"}],
    ["user_models numeric group id", mods["user"].userModelPlazaGroupSchema, {...userModels.groups[0], id: 2}],
    ["user_totp_verification_method invalid", mods["user"].userTOTPVerificationMethodSchema, {method: "sms"}],
    ["user_mcp_grants access_token leak", mods["user"].userMCPGrantSchema, {...userMCPGrants.items[0], access_token: "leak"}],
    ["user_mcp_grants invalid scope", mods["user"].userMCPGrantSchema, {...userMCPGrants.items[0], scope: "owner"}],
    ["user_mcp_consent wrong scope", mods["user"].userMCPConsentSchema, {...userMCPConsent, scope: "admin"}],
    ["user_mcp_consent unknown field", mods["user"].userMCPConsentSchema, {...userMCPConsent, secret: "leak"}],
  ];
  for (const [label, schema, sample] of userRejectChecks) {
    if (schema.safeParse(sample).success) {
      failures.push(`${label}: strict schema unexpectedly accepted invalid payload`);
    }
    negativeCases++;
  }

  const adminUsersFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_users.json"), "utf8"));
  const adminUserDetailFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_user_detail.json"), "utf8"));
  const adminUserBalanceHistoryFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_user_balance_history.json"), "utf8"));
  const adminUserKeysFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_user_keys.json"), "utf8"));
  const adminUserDetailRejectChecks = [
    ["admin_users legacy float balance", mods["users"].userRow, {...adminUsersFixture.items[0], balance: 12.5}],
    ["admin_users float balance_micros", mods["users"].userRow, {...adminUsersFixture.items[0], balance_micros: 1.5}],
    ["admin_user_detail site_id leak", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, site_id: 1}],
    ["admin_user_detail password_hash leak", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, password_hash: "leak"}],
    ["admin_user_detail totp_secret leak", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, totp_secret: "leak"}],
    ["admin_user_detail access_token leak", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, access_token: "leak"}],
    ["admin_user_detail legacy float balance", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, balance: 12.5}],
    ["admin_user_detail float balance_micros", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, balance_micros: 1.5}],
    ["admin_user_detail numeric site_key", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, site_key: 1}],
    ["admin_user_detail invalid site_key", mods["users"].adminUserDetailSchema, {...adminUserDetailFixture, site_key: "bad!key"}],
    ["admin_user_balance_history legacy float value", mods["users"].balanceHistoryRow, {...adminUserBalanceHistoryFixture.items[0], value: 50.25}],
    ["admin_user_balance_history float value_micros", mods["users"].balanceHistoryRow, {...adminUserBalanceHistoryFixture.items[0], value_micros: 1.5}],
    ["admin_user_keys plaintext key leak", mods["users"].keyRow, {...adminUserKeysFixture.items[0], key: "sk-plaintext"}],
    ["admin_user_keys site_id leak", mods["users"].keyRow, {...adminUserKeysFixture.items[0], site_id: 1}],
    ["admin_user_keys legacy float quota", mods["users"].keyRow, {...adminUserKeysFixture.items[0], quota: 50}],
    ["admin_user_keys float quota_micros", mods["users"].keyRow, {...adminUserKeysFixture.items[0], quota_micros: 1.5}],
    ["admin_user_keys legacy float today_actual_cost", mods["users"].keyRow, {...adminUserKeysFixture.items[0], today_actual_cost: 1.2}],
  ];
  for (const [label, schema, sample] of adminUserDetailRejectChecks) {
    if (schema.safeParse(sample).success) {
      failures.push(`${label}: strict schema unexpectedly accepted invalid payload`);
    }
    negativeCases++;
  }

  // U3 negative checks: reject legacy float money fields and non-integer *_micros across all converged domains.
  const adminSubsFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_subscriptions.json"), "utf8"));
  const adminSubProgFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_subscription_progress.json"), "utf8"));
  const adminPayOrderFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_payment_orders.json"), "utf8"));
  const adminPayDashFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_payment_dashboard.json"), "utf8"));
  const adminPayCfgFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_payment_config.json"), "utf8"));
  const adminPayPlansFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_payment_plans.json"), "utf8"));
  const adminRedeemFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_redeem_codes.json"), "utf8"));
  const adminGroupsFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_groups.json"), "utf8"));
  const adminUsageFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_usage.json"), "utf8"));
  const adminUsageSummaryFixture = JSON.parse(readFileSync(join(fixturesDir, "admin_usage_summary.json"), "utf8"));
  const adminDashBreakdown = JSON.parse(readFileSync(join(fixturesDir, "admin_dashboard_user_breakdown.json"), "utf8"));
  const u3RejectChecks = [
    ["admin_subscriptions legacy daily_usage_usd", mods["users"].adminSubscriptionRow, {...adminSubsFixture.items[0], daily_usage_usd: 1.5}],
    ["admin_subscriptions float daily_usage_micros", mods["users"].adminSubscriptionRow, {...adminSubsFixture.items[0], daily_usage_micros: 1.5}],
    ["admin_subscription_progress legacy limit_usd", mods["users"].subscriptionWindowProgressSchema, {...adminSubProgFixture.daily, limit_usd: 10}],
    ["admin_subscription_progress float limit_micros", mods["users"].subscriptionWindowProgressSchema, {...adminSubProgFixture.daily, limit_micros: 10.5}],
    ["admin_affiliates_rebates legacy order_amount", mods["affiliates"].affiliateRebateRow, {...rebateSample, order_amount: 32.5}],
    ["admin_affiliates_rebates float rebate_amount_micros", mods["affiliates"].affiliateRebateRow, {...rebateSample, rebate_amount_micros: 3.25}],
    ["admin_payment_orders legacy pay_amount", mods["system"].adminPaymentOrderSchema, {...adminPayOrderFixture.items[0], pay_amount: 9.9}],
    ["admin_payment_orders currency rejected", mods["system"].adminPaymentOrderSchema, {...adminPayOrderFixture.items[0], currency: "CNY"}],
    ["admin_payment_orders float amount_micros", mods["system"].adminPaymentOrderSchema, {...adminPayOrderFixture.items[0], amount_micros: 9.9}],
    ["admin_payment_orders float bonus_amount_micros", mods["system"].adminPaymentOrderSchema, {...adminPayOrderFixture.items[0], bonus_amount_micros: 1.5}],
    ["admin_payment_dashboard legacy today_amount", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, today_amount: 10}],
    ["admin_payment_dashboard currency map rejected", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, today_amount_micros: {USD: 10}}],
    ["admin_payment_dashboard float today_amount_micros", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, today_amount_micros: 10.5}],
    ["admin_payment_dashboard currency top_users map rejected", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, top_users: {CNY: []}}],
    ["admin_payment_dashboard float pay_amount_micros", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, pay_amount_micros: 10.5}],
    ["admin_payment_dashboard float bonus_amount_micros", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, bonus_amount_micros: 2.5}],
    ["admin_payment_dashboard float refund_amount_micros", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, refund_amount_micros: 1.5}],
    ["admin_payment_dashboard negative pending_orders", mods["billing"].paymentDashboardSchema, {...adminPayDashFixture, pending_orders: -1}],
    ["admin_payment_config legacy min_amount", mods["billing"].paymentConfigSchema, {...adminPayCfgFixture, min_amount: 5}],
    ["admin_payment_config float min_amount_micros", mods["billing"].paymentConfigSchema, {...adminPayCfgFixture, min_amount_micros: 5.5}],
    ["admin_payment_plans legacy price", mods["billing"].paymentPlanSchema, {...adminPayPlansFixture[0], price: 49}],
    ["admin_payment_plans currency rejected", mods["billing"].paymentPlanSchema, {...adminPayPlansFixture[0], currency: "USD"}],
    ["admin_payment_plans float price_micros", mods["billing"].paymentPlanSchema, {...adminPayPlansFixture[0], price_micros: 49.5}],
    ["admin_redeem_codes legacy value", mods["billing"].redeemCodeRow, {...adminRedeemFixture.items[0], value: 10}],
    ["admin_redeem_codes float value_micros", mods["billing"].redeemCodeRow, {...adminRedeemFixture.items[0], value_micros: 10.5}],
    ["admin_groups legacy daily_limit_usd", mods["pool"].adminGroupRow, {...adminGroupsFixture.items[0], daily_limit_usd: 100}],
    ["admin_groups float today_cost_micros", mods["pool"].adminGroupRow, {...adminGroupsFixture.items[0], today_cost_micros: 1.5}],
    ["admin_usage legacy actual_cost", mods["observe"].usageRecord, {...adminUsageFixture.items[0], actual_cost: 0.1}],
    ["admin_usage float actual_cost_micros", mods["observe"].usageRecord, {...adminUsageFixture.items[0], actual_cost_micros: 0.1}],
    ["admin_usage_summary unknown field", mods["observe"].usageSummary, {...adminUsageSummaryFixture, extra_field: "nope"}],
    ["admin_dashboard_user_breakdown legacy actual_cost", mods["observe"].dashboardUserBreakdownItemSchema, {...adminDashBreakdown.users[0], actual_cost: 1.2}],
    ["admin_dashboard_user_breakdown float account_cost_micros", mods["observe"].dashboardUserBreakdownItemSchema, {...adminDashBreakdown.users[0], account_cost_micros: 1.2}],
    ["user_profile legacy balance_notify_threshold", mods["user"].userProfileSchema, {...userProfile, balance_notify_threshold: 10}],
    ["user_profile float frozen_balance_micros", mods["user"].userProfileSchema, {...userProfile, frozen_balance_micros: 1.5}],
    ["user_keys legacy quota", mods["user"].userKeySchema, {...userKeys.items[0], quota: 50}],
    ["user_keys float rate_limit_5h_micros", mods["user"].userKeySchema, {...userKeys.items[0], rate_limit_5h_micros: 5.5}],
    ["user_usage legacy actual_cost", mods["user"].userUsageLogSchema, {...userUsage.items[0], actual_cost: 0.5}],
    ["user_usage float cost_micros", mods["user"].userUsageLogSchema, {...userUsage.items[0], cost_micros: 0.5}],
    ["user_usage_stats legacy total_actual_cost", mods["user"].userUsageStatsSchema, {...userUsageStats, total_actual_cost: 1.5}],
    ["user_usage_stats float total_cost_micros", mods["user"].userUsageStatsSchema, {...userUsageStats, total_cost_micros: 1.5}],
    ["user_redeem legacy value", mods["user"].userRedeemCodeSchema, {...userRedeem, value: 10}],
    ["user_redeem float value_micros", mods["user"].userRedeemCodeSchema, {...userRedeem, value_micros: 10.5}],
  ];
  for (const [label, schema, sample] of u3RejectChecks) {
    if (schema.safeParse(sample).success) {
      failures.push(`${label}: strict schema unexpectedly accepted legacy/float money payload`);
    }
    negativeCases++;
  }

  if (!mods["observe"].usageSummary.safeParse({...adminUsageSummaryFixture, filtered_key_name: "Old Key（已删除）"}).success) {
    failures.push("admin_usage_summary with filtered_key_name was rejected");
  }
  // SSE usageStreamEvent unavailable reason contract checks.
  const nowISO = "2026-12-21T00:00:00Z";
  for (const reason of ["not_allowed", "sign_in_required", "upstream_error"]) {
    const res = mods["observe"].usageStreamEvent.safeParse({type: "unavailable", reason, server_time: nowISO});
    if (!res.success) {
      failures.push(`usageStreamEvent rejected valid unavailable reason ${reason}`);
    }
  }
  if (mods["observe"].usageStreamEvent.safeParse({type: "unavailable", reason: "unknown_reason", server_time: nowISO}).success) {
    failures.push("usageStreamEvent unexpectedly accepted unknown unavailable reason");
  }
  negativeCases++;

  // Strict site-isolation and secret-redaction checks for patrol contracts.
  const patrolBoard = JSON.parse(readFileSync(join(fixturesDir, "patrol_board.json"), "utf8"));
  const patrolPolicies = JSON.parse(readFileSync(join(fixturesDir, "patrol_policies.json"), "utf8"));
  const patrolRun = JSON.parse(readFileSync(join(fixturesDir, "patrol_run_detail.json"), "utf8"));
  const patrolRejectChecks = [
    ["patrol_board row with site_id", mods["observe"].patrolGroupBoardSchema, {...patrolBoard.groups[0], site_id: 1}],
    ["patrol_board row with numeric site_key", mods["observe"].patrolGroupBoardSchema, {...patrolBoard.groups[0], site_key: 1}],
    ["patrol_board row with unknown field", mods["observe"].patrolGroupBoardSchema, {...patrolBoard.groups[0], extra: true}],
    ["patrol_policy with site_id", mods["observe"].patrolPolicySchema, {...patrolPolicies[0], site_id: 1}],
    ["patrol_policy with plaintext patrol_api_key", mods["observe"].patrolPolicySchema, {...patrolPolicies[0], patrol_api_key: "sk-plain"}],
    ["patrol_policy with patrol_api_key_enc", mods["observe"].patrolPolicySchema, {...patrolPolicies[0], patrol_api_key_enc: "enc:v1:abc"}],
    ["patrol_policy with numeric site_key", mods["observe"].patrolPolicySchema, {...patrolPolicies[0], site_key: 1}],
    ["patrol_run_detail with site_id", mods["observe"].patrolRunDetailSchema, {...patrolRun, site_id: 1}],
    ["patrol_run_detail with unknown field", mods["observe"].patrolRunDetailSchema, {...patrolRun, extra: true}],
  ];
  for (const [label, schema, sample] of patrolRejectChecks) {
    if (schema.safeParse(sample).success) {
      failures.push(`${label}: strict schema unexpectedly accepted invalid payload`);
    }
    negativeCases++;
  }

  if (failures.length > 0) {
    console.error("Contract verification FAILED:\n" + failures.join("\n"));
    process.exitCode = 1;
  } else {
    console.log(`前后端契约测试通过：已严格校验 ${cases.length} 个真实后端 JSON 响应、${staticCases.length} 个单站/中控样例契约及 ${negativeCases} 个反向拒绝用例。`);
  }
} finally {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask original contract failures.
  }
}
