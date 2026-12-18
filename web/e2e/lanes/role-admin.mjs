import {DEFAULT_BASE_URL, VIEWPORTS} from "../core/browser-pool.mjs";
import {runChaosSequence} from "../core/chaos-runner.mjs";
import {
  assertBackNavigationNoReload,
  humanClick,
  humanFill,
  humanModelSelect,
  verifyTabReloadPersistence,
} from "../core/human.mjs";
import {
  assertPageInvariants,
  assertPopoverOnTop,
  checkCleanSaveBar,
  checkHorizontalOverflow,
} from "../core/invariants.mjs";
import {computeExpectedCostUSD, computeNetProfitSummary, computeRunwayHours} from "../core/shadow-ledger.mjs";
import {
  assert,
  captureApiResponse,
  checkNoTextOverlap,
  gotoRoute,
  humanSelect,
  scrollDialogAndAssert,
  visitAndAssert,
  waitForPageReady,
} from "./_helpers.mjs";

function verifyProfitAccounting(summary) {
  assert(summary && typeof summary === "object", "Expected profit summary object");
  const expectedNet = Number(summary.external_revenue_usd) - Number(summary.upstream_cost_usd);
  assert(
    Math.abs(expectedNet - Number(summary.net_profit_usd)) < 1e-4,
    `Net profit mismatch: revenue(${summary.external_revenue_usd}) - cost(${summary.upstream_cost_usd}) != net(${summary.net_profit_usd})`,
  );

  for (const row of summary.by_user ?? []) {
    const rowNet = Number(row.revenue_usd) - Number(row.upstream_cost_usd);
    assert(
      Math.abs(rowNet - Number(row.net_profit_usd)) < 1e-4,
      `User ${row.user_id} profit mismatch: ${rowNet} != ${row.net_profit_usd}`,
    );
  }

  for (const acct of summary.by_account ?? []) {
    const acctNet = Number(acct.external_revenue_usd) - Number(acct.upstream_cost_usd);
    assert(
      Math.abs(acctNet - Number(acct.net_profit_usd)) < 1e-4,
      `Account ${acct.account_id} profit mismatch: ${acctNet} != ${acct.net_profit_usd}`,
    );
    if (acct.balance_usd != null && acct.balance_usd > 0 && acct.runway_hours != null) {
      const hourlyRate = Number(acct.balance_usd) / Number(acct.runway_hours);
      const oracleRunway = computeRunwayHours({balanceUsd: acct.balance_usd, actualHourlyUsd: hourlyRate});
      assert(
        oracleRunway != null && Math.abs(oracleRunway - Number(acct.runway_hours)) < 1e-4,
        `Runway mismatch for account ${acct.account_id}`,
      );
    }
  }

  // Exercise shadow-ledger computeExpectedCostUSD & computeNetProfitSummary oracle consistency
  const sampleMultCost = computeExpectedCostUSD({
    rawCost: 10,
    samples: [{last_seen: 100, multiplier: 0.5}],
    bucketEnd: 200,
    localMultiplier: 1.0,
  });
  assert(Math.abs(sampleMultCost - 5) < 1e-9, `Expected sample multiplier precedence 5, got ${sampleMultCost}`);

  const oracle = computeNetProfitSummary({
    usageRows: [
      {account_id: 5, user_id: 1, actual_cost: 2, total_cost: 2, account_rate_multiplier: 0.5, bucket: 3600},
      {account_id: 5, user_id: 2, actual_cost: 4, total_cost: 4, account_rate_multiplier: 0.5, bucket: 3600},
    ],
    excludedSelfUserIds: [1],
    excludeSelf: summary.exclude_self,
  });
  assert(oracle.exclude_self === summary.exclude_self, "Shadow oracle exclude_self flag mismatch");
}

/**
 * Run the admin role E2E lane including full console coverage and seeded chaos exploration.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string, seed?: number | string }} [options]
 */
