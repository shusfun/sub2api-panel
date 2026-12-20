import {DEFAULT_BASE_URL, VIEWPORTS, loginViaUI} from "../core/browser-pool.mjs";
import {humanClick, humanFill} from "../core/human.mjs";
import {
  assertPageInvariants,
  checkCleanSaveBar,
  checkHorizontalOverflow,
} from "../core/invariants.mjs";
import {
  assert,
  captureApiResponse,
  checkNoTextOverlap,
  gotoRoute,
  humanSelect,
  scanJsonLeaks,
  scrollDialogAndAssert,
  submitStepUpTotp,
  waitForPageReady,
} from "./_helpers.mjs";
import {
  configureUserGrantViaUI,
  resolveUserIdByEmail,
  revokeUserGrantViaUI,
} from "./role-subadmin.mjs";

const MOBILE_VIEWPORT = Object.freeze({width: 375, height: 812});

const ADMIN_ROUTES_FOR_CROSS_ROLE = Object.freeze([
  "/admin/users",
  "/admin/subscriptions",
  "/admin/risk-control",
  "/admin/audit-logs",
  "/admin/announcements",
  "/admin/plugins",
  "/admin/backups",
  "/admin/settings",
]);

const FORBIDDEN_USER_KEY_FIELDS = Object.freeze(["key", "raw_key", "plaintext", "secret", "api_key"]);
const RAW_SECRET_PATTERNS = Object.freeze([/\bsk-[A-Za-z0-9_-]{12,}\b/]);

/**
 * Verify a route at 375px mobile width has no horizontal overflow, then restore desktop viewport.
 * @param {import("playwright-core").Page} page
 * @param {string} label
 */
async function checkMobileNoOverflow(page, label) {
  await page.setViewportSize(MOBILE_VIEWPORT);
  await waitForPageReady(page);
  try {
    await checkHorizontalOverflow(page);
  } catch (err) {
    throw new Error(`[375px ${label}] ${err?.message || err}`);
  } finally {
    await page.setViewportSize(VIEWPORTS.desktop);
    await waitForPageReady(page);
  }
}

/**
 * Open the Cmd+K quick-jump palette, search keyword, press Enter, and assert target pathname.
 * @param {import("playwright-core").Page} page
 * @param {string} keyword
 * @param {string} expectedPathname
 */
async function jumpViaCommandPalette(page, keyword, expectedPathname) {
  await page.keyboard.press("Control+k");
  const palette = page.locator('.swift-palette[aria-label="快速跳转"]').first();
  await palette.waitFor({state: "visible", timeout: 10_000});
  const input = palette.locator('input[aria-label="搜索命令或实体"]').first();
  await humanFill(input, keyword, {blur: false});
  await palette.locator("button, [role='option'], .swift-palette-item").first().waitFor({state: "visible", timeout: 10_000});
  await page.keyboard.press("Enter");
  await palette.waitFor({state: "hidden", timeout: 10_000});
  await page.waitForURL(url => new URL(url.toString()).pathname === expectedPathname, {timeout: 10_000});
  await waitForPageReady(page);
}

/**
 * Run Domain 4 (Users, Subscriptions, Risk Control, Audit Logs, Announcements, Plugins, Backups, Settings, Cross-Role) E2E lane.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string, seed?: number | string }} [options]
 */
