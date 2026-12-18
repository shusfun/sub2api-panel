import {DEFAULT_BASE_URL, VIEWPORTS} from "../core/browser-pool.mjs";
import {humanClick, pressEscapeAndCheckFocus} from "../core/human.mjs";
import {assertPageInvariants, findVisibleCurrencyViolations} from "../core/invariants.mjs";
import {assert, captureApiResponse, gotoRoute, scanJsonLeaks, visitAndAssert} from "./_helpers.mjs";

const USER_PATROL_LEAK_RULES = {
  forbiddenKeys: [
    "routed_account_name",
    "routed_account_id",
    "account_breakdown",
    "base_url",
    "endpoint",
    "upstream_url",
    "api_key",
    "probe_key",
  ],
};

/**
 * Run the standard user role E2E lane.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runUserLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;

  await pool.withRoleContext(
    "user",
    async handle => {
      const {page, state} = handle;

      // 1. /keys: pure table without card-wall switcher, row edit drawer, Esc focus restore on Create Key dialog
      await gotoRoute(page, baseUrl, "/keys", {waitForSelector: 'table[aria-label="API Key"]'});
      const keysTable = page.locator('table[aria-label="API Key"]');
      await keysTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 15_000});

      const cardSwitcherCount = await page
        .locator('button:has-text("卡片视图"), button:has-text("卡片墙"), [aria-label*="视图切换"], .view-toggle, .key-cards')
        .count();
      assert(cardSwitcherCount === 0, `Expected pure table on /keys without card-wall switcher, found ${cardSwitcherCount}`);

      const firstRowEditBtn = keysTable.locator("tbody tr").first().getByRole("button", {name: "编辑"});
      await firstRowEditBtn.waitFor({state: "visible", timeout: 10_000});
      await humanClick(firstRowEditBtn);

      const inspector = page.locator("aside.swift-inspector, [role='dialog'].swift-sheet").first();
      await inspector.waitFor({state: "visible", timeout: 10_000});
      const closeInspectorBtn = inspector.getByRole("button", {name: "关闭检查器"});
      await humanClick(closeInspectorBtn);
      await inspector.waitFor({state: "hidden", timeout: 10_000});

      const createKeyBtn = page.getByRole("button", {name: /新建 API Key/});
      await humanClick(createKeyBtn);
      const createDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新建 API Key"}).first();
      await createDialog.waitFor({state: "visible", timeout: 10_000});
      await pressEscapeAndCheckFocus(page, createKeyBtn, {overlayLocator: createDialog});

      await assertPageInvariants(page, state, {pathname: "/keys"});

      // 2. /usage: time window switching + 0 US$
      await gotoRoute(page, baseUrl, "/usage", {waitForSelector: '[aria-label="日期范围"]'});
      const todayPill = page.locator('[aria-label="日期范围"]').getByRole("button", {name: "今天"});
      await humanClick(todayPill);
      const range30dPill = page.locator('[aria-label="日期范围"]').getByRole("button", {name: "30 天"});
      await humanClick(range30dPill);
      await findVisibleCurrencyViolations(page);
      await assertPageInvariants(page, state, {pathname: "/usage"});

      // 3. /channels/status: zero admin buttons and zero upstream attribution leak
      const userPatrolCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/patrol") && !res.url().includes("/runs/"),
        () => gotoRoute(page, baseUrl, "/channels/status", {waitForSelector: ".patrol-section-surface"}),
        {method: "GET"},
      );
      assert(userPatrolCapture.status === 200, `Expected /api/patrol HTTP 200, got ${userPatrolCapture.status}`);
      const patrolLeaks = scanJsonLeaks(userPatrolCapture.json, USER_PATROL_LEAK_RULES);
      assert(patrolLeaks.length === 0, `Non-admin /api/patrol leaked upstream attribution: ${patrolLeaks.join("; ")}`);

      for (const forbiddenBtn of ["新增巡检计划", "探针模板", "测一次", "编辑计划", "计划管理"]) {
        const cnt = await page.getByRole("button", {name: forbiddenBtn}).count();
        assert(cnt === 0, `Normal user should not see admin button "${forbiddenBtn}" on /channels/status`);
      }
      assert(
        (await page.getByText("分上游站点降智统计").count()) === 0,
        "Normal user should not see upstream breakdown strip on /channels/status",
      );
      assert(
        (await page.locator("th", {hasText: "命中上游站点"}).count()) === 0,
        "Normal user should not see routed upstream column on /channels/status",
      );
      await assertPageInvariants(page, state, {pathname: "/channels/status"});

      // 4. Personal workspace routes (0 404 & invariants)
      await visitAndAssert(page, state, baseUrl, "/batch-image", {waitForSelector: "main.main-content"});
      await visitAndAssert(page, state, baseUrl, "/purchase", {waitForSelector: "main.main-content"});
      await visitAndAssert(page, state, baseUrl, "/announcements", {waitForSelector: "main.main-content"});
      await visitAndAssert(page, state, baseUrl, "/affiliate", {waitForSelector: "main.main-content"});
      await visitAndAssert(page, state, baseUrl, "/mcp", {waitForSelector: "main.main-content"});

      const notFoundErrors = state.httpErrors.filter(e => e.status === 404);
      assert(notFoundErrors.length === 0, `Unexpected 404 responses on user pages: ${JSON.stringify(notFoundErrors)}`);

      // 5. /settings: clean state with 0 visible SaveBar
      await visitAndAssert(page, state, baseUrl, "/settings", {
        waitForSelector: 'nav[aria-label="账户设置"]',
        expectCleanForm: true,
      });

      // 6. Unauthorized direct visits to admin routes
      for (const adminPath of ["/admin/ops", "/admin/accounts", "/admin/settings"]) {
        const beforeHttpCount = state.httpErrors.length;
        await gotoRoute(page, baseUrl, adminPath, {waitForSelector: "text=无权访问该页面"});

        const title = await page.title();
        assert(title.includes("无权访问"), `Expected document.title to contain "无权访问" on ${adminPath}, got "${title}"`);

        const forbiddenHeading = page.getByText("无权访问该页面");
        await forbiddenHeading.waitFor({state: "visible", timeout: 10_000});

        const adminRailCount = await page.locator("#panel-nav, aside.rail").count();
        assert(adminRailCount === 0, `Expected no admin sidebar on unauthorized ${adminPath}, found ${adminRailCount}`);

        const new403s = state.httpErrors.slice(beforeHttpCount).filter(e => e.status === 403);
        assert(new403s.length === 0, `Expected zero background 403 requests on ${adminPath}, got: ${JSON.stringify(new403s)}`);

        await assertPageInvariants(page, state, {pathname: adminPath});
      }
    },
    {
      viewport: VIEWPORTS.desktop,
      login: true,
      label: "user-lane",
    },
  );
}