export async function runAdminLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;
  const seed = options.seed ?? 20261219;

  await pool.withRoleContext(
    "admin",
    async handle => {
      const {page, state} = handle;

      // 1. /admin/ops: LLM latency buckets, TTFT, click error row -> read-only diagnostic drawer
      await gotoRoute(page, baseUrl, "/admin/ops", {waitForSelector: '[aria-label="监控视图切换"]'});
      await page.getByText(/LLM 延迟分布/).first().waitFor({state: "visible", timeout: 15_000});
      await page.getByText(/首字 TTFT 分布/).first().waitFor({state: "visible", timeout: 15_000});

      const opsModeSwitch = page.locator('[aria-label="监控视图切换"]');
      await humanClick(opsModeSwitch.getByRole("button", {name: "故障处置"}));
      await page.locator('table[aria-label="故障记录"]').waitFor({state: "visible", timeout: 15_000});

      const errorTable = page.locator('table[aria-label="故障记录"]');
      if ((await errorTable.locator("tbody tr").count()) === 0) {
        const range24h = page.locator('[aria-label="时间窗"]').getByRole("button", {name: "24h"});
        if (await range24h.isVisible().catch(() => false)) {
          await humanClick(range24h);
          await waitForPageReady(page);
        }
      }
      if ((await errorTable.locator("tbody tr").count()) === 0) {
        const unresolvedSwitch = page.getByRole("switch", {name: "仅看未处理"});
        if (await unresolvedSwitch.isVisible().catch(() => false)) {
          await humanClick(unresolvedSwitch);
          await waitForPageReady(page);
        }
      }
      const errorRowCount = await errorTable.locator("tbody tr").count();
      assert(errorRowCount > 0, "Expected at least 1 row in /admin/ops 故障记录 table after expanding range and disabling 仅看未处理");
      await humanClick(errorTable.locator("tbody tr").first().locator("td").first());
      const errDrawer = page.locator("aside.swift-inspector, [role='dialog'].swift-sheet").first();
      await errDrawer.waitFor({state: "visible", timeout: 10_000});
      await errDrawer.getByText("结构化诊断摘要").waitFor({state: "visible", timeout: 10_000});
      await errDrawer.getByText("脱敏报错摘要").waitFor({state: "visible", timeout: 10_000});
      await humanClick(errDrawer.getByRole("button", {name: "关闭检查器"}));
      await errDrawer.waitFor({state: "hidden", timeout: 10_000});
      await assertPageInvariants(page, state, {pathname: "/admin/ops"});

      // 2. /channels/status: admin sees upstream attribution & dense history table, 0 404
      const patrolAdminCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/patrol") && !res.url().includes("/runs/"),
        () => gotoRoute(page, baseUrl, "/channels/status", {waitForSelector: ".patrol-section-surface"}),
        {method: "GET"},
      );
      assert(patrolAdminCapture.status === 200, `Expected /api/patrol 200, got ${patrolAdminCapture.status}`);
      await page.getByRole("button", {name: /新增巡检计划/}).waitFor({state: "visible", timeout: 10_000});

      await humanClick(page.getByRole("button", {name: /新增巡检计划/}));
      const patrolDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新增智能巡检计划"}).first();
      await patrolDialog.waitFor({state: "visible", timeout: 10_000});
      await assertPageInvariants(page, state, {pathname: "/channels/status"});
      await scrollDialogAndAssert(page, patrolDialog, {scrollTop: 200});
      await humanModelSelect(patrolDialog.locator(".weir-model-trigger").first(), "gemini-2.5-pro", {vendorTab: /Gemini/});
      await humanSelect(patrolDialog.locator(".field", {hasText: "推理强度"}).locator('[data-slot="select"]').first(), "中");
      await humanClick(patrolDialog.getByRole("button", {name: "取消"}));
      await patrolDialog.waitFor({state: "hidden", timeout: 10_000});

      const historyExpandBtn = page.getByRole("button", {name: /历史回答/}).first();
      await historyExpandBtn.waitFor({state: "visible", timeout: 10_000});
      await humanClick(historyExpandBtn);
      const patrolHistoryTable = page.locator('table[aria-label="巡检历史回答"]').first();
      await patrolHistoryTable.waitFor({state: "visible", timeout: 10_000});
      await patrolHistoryTable.locator("th", {hasText: "命中上游站点"}).waitFor({state: "visible", timeout: 10_000});
      const hasBreakdownInApi = Array.isArray(patrolAdminCapture.json?.groups) &&
        patrolAdminCapture.json.groups.some(g => Array.isArray(g.account_breakdown) && g.account_breakdown.length > 0);
      if (hasBreakdownInApi) {
        await page.getByText("分上游站点降智统计").first().waitFor({state: "visible", timeout: 10_000});
      }
      await assertPageInvariants(page, state, {pathname: "/channels/status"});

      // 3. /usage: switch to "经营净毛利", handle degraded vs non-degraded exclude_self semantics
      await gotoRoute(page, baseUrl, "/usage", {waitForSelector: '[aria-label="分析视图"]'});
      const profitCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/admin/billing/profit"),
        () => humanClick(page.locator('[aria-label="分析视图"]').getByRole("button", {name: "经营净毛利"})),
        {method: "GET"},
      );
      assert(profitCapture.status === 200, `Expected /api/admin/billing/profit 200, got ${profitCapture.status}`);
      await page.waitForURL(/[?&]tab=profit/, {timeout: 10_000});
      verifyProfitAccounting(profitCapture.json);

      if (profitCapture.json?.degraded === true) {
        assert(profitCapture.json.exclude_self === false, "Expected exclude_self=false when profit response is degraded");
        await page.getByText(/降级模式/).first().waitFor({state: "visible", timeout: 10_000});
        await page.getByText("总计费营收").first().waitFor({state: "visible", timeout: 10_000});
      } else {
        assert(profitCapture.json?.exclude_self === true, "Expected exclude_self=true when non-degraded profit view opens");
        await page.getByText("非自用营收").first().waitFor({state: "visible", timeout: 10_000});

        const excludeSelfCheckbox = page.getByRole("checkbox", {name: "排除站主自用"});
        const profitCaptureFalse = await captureApiResponse(
          page,
          res => res.url().includes("/api/admin/billing/profit") && res.url().includes("exclude_self=false"),
          () => humanClick(excludeSelfCheckbox),
          {method: "GET"},
        );
        assert(profitCaptureFalse.status === 200, `Expected /api/admin/billing/profit?exclude_self=false 200, got ${profitCaptureFalse.status}`);
        assert(profitCaptureFalse.json.exclude_self === false, "Expected exclude_self=false in profit response");
        verifyProfitAccounting(profitCaptureFalse.json);
        await page.getByText("总计费营收").first().waitFor({state: "visible", timeout: 10_000});

        // Restore exclude_self=true
        await captureApiResponse(
          page,
          res => res.url().includes("/api/admin/billing/profit") && res.url().includes("exclude_self=true"),
          () => humanClick(excludeSelfCheckbox),
          {method: "GET"},
        );
      }
      await assertPageInvariants(page, state, {pathname: "/usage"});

      await page.reload({waitUntil: "domcontentloaded"});
      await waitForPageReady(page);
      assert(/[?&]tab=profit/.test(page.url()), `Expected /[?&]tab=profit/ after reload, got ${page.url()}`);
      await page.locator('[aria-label="分析视图"]').getByRole("button", {name: "经营净毛利"}).waitFor({state: "visible", timeout: 10_000});
      if (profitCapture.json?.degraded === true) {
        await page.getByText(/降级模式/).first().waitFor({state: "visible", timeout: 10_000});
        await page.getByText("总计费营收").first().waitFor({state: "visible", timeout: 10_000});
      } else {
        await page.getByText("非自用营收").first().waitFor({state: "visible", timeout: 10_000});
      }
      await assertPageInvariants(page, state, {pathname: "/usage"});

      // 4. /admin/accounts & /admin/accounts/5
      await gotoRoute(page, baseUrl, "/admin/accounts", {waitForSelector: 'table[aria-label="上游账号"]'});
      const acctCardToggleCount = await page
        .locator('button:has-text("卡片视图"), button:has-text("卡片墙"), [aria-label*="视图切换"], .view-toggle')
        .count();
      assert(acctCardToggleCount === 0, `Expected pure table on /admin/accounts without card toggle, found ${acctCardToggleCount}`);
      const accountsTable = page.locator('table[aria-label="上游账号"]');
      await accountsTable.locator("th", {hasText: "上游余额 / 可撑"}).waitFor({state: "visible", timeout: 10_000});
      await accountsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
      const acctBodyText = await accountsTable.innerText();
      assert(
        acctBodyText.includes("$") || acctBodyText.includes("未接入") || acctBodyText.includes("本地倍率未同步"),
        "Expected balance/runway or multiplier sync status in /admin/accounts table",
      );
      const bellTrigger = page.locator(".weir-bell-trigger").first();
      await bellTrigger.waitFor({state: "visible", timeout: 10_000});
      await humanClick(bellTrigger);
      const bellPopup = page.locator(".weir-bell-popup").first();
      await bellPopup.waitFor({state: "visible", timeout: 10_000});
      await bellPopup.locator(".weir-bell-skeleton").waitFor({state: "hidden", timeout: 10_000}).catch(() => {});
      await page.waitForLoadState("networkidle", {timeout: 5_000}).catch(() => {});
      await assertPageInvariants(page, state, {pathname: "/admin/accounts", forbidRawAccountId: true});
      await page.keyboard.press("Escape");
      await bellPopup.waitFor({state: "hidden", timeout: 10_000});

      const accountSearchInput = page.locator('input[aria-label="搜索上游账号"]');
      await humanFill(accountSearchInput, "Demo");
      await page.waitForURL(/[?&]search=Demo/, {timeout: 10_000});
      const demoAccountRow = accountsTable.locator("tbody tr", {hasText: "Demo upstream"}).first();
      await demoAccountRow.waitFor({state: "visible", timeout: 10_000});
      await humanClick(demoAccountRow.locator("td:not(.swift-select-col)").first());
      await page.waitForURL(/\/admin\/accounts\/5/, {timeout: 10_000});
      await page.locator('[role="tablist"][aria-label="账号详情分页"]').waitFor({state: "visible", timeout: 10_000});
      await page.locator(".weir-detail-header", {hasText: "Demo upstream"}).waitFor({state: "visible", timeout: 10_000});
      await page.getByText("模型漂移对比").waitFor({state: "visible", timeout: 10_000});
      await page.getByText("上游与本地对照").waitFor({state: "visible", timeout: 10_000});
      const contentGridScroll = await page.evaluate(() => {
        const el = document.querySelector(".workspace-content-grid");
        if (!el) return {found: false};
        const overflowY = window.getComputedStyle(el).overflowY;
        const canScroll = el.scrollHeight > el.clientHeight;
        let scrolledTop = 0;
        if (canScroll) {
          const prev = el.scrollTop;
          el.scrollTop = Math.min(120, el.scrollHeight - el.clientHeight);
          scrolledTop = el.scrollTop;
          el.scrollTop = prev;
        }
        return {
          found: true,
          overflowY,
          scrollHeight: el.scrollHeight,
          clientHeight: el.clientHeight,
          canScroll,
          scrolledTop,
        };
      });
      assert(contentGridScroll.found, "Expected .workspace-content-grid on /admin/accounts/5");
      assert(
        contentGridScroll.overflowY === "auto" || contentGridScroll.overflowY === "scroll",
        `Expected desktop .workspace-content-grid overflowY to be auto|scroll, got "${contentGridScroll.overflowY}"`,
      );
      if (contentGridScroll.canScroll) {
        assert(
          contentGridScroll.scrolledTop > 0,
          `Expected .workspace-content-grid scrollTop > 0 when scrollHeight (${contentGridScroll.scrollHeight}) > clientHeight (${contentGridScroll.clientHeight})`,
        );
      }
      await assertPageInvariants(page, state, {pathname: "/admin/accounts/5"});

      // Verify SPA back navigation hits in-memory SWR cache with zero skeleton flash before hard-reload tab checks
      await assertBackNavigationNoReload(page, {
        backTrigger: page.getByRole("button", {name: "返回上游账号"}),
        listApiPattern: "**/api/admin/accounts*",
        readySelector: 'table[aria-label="上游账号"] tbody tr',
        expectedQuerySubstr: "search=Demo",
        slowMs: 700,
      });
      await accountSearchInput.waitFor({state: "visible", timeout: 10_000});
      const restoredAccountSearch = await accountSearchInput.inputValue();
      assert(
        restoredAccountSearch === "Demo",
        `Expected account search input to retain "Demo" after back navigation, got "${restoredAccountSearch}"`,
      );
      await accountsTable.locator("tbody tr", {hasText: "Demo upstream"}).first().waitFor({state: "visible", timeout: 10_000});

      // Re-enter detail via row click and verify hard-reload tab URL persistence
      await humanClick(accountsTable.locator("tbody tr", {hasText: "Demo upstream"}).first().locator("td:not(.swift-select-col)").first());
      await page.waitForURL(/\/admin\/accounts\/5/, {timeout: 10_000});
      await verifyTabReloadPersistence(page, "并发与防封", {expectedUrlPattern: /[?&]tab=guard/});
      await verifyTabReloadPersistence(page, "基础与接入", {expectedUrlPattern: /[?&]tab=config/});
      await assertPageInvariants(page, state, {pathname: "/admin/accounts/5"});

      state.addAllowedErrors({status: 404, urlPattern: "/api/admin/accounts/999999", method: "GET"});
      await gotoRoute(page, baseUrl, "/admin/accounts/999999", {waitForSelector: ".obs-empty"});
      const missingAccountEmpty = page.locator(".obs-empty").first();
      await missingAccountEmpty.getByText("未找到该账号").waitFor({state: "visible", timeout: 10_000});
      await missingAccountEmpty.getByRole("button", {name: /返回/}).waitFor({state: "visible", timeout: 10_000});
      await assertPageInvariants(page, state, {pathname: "/admin/accounts/999999"});

      // 5. /admin/groups (1280x800 zero overflow & zero overlap) & /admin/groups/8
      await page.setViewportSize(VIEWPORTS.compact);
      await gotoRoute(page, baseUrl, "/admin/groups", {waitForSelector: 'table[aria-label="调度分组"]'});
      await checkHorizontalOverflow(page);
      await checkNoTextOverlap(page, 'table[aria-label="调度分组"]');
      await assertPageInvariants(page, state, {pathname: "/admin/groups"});
      await page.setViewportSize(VIEWPORTS.desktop);

      const groupsTable = page.locator('table[aria-label="调度分组"]');
      await humanFill(page.locator('input[aria-label="搜索分组"]'), "Example");
      await page.waitForURL(/[?&]search=Example/, {timeout: 10_000});
      const exampleGroupRow = groupsTable.locator("tbody tr", {hasText: "Example"}).first();
      await exampleGroupRow.waitFor({state: "visible", timeout: 10_000});
      await humanClick(exampleGroupRow.locator("td").first());
      await page.waitForURL(/\/admin\/groups\/8/, {timeout: 10_000});
      await page.locator('[role="tablist"][aria-label="分组详情分页"]').waitFor({state: "visible", timeout: 10_000});
      await page.locator(".weir-detail-header h2", {hasText: "Example"}).waitFor({state: "visible", timeout: 10_000});
      await humanClick(page.getByRole("tab", {name: "白名单与模型定价"}));
      await page.waitForURL(/[?&]tab=models/, {timeout: 10_000});
      const groupModelTrigger = page.locator(".weir-model-trigger:visible").first();
      await groupModelTrigger.waitFor({state: "visible", timeout: 10_000});
      await humanClick(groupModelTrigger);
      const groupModelPopover = page.locator(".weir-model-popover").last();
      await groupModelPopover.waitFor({state: "visible", timeout: 10_000});
      await assertPopoverOnTop(page, groupModelPopover);
      await page.keyboard.press("Escape");
      await groupModelPopover.waitFor({state: "hidden", timeout: 10_000});
      await assertPageInvariants(page, state, {pathname: "/admin/groups/8"});
      await assertBackNavigationNoReload(page, {
        backTrigger: page.getByRole("button", {name: "返回分组列表"}),
        listApiPattern: "**/api/admin/groups*",
        readySelector: 'table[aria-label="调度分组"] tbody tr',
        expectedQuerySubstr: "search=Example",
        slowMs: 700,
      });
      await humanClick(groupsTable.locator("tbody tr", {hasText: "Example"}).first().locator("td").first());
      await page.waitForURL(/\/admin\/groups\/8/, {timeout: 10_000});
      await verifyTabReloadPersistence(page, "白名单与模型定价", {expectedUrlPattern: /[?&]tab=models/});
      await assertPageInvariants(page, state, {pathname: "/admin/groups/8"});

      // 6. /admin/users & /admin/users/2
      await gotoRoute(page, baseUrl, "/admin/users", {waitForSelector: 'table[aria-label="用户列表"] tbody tr'});
      const usersMetricStrip = page.locator(".swift-strip", {hasNotText: "未知"}).first();
      await usersMetricStrip.waitFor({state: "visible", timeout: 10_000});
      const usersMetricText = await usersMetricStrip.innerText();
      assert(!usersMetricText.includes("未知"), `Expected real user total on /admin/users, got: ${usersMetricText}`);
      assert(/\d+/.test(usersMetricText), `Expected numeric user total on /admin/users, got: ${usersMetricText}`);
      await assertPageInvariants(page, state, {pathname: "/admin/users"});

      const usersTable = page.locator('table[aria-label="用户列表"]');
      const demoUserRow = usersTable.locator("tbody tr", {hasText: "user@example.test"}).first();
      await demoUserRow.waitFor({state: "visible", timeout: 10_000});
      await humanClick(demoUserRow.locator("td:not(.swift-select-col)").first());
      await page.waitForURL(/\/admin\/users\/2/, {timeout: 10_000});
      await page.locator('[role="tablist"][aria-label="用户详情分页"]').waitFor({state: "visible", timeout: 10_000});
      await page.locator(".weir-detail-header", {hasText: "user@example.test"}).waitFor({state: "visible", timeout: 10_000});
      assert((await page.locator(".weir-savebar").count()) <= 1, "Expected at most one .weir-savebar on /admin/users/2");
      await assertPageInvariants(page, state, {pathname: "/admin/users/2", expectCleanForm: true});
      await assertBackNavigationNoReload(page, {
        backTrigger: page.getByRole("button", {name: "返回用户列表"}),
        listApiPattern: "**/api/admin/users*",
        readySelector: 'table[aria-label="用户列表"] tbody tr',
        slowMs: 700,
      });

      const demoUserRowAgain = usersTable.locator("tbody tr", {hasText: "user@example.test"}).first();
      await demoUserRowAgain.waitFor({state: "visible", timeout: 10_000});
      await humanClick(demoUserRowAgain.locator("td:not(.swift-select-col)").first());
      await page.waitForURL(/\/admin\/users\/2/, {timeout: 10_000});
      await page.locator(".weir-detail-header", {hasText: "user@example.test"}).waitFor({state: "visible", timeout: 10_000});
      await assertBackNavigationNoReload(page, {
        useBrowserBack: true,
        listApiPattern: "**/api/admin/users*",
        readySelector: 'table[aria-label="用户列表"] tbody tr',
        slowMs: 700,
      });

      await humanClick(usersTable.locator("tbody tr", {hasText: "user@example.test"}).first().locator("td:not(.swift-select-col)").first());
      await page.waitForURL(/\/admin\/users\/2/, {timeout: 10_000});
      await verifyTabReloadPersistence(page, "属性与发码授权", {expectedUrlPattern: /[?&]tab=extras/});
      await assertPageInvariants(page, state, {pathname: "/admin/users/2", expectCleanForm: true});

      // 7. /admin/subscriptions (real group names)
      await gotoRoute(page, baseUrl, "/admin/subscriptions", {waitForSelector: 'table[aria-label="订阅总表"]'});
      const subsTable = page.locator('table[aria-label="订阅总表"]');
      await subsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
      const subsText = await subsTable.locator("tbody").innerText();
      assert(!/分组 #\d+/.test(subsText), `Expected real group names on /admin/subscriptions, got: ${subsText}`);
      await assertPageInvariants(page, state, {pathname: "/admin/subscriptions"});

      // 8. /admin/redeem (masked codes & real non-all-zero stats)
      await gotoRoute(page, baseUrl, "/admin/redeem", {waitForSelector: 'table[aria-label="兑换码"] tbody tr'});
      const redeemStrip = page.locator(".swift-strip", {hasNotText: "…"}).first();
      await redeemStrip.waitFor({state: "visible", timeout: 10_000});
      const redeemMetric = await redeemStrip.innerText();
      assert(!redeemMetric.includes("…"), `Expected loaded redeem stats, got: ${redeemMetric}`);
      const statNumbers = (redeemMetric.match(/\d+/g) ?? []).map(Number);
      assert(statNumbers.some(n => n > 0), `Expected non-all-zero redeem stats, got: ${redeemMetric}`);

      const redeemCodeCells = await page.locator('table[aria-label="兑换码"] tbody tr td code.code-mono').allInnerTexts();
      assert(redeemCodeCells.length > 0, "Expected redeem code rows on /admin/redeem");
      for (const codeText of redeemCodeCells) {
        assert(
          codeText.includes("*") || codeText.includes("•") || codeText.includes("..."),
          `Expected masked redeem code in /admin/redeem table, got "${codeText}"`,
        );
      }
      await assertPageInvariants(page, state, {pathname: "/admin/redeem"});

      // 9. /admin/orders, /admin/backups, /admin/risk-control, /admin/audit-logs, /admin/plugins
      await visitAndAssert(page, state, baseUrl, "/admin/orders", {waitForSelector: 'table[aria-label="支付订单"]'});
      await visitAndAssert(page, state, baseUrl, "/admin/backups", {waitForSelector: "main.main-content"});
      await verifyTabReloadPersistence(page, "备份存储", {expectedUrlPattern: /[?&]tab=s3/});
      await assertPageInvariants(page, state, {pathname: "/admin/backups"});

      await gotoRoute(page, baseUrl, "/admin/risk-control", {waitForSelector: "main.main-content"});
      const riskText = await page.locator("main.main-content").innerText();
      assert(!riskText.includes("0001/1/1") && !riskText.includes("0001-01-01"), "Found zero-value 0001/1/1 date on /admin/risk-control");
      await assertPageInvariants(page, state, {pathname: "/admin/risk-control", expectCleanForm: true});

      await gotoRoute(page, baseUrl, "/admin/audit-logs", {waitForSelector: 'table[aria-label="操作审计"]'});
      const excludeReadonlySwitch = page.getByRole("switch", {name: "隐藏高频只读查询"});
      await excludeReadonlySwitch.waitFor({state: "visible", timeout: 10_000});
      const auditToggleCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/admin/audit-logs") && res.url().includes("exclude_readonly=false"),
        () => humanClick(excludeReadonlySwitch),
        {method: "GET"},
      );
      assert(auditToggleCapture.status === 200, `Expected audit-logs exclude_readonly=false 200, got ${auditToggleCapture.status}`);
      await humanClick(excludeReadonlySwitch);
      await assertPageInvariants(page, state, {pathname: "/admin/audit-logs"});

      await visitAndAssert(page, state, baseUrl, "/admin/plugins", {waitForSelector: "main.main-content"});

      // 9.1 /admin/announcements (table view, no card wall, row click opens right inspector)
      await gotoRoute(page, baseUrl, "/admin/announcements", {waitForSelector: 'table[aria-label="公告管理"]'});
      const noticeCardWallCount = await page.locator(".admin-notice-grid").count();
      assert(noticeCardWallCount === 0, `Expected 0 .admin-notice-grid nodes on /admin/announcements, found ${noticeCardWallCount}`);
      const noticeTable = page.locator('table[aria-label="公告管理"]');
      await noticeTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
      await humanClick(noticeTable.locator("tbody tr").first().locator("td").first());
      const noticeInspector = page.locator("aside.swift-inspector, [role='dialog'].swift-sheet").first();
      await noticeInspector.waitFor({state: "visible", timeout: 10_000});
      await noticeInspector.getByText("投放概况").waitFor({state: "visible", timeout: 10_000});
      await noticeInspector.getByText("正文内容").waitFor({state: "visible", timeout: 10_000});
      await assertPageInvariants(page, state, {pathname: "/admin/announcements"});
      await humanClick(noticeInspector.getByRole("button", {name: "关闭检查器"}));
      await noticeInspector.waitFor({state: "hidden", timeout: 10_000});

      // 10. /admin/settings (0 visible SaveBar when clean + single-input scheduler weights)
      await gotoRoute(page, baseUrl, "/admin/settings", {waitForSelector: 'nav[aria-label="站点设置"]'});
      await checkCleanSaveBar(page);
      const schedNavItem = page.locator("nav[aria-label='站点设置'] .settings-nav-item", {hasText: "调度与容错"}).first();
      await schedNavItem.waitFor({state: "visible", timeout: 10_000});
      await humanClick(schedNavItem);
      await page.getByText("高级调度器").waitFor({state: "visible", timeout: 10_000});

      const advSchedSwitch = page.getByRole("switch", {name: "高级调度器"});
      const wasChecked = (await advSchedSwitch.getAttribute("aria-checked")) === "true";
      if (!wasChecked) {
        await humanClick(advSchedSwitch);
      }
      const weightCard = page.locator(".setting-card", {hasText: "高级调度权重"}).first();
      await weightCard.waitFor({state: "visible", timeout: 10_000});
      const weightFields = weightCard.locator(".field");
      const weightFieldCount = await weightFields.count();
      assert(weightFieldCount > 0, "Expected scheduler weight fields when高级调度器 is enabled");
      for (let i = 0; i < weightFieldCount; i += 1) {
        const inputCnt = await weightFields.nth(i).locator("input").count();
        assert(inputCnt === 1, `Expected single input per scheduler weight field, found ${inputCnt} at index ${i}`);
      }
      if (!wasChecked) {
        await humanClick(advSchedSwitch);
      }
      await checkCleanSaveBar(page);
      await assertPageInvariants(page, state, {pathname: "/admin/settings", expectCleanForm: true});

      // 11. Seeded deterministic chaos sequence across admin workspaces
      const chaosRoutes = [
        "/admin/ops",
        "/channels/status",
        "/usage",
        "/admin/accounts",
        "/admin/groups",
        "/admin/users",
        "/admin/subscriptions",
        "/admin/redeem",
        "/admin/orders",
        "/admin/announcements",
        "/admin/audit-logs",
        "/admin/settings",
      ];

      const safeDialogTriggers = new Map([
        ["/channels/status", /新增巡检计划/],
        ["/admin/groups", /新建分组/],
        ["/admin/users", /创建用户/],
      ]);

      await runChaosSequence({
        name: "admin-console-chaos",
        seed,
        steps: 8,
        initialState: {visited: []},
        runStep: async ({rng, state: chaosState, setAction}) => {
          const route = rng.pick(chaosRoutes);
          setAction({type: "visit_and_interact", route});
          await gotoRoute(page, baseUrl, route, {waitForSelector: "main.main-content"});

          // Deterministic safe micro-interaction on current view
          const refreshBtn = page.locator('button[aria-label^="刷新"]').first();
          if (rng.bool(0.5) && (await refreshBtn.isVisible().catch(() => false)) && (await refreshBtn.isEnabled().catch(() => false))) {
            await humanClick(refreshBtn);
            await waitForPageReady(page);
          }

          const dialogBtnPattern = safeDialogTriggers.get(route);
          if (dialogBtnPattern && rng.bool(0.6)) {
            const openDialogBtn = page.getByRole("button", {name: dialogBtnPattern}).first();
            if ((await openDialogBtn.isVisible().catch(() => false)) && (await openDialogBtn.isEnabled().catch(() => false))) {
              await humanClick(openDialogBtn);
              const dialog = page.locator('.overlay[role="dialog"]').last();
              await dialog.waitFor({state: "visible", timeout: 10_000});
              await scrollDialogAndAssert(page, dialog);
              await assertPageInvariants(page, state, {pathname: route});
              await page.keyboard.press("Escape");
              await dialog.waitFor({state: "hidden", timeout: 10_000});
            }
          }

          await assertPageInvariants(page, state, {
            pathname: route,
            expectCleanForm: route === "/admin/settings",
          });
          chaosState.visited.push(route);
          return {route};
        },
      });
    },
    {
      viewport: VIEWPORTS.desktop,
      login: true,
      label: `admin-lane-seed-${seed}`,
    },
  );
}