export async function runDomain4GovernanceCrossLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;
  const adminHandle = await pool.createRoleContext("admin", {viewport: VIEWPORTS.desktop});
  let failed = false;

  try {
    const {page, state} = adminHandle;
    await loginViaUI(page, {role: "admin", baseUrl});

    // =========================================================================
    // 1. /admin/users + /admin/users/:id (masking redline + grant lifecycle)
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/users", {waitForSelector: 'table[aria-label="用户列表"] tbody tr'});
    const usersTable = page.locator('table[aria-label="用户列表"]');
    await checkNoTextOverlap(page, 'table[aria-label="用户列表"]');
    await assertPageInvariants(page, state, {pathname: "/admin/users"});

    // Filter by role select (admin) and clear chip
    const roleFilterTrigger = page.locator('[aria-label="按角色筛选"]').first();
    await humanSelect(roleFilterTrigger, /管理员/);
    await page.waitForURL(/[?&]role=admin/, {timeout: 10_000});
    await waitForPageReady(page);
    await humanClick(page.locator('[aria-label="当前筛选条件"] button.obs-chip-remove').first());
    await waitForPageReady(page);

    // Open Create User dialog -> scroll containment check -> close
    await humanClick(page.getByRole("button", {name: /创建用户/}).first());
    const createUserDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "创建新用户"}).first();
    await createUserDialog.waitFor({state: "visible", timeout: 10_000});
    await scrollDialogAndAssert(page, createUserDialog, {scrollTop: 220});
    await assertPageInvariants(page, state, {pathname: "/admin/users"});
    await humanClick(createUserDialog.getByRole("button", {name: "取消"}));
    await createUserDialog.waitFor({state: "hidden", timeout: 10_000});

    await checkMobileNoOverflow(page, "/admin/users");

    // Enter user@example.test detail & verify API Key masking redline
    const normalUserId = await resolveUserIdByEmail(page, baseUrl, "user@example.test");
    await page.locator('[role="tablist"][aria-label="用户详情分页"]').waitFor({state: "visible", timeout: 10_000});
    await checkCleanSaveBar(page);

    const adminKeysCapture = await captureApiResponse(
      page,
      res => res.url().includes(`/api/admin/users/${normalUserId}/keys`),
      () => humanClick(page.getByRole("tab", {name: "API Key 代管"})),
      {method: "GET"},
    );
    assert(adminKeysCapture.status === 200, `Expected admin user keys 200, got ${adminKeysCapture.status}`);
    const keyLeaks = scanJsonLeaks(adminKeysCapture.json, {
      forbiddenKeys: FORBIDDEN_USER_KEY_FIELDS,
      forbiddenValuePatterns: RAW_SECRET_PATTERNS,
    });
    assert(keyLeaks.length === 0, `Admin managed API key response leaked plaintext/secret: ${keyLeaks.join("; ")}`);
    const userKeysTable = page.locator('table[aria-label="用户名下 API Key"]');
    await userKeysTable.waitFor({state: "visible", timeout: 10_000});
    const keysDomText = await userKeysTable.innerText();
    assert(!/\bsk-[A-Za-z0-9_-]{12,}\b/.test(keysDomText), `Admin user keys DOM leaked plaintext key: ${keysDomText.slice(0, 120)}`);
    await assertPageInvariants(page, state, {pathname: `/admin/users/${normalUserId}`, expectCleanForm: true});

    // Check balance & extras tabs cleanly (SaveBar must stay hidden when clean)
    await humanClick(page.getByRole("tab", {name: "余额与流水"}));
    await page.locator('table[aria-label="余额流水"]').waitFor({state: "visible", timeout: 10_000});
    await assertPageInvariants(page, state, {pathname: `/admin/users/${normalUserId}`, expectCleanForm: true});

    await humanClick(page.getByRole("tab", {name: "属性与发码授权"}));
    await waitForPageReady(page);
    await checkCleanSaveBar(page);

    // Subadmin grant configure & revoke lifecycle
    const subadminId = await resolveUserIdByEmail(page, baseUrl, "other@example.test");
    await configureUserGrantViaUI(page, baseUrl, subadminId, {
      invites: 1,
      budgetUsd: "15",
      amountsUsd: ["5"],
    });
    await revokeUserGrantViaUI(page, baseUrl, subadminId);

    // =========================================================================
    // 2. /admin/subscriptions
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/subscriptions", {waitForSelector: 'table[aria-label="订阅总表"]'});
    const subsTable = page.locator('table[aria-label="订阅总表"]');
    await subsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
    const subsBodyText = await subsTable.locator("tbody").innerText();
    assert(!/分组 #\d+/.test(subsBodyText), `Expected real group names on /admin/subscriptions, got: ${subsBodyText}`);
    await checkNoTextOverlap(page, 'table[aria-label="订阅总表"]');

    // QuickPills status filter
    await humanClick(page.locator('[aria-label="订阅状态"]').getByRole("button", {name: "有效"}));
    await waitForPageReady(page);
    await humanClick(page.locator('[aria-label="订阅状态"]').getByRole("button", {name: "全部"}));
    await waitForPageReady(page);

    // Open assign subscription dialog -> verify scroll containment & close
    await humanClick(page.getByRole("button", {name: /分配订阅/}).first());
    const assignDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "分配订阅"}).first();
    await assignDialog.waitFor({state: "visible", timeout: 10_000});
    await scrollDialogAndAssert(page, assignDialog, {scrollTop: 180});
    await humanClick(assignDialog.getByRole("button", {name: "取消"}));
    await assignDialog.waitFor({state: "hidden", timeout: 10_000});

    await assertPageInvariants(page, state, {pathname: "/admin/subscriptions"});
    await checkMobileNoOverflow(page, "/admin/subscriptions");

    // =========================================================================
    // 3. /admin/risk-control (SaveBar, API Key test, prompt audit & critical filter)
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/risk-control", {waitForSelector: '[aria-label="风控视图"]'});
    await checkCleanSaveBar(page);
    await assertPageInvariants(page, state, {pathname: "/admin/risk-control", expectCleanForm: true});

    // Test API keys endpoint (masked response check)
    const testKeyBtn = page.getByRole("button", {name: "测试密钥"});
    if (await testKeyBtn.isVisible().catch(() => false)) {
      const testCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/admin/risk-control/api-keys/test"),
        () => humanClick(testKeyBtn),
        {method: "POST"},
      );
      assert(testCapture.status === 200, `Expected risk API key test 200, got ${testCapture.status}`);
      const testLeaks = scanJsonLeaks(testCapture.json, {forbiddenValuePatterns: RAW_SECRET_PATTERNS});
      assert(testLeaks.length === 0, `Risk key test response leaked secret: ${testLeaks.join("; ")}`);
    }

    // Verify SaveBar appears on toggle and hides on reset
    const riskEnableSwitch = page.getByRole("switch", {name: "启用内容风控"});
    if (await riskEnableSwitch.isVisible().catch(() => false)) {
      await humanClick(riskEnableSwitch);
      await page.locator(".weir-savebar").first().waitFor({state: "visible", timeout: 5_000});
      const resetRiskBtn = page.locator(".weir-savebar").getByRole("button", {name: "撤销改动"});
      await humanClick(resetRiskBtn);
      await checkCleanSaveBar(page);
    }

    // Open single hash deletion dialog -> cancel cleanly
    await humanClick(page.getByRole("button", {name: "删除哈希"}));
    const hashDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "删除单个已标记哈希"}).first();
    await hashDialog.waitFor({state: "visible", timeout: 10_000});
    await humanClick(hashDialog.getByRole("button", {name: "取消"}));
    await hashDialog.waitFor({state: "hidden", timeout: 10_000});

    // Switch to Prompt Audit tab & check URL persistence + critical risk filter option
    await humanClick(page.locator('[aria-label="风控视图"]').getByRole("button", {name: "提示词审计"}));
    await page.locator('table[aria-label="提示词审计事件"]').waitFor({state: "visible", timeout: 10_000});
    await checkCleanSaveBar(page);
    const riskFilterSelect = page.locator('[aria-label="按风险筛选"]').first();
    await humanSelect(riskFilterSelect, /严重/);
    await waitForPageReady(page);
    await humanSelect(riskFilterSelect, /全部风险/);
    await waitForPageReady(page);
    await assertPageInvariants(page, state, {pathname: "/admin/risk-control", expectCleanForm: true});
    await humanClick(page.locator('[aria-label="风控视图"]').getByRole("button", {name: "内容风控"}));
    await waitForPageReady(page);
    await checkMobileNoOverflow(page, "/admin/risk-control");

    // =========================================================================
    // 4. /admin/audit-logs (toggle readonly filter + detail drawer)
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/audit-logs", {waitForSelector: 'table[aria-label="操作审计"]'});
    const excludeReadonlySwitch = page.getByRole("switch", {name: "隐藏高频只读查询"});
    await excludeReadonlySwitch.waitFor({state: "visible", timeout: 10_000});
    const auditCapture = await captureApiResponse(
      page,
      res => res.url().includes("/api/admin/audit-logs") && res.url().includes("exclude_readonly=false"),
      () => humanClick(excludeReadonlySwitch),
      {method: "GET"},
    );
    assert(auditCapture.status === 200, `Expected audit-logs exclude_readonly=false 200, got ${auditCapture.status}`);
    await humanClick(excludeReadonlySwitch);
    await waitForPageReady(page);

    const methodSelect = page.locator('[aria-label="请求方法"]').first();
    await humanSelect(methodSelect, /^GET$/);
    await waitForPageReady(page);
    await humanSelect(methodSelect, /全部方法/);
    await waitForPageReady(page);

    const auditTable = page.locator('table[aria-label="操作审计"]');
    if ((await auditTable.locator("tbody tr").count()) > 0) {
      await humanClick(auditTable.locator("tbody tr").first().getByRole("button", {name: "查看"}));
      const auditDrawer = page.locator('.overlay[role="dialog"]').filter({hasText: "审计详情"}).first();
      await auditDrawer.waitFor({state: "visible", timeout: 10_000});
      await auditDrawer.getByText("来源 IP").waitFor({state: "visible", timeout: 10_000});
      await humanClick(auditDrawer.getByRole("button", {name: /关闭/}).first());
      await auditDrawer.waitFor({state: "hidden", timeout: 10_000});
    }
    await assertPageInvariants(page, state, {pathname: "/admin/audit-logs"});
    await checkMobileNoOverflow(page, "/admin/audit-logs");

    // =========================================================================
    // 5. /admin/announcements (Inspector + create/edit/delete lifecycle)
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/announcements", {waitForSelector: 'table[aria-label="公告管理"]'});
    const noticeTable = page.locator('table[aria-label="公告管理"]');
    await noticeTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
    await humanClick(noticeTable.locator("tbody tr").first().locator("td").first());
    const noticeInspector = page.locator("aside.swift-inspector, [role='dialog'].swift-sheet").first();
    await noticeInspector.waitFor({state: "visible", timeout: 10_000});
    await noticeInspector.getByText("投放概况").waitFor({state: "visible", timeout: 10_000});
    await humanClick(noticeInspector.getByRole("button", {name: "关闭检查器"}));
    await noticeInspector.waitFor({state: "hidden", timeout: 10_000});

    // Create -> verify -> delete announcement
    const testNoticeTitle = `E2E治理验收-${Date.now()}`;
    await humanClick(page.getByRole("button", {name: "新建公告"}));
    const noticeDrawer = page.locator('.overlay[role="dialog"]').filter({hasText: "新建公告"}).first();
    await noticeDrawer.waitFor({state: "visible", timeout: 10_000});
    await humanFill(noticeDrawer.locator('input[name="title"]'), testNoticeTitle);
    await humanFill(noticeDrawer.locator('textarea[name="content"]'), "Domain 4 E2E automated verification announcement.");
    await captureApiResponse(
      page,
      res => res.url().includes("/api/admin/announcements") && res.request().method() === "POST",
      () => humanClick(noticeDrawer.getByRole("button", {name: "保存公告"})),
      {method: "POST"},
    );
    await noticeDrawer.waitFor({state: "hidden", timeout: 10_000});
    await waitForPageReady(page);

    const createdRow = noticeTable.locator("tbody tr", {hasText: testNoticeTitle}).first();
    await createdRow.waitFor({state: "visible", timeout: 10_000});
    await humanClick(createdRow.getByRole("button", {name: `删除 ${testNoticeTitle}`}));
    const delNoticeConfirm = page.locator('.overlay[role="alertdialog"], .overlay[role="dialog"]').filter({hasText: "删除公告"}).first();
    await delNoticeConfirm.waitFor({state: "visible", timeout: 10_000});
    await captureApiResponse(
      page,
      res => res.url().includes("/api/admin/announcements/") && res.request().method() === "DELETE",
      () => humanClick(delNoticeConfirm.getByRole("button", {name: "删除公告"})),
      {method: "DELETE"},
    );
    await delNoticeConfirm.waitFor({state: "hidden", timeout: 10_000});
    await assertPageInvariants(page, state, {pathname: "/admin/announcements"});
    await checkMobileNoOverflow(page, "/admin/announcements");

    // =========================================================================
    // 6. /admin/plugins (overview, local mount modal, config drawer)
    // =========================================================================
    const pluginsCapture = await captureApiResponse(
      page,
      res => res.url().endsWith("/api/admin/plugins") || res.url().includes("/api/admin/plugins?"),
      () => gotoRoute(page, baseUrl, "/admin/plugins", {waitForSelector: "main.main-content"}),
      {method: "GET"},
    );
    assert(pluginsCapture.status === 200, `Expected GET /api/admin/plugins 200, got ${pluginsCapture.status}`);
    await page.getByText("外部扩展插件").waitFor({state: "visible", timeout: 10_000});
    await page.getByText("编译期内置模块").waitFor({state: "visible", timeout: 10_000});

    await humanClick(page.getByRole("button", {name: /挂载本地目录/}));
    const mountDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "挂载受控本地插件目录"}).first();
    await mountDialog.waitFor({state: "visible", timeout: 10_000});
    await humanClick(mountDialog.getByRole("button", {name: "取消"}));
    await mountDialog.waitFor({state: "hidden", timeout: 10_000});

    const extCfgBtn = page.locator('table[aria-label="外部扩展插件"] button', {hasText: "配置"}).first();
    if (await extCfgBtn.isVisible().catch(() => false)) {
      await humanClick(extCfgBtn);
      const extDrawer = page.locator('.overlay[role="dialog"]').filter({hasText: "配置 "}).first();
      await extDrawer.waitFor({state: "visible", timeout: 10_000});
      await humanClick(extDrawer.getByRole("button", {name: "取消"}));
      await extDrawer.waitFor({state: "hidden", timeout: 10_000});
    }

    const builtinCfgBtn = page.locator('table[aria-label="内置模块"] button', {hasText: "参数"}).first();
    if (await builtinCfgBtn.isVisible().catch(() => false)) {
      await humanClick(builtinCfgBtn);
      const builtinDrawer = page.locator('.overlay[role="dialog"]').filter({hasText: "参数 · "}).first();
      await builtinDrawer.waitFor({state: "visible", timeout: 10_000});
      await humanClick(builtinDrawer.getByRole("button", {name: "取消"}));
      await builtinDrawer.waitFor({state: "hidden", timeout: 10_000});
    }
    await assertPageInvariants(page, state, {pathname: "/admin/plugins"});
    await checkMobileNoOverflow(page, "/admin/plugins");

    // =========================================================================
    // 7. /admin/backups (tabs, create modal 0-day hint, S3 SaveBar dirty/reset)
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/backups", {waitForSelector: '[role="tablist"][aria-label="备份与存储分页"]'});
    await humanClick(page.getByRole("button", {name: "创建备份"}));
    const createBackupDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "创建数据库备份"}).first();
    await createBackupDialog.waitFor({state: "visible", timeout: 10_000});
    await createBackupDialog.getByText(/填 0 表示永久保留/).waitFor({state: "visible", timeout: 10_000});
    await humanClick(createBackupDialog.getByRole("button", {name: "取消"}));
    await createBackupDialog.waitFor({state: "hidden", timeout: 10_000});

    await humanClick(page.getByRole("tab", {name: "备份存储"}));
    await page.waitForURL(/[?&]tab=s3/, {timeout: 10_000});
    await checkCleanSaveBar(page);
    const bucketInput = page.locator('input[name="bucket"]').first();
    await bucketInput.waitFor({state: "visible", timeout: 10_000});
    const origBucket = await bucketInput.inputValue();
    await humanFill(bucketInput, origBucket + "-probe");
    await page.locator(".weir-savebar").first().waitFor({state: "visible", timeout: 5_000});
    await humanClick(page.locator(".weir-savebar").getByRole("button", {name: "撤销改动"}));
    await checkCleanSaveBar(page);

    await humanClick(page.getByRole("tab", {name: "定时计划"}));
    await page.waitForURL(/[?&]tab=schedule/, {timeout: 10_000});
    await checkCleanSaveBar(page);
    await assertPageInvariants(page, state, {pathname: "/admin/backups", expectCleanForm: true});
    await checkMobileNoOverflow(page, "/admin/backups");

    // =========================================================================
    // 8. /admin/settings (nav filter, dirty leave confirm, ledger, access keys, update status)
    // =========================================================================
    await gotoRoute(page, baseUrl, "/admin/settings", {waitForSelector: 'nav[aria-label="站点设置"]'});
    await checkCleanSaveBar(page);

    const navSearch = page.locator('input[aria-label="筛选设置分区"]');
    if (await navSearch.isVisible().catch(() => false)) {
      await humanFill(navSearch, "账本");
      await page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "上游账本"}).waitFor({state: "visible", timeout: 5_000});
      await humanFill(navSearch, "", {verifyValue: true});
    }

    // Ledger section dirty-leave confirmation
    await humanClick(page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "上游账本"}).first());
    const profitSwitch = page.getByRole("switch", {name: "显示毛利"});
    await profitSwitch.waitFor({state: "visible", timeout: 10_000});
    await checkCleanSaveBar(page);
    await humanClick(profitSwitch);
    await page.locator(".weir-savebar").first().waitFor({state: "visible", timeout: 5_000});

    // Attempt to leave dirty section -> confirm dialog appears -> cancel keeps edits -> confirm discards
    await humanClick(page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "连接"}).first());
    const leaveDialog = page.locator('.overlay[role="alertdialog"], .overlay[role="dialog"]').filter({hasText: "放弃未保存的改动"}).first();
    await leaveDialog.waitFor({state: "visible", timeout: 10_000});
    await humanClick(leaveDialog.getByRole("button", {name: "取消"}));
    await leaveDialog.waitFor({state: "hidden", timeout: 10_000});
    await page.locator(".weir-savebar").first().waitFor({state: "visible", timeout: 5_000});

    await humanClick(page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "连接"}).first());
    await leaveDialog.waitFor({state: "visible", timeout: 10_000});
    await humanClick(leaveDialog.getByRole("button", {name: "放弃改动"}));
    await leaveDialog.waitFor({state: "hidden", timeout: 10_000});
    await page.getByText("面板版本").waitFor({state: "visible", timeout: 10_000});
    await checkCleanSaveBar(page);

    // Access keys section: verify list has zero plaintext leaks & create modal works cleanly
    const accessKeysNav = page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "访问密钥"}).first();
    if (await accessKeysNav.isVisible().catch(() => false)) {
      const akCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/admin/settings-tools/access-keys"),
        () => humanClick(accessKeysNav),
        {method: "GET"},
      );
      assert(akCapture.status === 200, `Expected access-keys GET 200, got ${akCapture.status}`);
      const akLeaks = scanJsonLeaks(akCapture.json, {
        forbiddenKeys: ["key", "secret", "raw_key", "plaintext"],
        forbiddenValuePatterns: RAW_SECRET_PATTERNS,
      });
      assert(akLeaks.length === 0, `Access keys GET leaked plaintext key: ${akLeaks.join("; ")}`);

      await humanClick(page.getByRole("button", {name: "创建访问密钥"}));
      const akEditor = page.locator('.overlay[role="dialog"]').filter({hasText: "创建管理访问密钥"}).first();
      await akEditor.waitFor({state: "visible", timeout: 10_000});
      await humanFill(akEditor.locator('input[name="name"]'), `e2e-ak-${Date.now()}`);
      await humanClick(akEditor.getByRole("switch", {name: "授予全部管理权限"}));
      await humanClick(akEditor.getByRole("button", {name: "继续验证"}));
      await akEditor.waitFor({state: "hidden", timeout: 10_000});

      const createAkCapture = await captureApiResponse(
        page,
        res => res.url().endsWith("/api/admin/settings-tools/access-keys") && res.request().method() === "POST",
        () => submitStepUpTotp(page, "123456", /验证并保存/),
        {method: "POST"},
      );
      assert(createAkCapture.status === 200, `Expected POST access-keys 200, got ${createAkCapture.status}`);
      const createdAkPlain = createAkCapture.json?.key;
      const createdAkId = createAkCapture.json?.item?.id;
      assert(typeof createdAkPlain === "string" && createdAkPlain.length >= 12, "Expected one-time plaintext access key on create");

      const revealDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "复制新的管理访问密钥"}).first();
      await revealDialog.waitFor({state: "visible", timeout: 10_000});
      await humanClick(revealDialog.getByRole("button", {name: /已保存|关闭|完成/}).first());
      await revealDialog.waitFor({state: "hidden", timeout: 10_000});

      // Verify reloaded list masks the key and never exposes plaintext again
      const akReload = await captureApiResponse(
        page,
        res => res.url().endsWith("/api/admin/settings-tools/access-keys") && res.request().method() === "GET",
        () => humanClick(page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "连接"}).first()).then(() =>
          humanClick(accessKeysNav),
        ),
        {method: "GET"},
      );
      assert(!JSON.stringify(akReload.json).includes(createdAkPlain), "Access keys list MUST NOT expose plaintext key after creation");
      assert(!(await page.locator("section.settings-body").innerText()).includes(createdAkPlain), "Settings DOM MUST NOT retain plaintext key after reveal closes");

      // Clean up created access key (revoke + delete record) if fixture returned an id
      if (createdAkId) {
        const cleanRes = await page.request.delete(`${baseUrl}/api/admin/settings-tools/access-keys/${encodeURIComponent(createdAkId)}`, {
          data: {totp: "123456"},
        }).catch(() => null);
        if (cleanRes && cleanRes.ok()) {
          await page.request.delete(`${baseUrl}/api/admin/settings-tools/access-keys/${encodeURIComponent(createdAkId)}/record`, {
            data: {totp: "123456"},
          }).catch(() => {});
        }
      }
    }

    await assertPageInvariants(page, state, {pathname: "/admin/settings", expectCleanForm: true});
    await checkMobileNoOverflow(page, "/admin/settings");

    // =========================================================================
    // 9. Cmd+K quick-jump across Domain 4 routes
    // =========================================================================
    await jumpViaCommandPalette(page, "风控", "/admin/risk-control");
    await jumpViaCommandPalette(page, "备份", "/admin/backups");
    await jumpViaCommandPalette(page, "站点设置", "/admin/settings");
  } catch (err) {
    failed = true;
    throw err;
  } finally {
    await adminHandle.close({failed, label: "domain4-admin"});
  }

  // ===========================================================================
  // 10. Cross-Role Matrix: standard user rejected on all 8 /admin/* routes
  // ===========================================================================
  const userHandle = await pool.createRoleContext("user", {viewport: VIEWPORTS.desktop});
  let userFailed = false;
  try {
    const {page, state} = userHandle;
    await loginViaUI(page, {role: "user", baseUrl});

    state.addAllowedErrors({status: 403, urlPattern: "/api/admin/"});
    for (const route of ADMIN_ROUTES_FOR_CROSS_ROLE) {
      await gotoRoute(page, baseUrl, route, {waitForSelector: "main, #root"});
      const currentPath = new URL(page.url()).pathname;
      const bodyText = await page.locator("body").innerText();
      const blocked =
        currentPath !== route ||
        /无权|权限不足|禁止访问|未找到|不可访问|403/.test(bodyText);
      assert(blocked, `Standard user should NOT access admin route ${route} (landed at ${currentPath})`);
      await assertPageInvariants(page, state, {pathname: currentPath});
    }

    // Direct API probe must return 403 for standard user
    const apiProbes = [
      "/api/admin/users",
      "/api/admin/subscriptions",
      "/api/admin/risk-control/config",
      "/api/admin/audit-logs",
      "/api/admin/announcements",
      "/api/admin/plugins",
      "/api/admin/backups",
      "/api/admin/settings",
    ];
    for (const ep of apiProbes) {
      const res = await page.request.get(`${baseUrl}${ep}`);
      assert(res.status() === 403, `Expected standard user GET ${ep} to return 403, got ${res.status()}`);
    }
  } catch (err) {
    userFailed = true;
    throw err;
  } finally {
    await userHandle.close({failed: userFailed, label: "domain4-cross-role-user"});
  }
}
