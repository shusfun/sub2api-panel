import {DEFAULT_BASE_URL} from "../core/browser-pool.mjs";
import {
  humanClick,
  humanFill,
  humanModelSelect,
  pressEscapeAndCheckFocus,
  withSlowNetwork,
} from "../core/human.mjs";
import {
  assertPageInvariants,
  assertPopoverOnTop,
  checkHorizontalOverflow,
  checkZeroDateFree,
  findVisibleCurrencyViolations,
} from "../core/invariants.mjs";
import {
  computeExpectedCostUSD,
  computeNetProfitSummary,
  computeRunwayHours,
} from "../core/shadow-ledger.mjs";
import {
  assert,
  captureApiResponse,
  checkNoTextOverlap,
  gotoRoute,
  humanSelect,
  scanJsonLeaks,
  scrollDialogAndAssert,
  waitForPageReady,
} from "./_helpers.mjs";

const NARROW_VIEWPORT = Object.freeze({width: 375, height: 812});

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

const MASKED_CODE_RE = /[•*]{4,}|\.\.\./;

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
    assert(
      !/账号\s*#\d+/.test(String(acct.account_name ?? "")),
      `Raw numeric account ID leaked in profit account_name: "${acct.account_name}"`,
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

  // Cross-check shadow-ledger math oracle invariants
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
  if (summary.exclude_self) {
    assert(Math.abs(oracle.external_revenue_usd - 4) < 1e-9, `Expected external revenue 4, got ${oracle.external_revenue_usd}`);
    assert(Math.abs(oracle.self_revenue_usd - 2) < 1e-9, `Expected self revenue 2, got ${oracle.self_revenue_usd}`);
  } else {
    assert(Math.abs(oracle.external_revenue_usd - 6) < 1e-9, `Expected total revenue 6, got ${oracle.external_revenue_usd}`);
  }
}

async function assertNoRawAccountIdText(page, contextLabel) {
  const leaks = await page.evaluate(() => {
    const raw = document.body.innerText || "";
    return (raw.match(/账号\s*#\d+/g) ?? []).slice(0, 5);
  });
  assert(leaks.length === 0, `[${contextLabel}] Raw numeric account ID found in visible text: ${JSON.stringify(leaks)}`);
}

async function assertTabularNumsPresent(page, selector, contextLabel) {
  const check = await page.evaluate(sel => {
    const els = [...document.querySelectorAll(sel)].filter(el => {
      const s = window.getComputedStyle(el);
      const r = el.getBoundingClientRect();
      return s.display !== "none" && s.visibility !== "hidden" && r.width > 0 && r.height > 0;
    });
    if (els.length === 0) return {found: false, nonTabular: []};
    const nonTabular = [];
    for (const el of els.slice(0, 20)) {
      const fn = window.getComputedStyle(el).fontVariantNumeric || "";
      if (!fn.includes("tabular-nums")) {
        nonTabular.push((el.textContent || "").trim().slice(0, 30));
      }
    }
    return {found: true, nonTabular};
  }, selector);
  if (check.found) {
    assert(
      check.nonTabular.length === 0,
      `[${contextLabel}] Elements matching ${selector} missing tabular-nums: ${JSON.stringify(check.nonTabular)}`,
    );
  }
}

async function testResizableInspectorDrag(page, inspector) {
  const resizer = inspector.locator(".swift-inspector-resizer").first();
  if (!(await resizer.isVisible().catch(() => false))) {
    return;
  }
  const beforeBox = await inspector.boundingBox();
  const handleBox = await resizer.boundingBox();
  assert(beforeBox && handleBox, "Inspector resizer must have valid bounding box");

  const startX = handleBox.x + handleBox.width / 2;
  const startY = handleBox.y + Math.min(80, handleBox.height / 2);
  const targetX = Math.max(120, startX - 90);

  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(targetX, startY, {steps: 6});
  await page.mouse.up();

  const afterBox = await inspector.boundingBox();
  assert(afterBox && afterBox.width > beforeBox.width + 20, `Expected inspector width to grow after drag (before=${beforeBox?.width}, after=${afterBox?.width})`);

  const savedWidth = await page.evaluate(() => localStorage.getItem("panel-inspector-width-v1"));
  assert(savedWidth && Number(savedWidth) >= 340, `Expected persisted panel-inspector-width-v1 >= 340, got ${savedWidth}`);

  // Double-click resizer to reset width back to default
  const updatedHandle = await resizer.boundingBox();
  if (updatedHandle) {
    await page.mouse.dblclick(updatedHandle.x + updatedHandle.width / 2, updatedHandle.y + Math.min(80, updatedHandle.height / 2));
  }
  const clearedWidth = await page.evaluate(() => localStorage.getItem("panel-inspector-width-v1"));
  assert(clearedWidth === null, `Expected localStorage panel-inspector-width-v1 cleared on dblclick reset, got ${clearedWidth}`);
}

/**
 * Run Domain 3 (Observability, Patrol & Billing/Profit) E2E lane.
 * Covers: /admin/ops, /channels/status, /usage, /admin/redeem, /admin/orders, /admin/affiliates.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string, seed?: number | string }} [options]
 */
export async function runDomain3ObserveBillingLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;

  // ── Admin Perspective ─────────────────────────────────────────────────────
  await pool.withRoleContext(
    "admin",
    async handle => {
      const {page, state} = handle;

      // 1. /admin/ops: SSE status, latency charts, errors tab, draggable inspector, alert rules
      await gotoRoute(page, baseUrl, "/admin/ops", {waitForSelector: '[aria-label="监控视图切换"]'});
      const sseBadge = page.locator('[role="status"]').filter({hasText: /实时更新|连接中|正在重连|后台已暂停/}).first();
      await sseBadge.waitFor({state: "visible", timeout: 10_000});
      await page.getByText(/LLM 延迟分布/).first().waitFor({state: "visible", timeout: 15_000});
      await page.getByText(/首字 TTFT 分布/).first().waitFor({state: "visible", timeout: 15_000});
      await assertTabularNumsPresent(page, ".weir-digits", "/admin/ops");
      await assertNoRawAccountIdText(page, "/admin/ops");
      await assertPageInvariants(page, state, {pathname: "/admin/ops", forbidRawAccountId: true});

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
      assert((await errorTable.locator("tbody tr").count()) > 0, "Expected >= 1 row in /admin/ops 故障记录");
      await checkNoTextOverlap(page, 'table[aria-label="故障记录"]');

      // Open error inspector, resize via drag handle, then open child dialog and verify Escape closes cleanly
      await humanClick(errorTable.locator("tbody tr").first().locator("td").first());
      const errInspector = page.locator("aside.swift-inspector, [role='dialog'].swift-sheet").first();
      await errInspector.waitFor({state: "visible", timeout: 10_000});
      await errInspector.getByText("结构化诊断摘要").waitFor({state: "visible", timeout: 10_000});
      await errInspector.getByText("脱敏报错摘要").waitFor({state: "visible", timeout: 10_000});
      await testResizableInspectorDrag(page, errInspector);

      const passthroughBtn = errInspector.getByRole("button", {name: /转为透传规则/});
      if (await passthroughBtn.isVisible().catch(() => false)) {
        await humanClick(passthroughBtn);
        const ptDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "转为全局错误透传规则"}).first();
        await ptDialog.waitFor({state: "visible", timeout: 10_000});
        await page.keyboard.press("Escape");
        await ptDialog.waitFor({state: "hidden", timeout: 10_000});
      }
      if (await errInspector.isVisible().catch(() => false)) {
        await humanClick(errInspector.getByRole("button", {name: "关闭检查器"}));
        await errInspector.waitFor({state: "hidden", timeout: 10_000});
      }

      // Alerts & policy tab
      await humanClick(opsModeSwitch.getByRole("button", {name: "告警与策略"}));
      await page.locator('table[aria-label="告警规则"]').waitFor({state: "visible", timeout: 15_000});
      await page.locator('table[aria-label="告警事件"]').waitFor({state: "visible", timeout: 15_000});
      const newRuleBtn = page.getByRole("button", {name: /新建规则/});
      await humanClick(newRuleBtn);
      const ruleDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新建告警规则"}).first();
      await ruleDialog.waitFor({state: "visible", timeout: 10_000});
      // Test Esc inside Select inside modal keeps modal open
      const metricSelectTrigger = ruleDialog.locator(".field", {hasText: "监控指标"}).locator('[data-slot="select"]').first();
      await humanClick(metricSelectTrigger);
      const metricPopup = page.locator(".obs-select-popup").last();
      await metricPopup.waitFor({state: "visible", timeout: 10_000});
      await assertPopoverOnTop(page, metricPopup);
      await page.keyboard.press("Escape");
      await metricPopup.waitFor({state: "hidden", timeout: 10_000});
      assert(await ruleDialog.isVisible(), "Escape inside Select popup must NOT close parent alert rule dialog");
      await pressEscapeAndCheckFocus(page, newRuleBtn, {overlayLocator: ruleDialog});
      await assertPageInvariants(page, state, {pathname: "/admin/ops", forbidRawAccountId: true});

      // 2. /channels/status: admin patrol board, dialog dirty checks, Select/ModelSelect in dialog, history expand
      const patrolAdminCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/patrol") && !res.url().includes("/runs/"),
        () => gotoRoute(page, baseUrl, "/channels/status", {waitForSelector: ".patrol-section-surface"}),
        {method: "GET"},
      );
      assert(patrolAdminCapture.status === 200, `Expected /api/patrol 200, got ${patrolAdminCapture.status}`);
      await page.getByRole("button", {name: /新增巡检计划/}).waitFor({state: "visible", timeout: 10_000});
      await assertNoRawAccountIdText(page, "/channels/status");

      const addPatrolBtn = page.getByRole("button", {name: /新增巡检计划/});
      await humanClick(addPatrolBtn);
      const patrolDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新增智能巡检计划"}).first();
      await patrolDialog.waitFor({state: "visible", timeout: 10_000});
      await scrollDialogAndAssert(page, patrolDialog, {scrollTop: 220});
      await humanModelSelect(patrolDialog.locator(".weir-model-trigger").first(), "gemini-2.5-pro", {vendorTab: /Gemini/});
      await humanSelect(patrolDialog.locator(".field", {hasText: "推理强度"}).locator('[data-slot="select"]').first(), "中");
      // Esc inside Select inside PatrolPolicyDialog keeps dialog open
      const protocolTrigger = patrolDialog.locator(".field", {hasText: "网关协议"}).locator('[data-slot="select"]').first();
      await humanClick(protocolTrigger);
      const protocolPopup = page.locator(".obs-select-popup").last();
      await protocolPopup.waitFor({state: "visible", timeout: 10_000});
      await assertPopoverOnTop(page, protocolPopup);
      await page.keyboard.press("Escape");
      await protocolPopup.waitFor({state: "hidden", timeout: 10_000});
      assert(await patrolDialog.isVisible(), "Escape inside protocol Select must NOT close patrol plan dialog");
      await humanClick(patrolDialog.getByRole("button", {name: "取消"}));
      await patrolDialog.waitFor({state: "hidden", timeout: 10_000});

      const historyExpandBtn = page.getByRole("button", {name: /历史回答/}).first();
      await historyExpandBtn.waitFor({state: "visible", timeout: 10_000});
      await humanClick(historyExpandBtn);
      const patrolHistoryTable = page.locator('table[aria-label="巡检历史回答"]').first();
      await patrolHistoryTable.waitFor({state: "visible", timeout: 10_000});
      await patrolHistoryTable.locator("th", {hasText: "命中上游站点"}).waitFor({state: "visible", timeout: 10_000});
      await humanClick(patrolHistoryTable.locator("tbody tr").first().locator("td").first());
      await page.locator(".patrol-history-item").first().waitFor({state: "visible", timeout: 10_000});

      // Switch to 计划管理 tab and verify plan table
      const viewSwitch = page.locator('[aria-label="渠道健康视角"]');
      await humanClick(viewSwitch.getByRole("button", {name: "计划管理"}));
      await page.locator('table[aria-label="智能巡检计划列表"]').waitFor({state: "visible", timeout: 10_000});
      await checkNoTextOverlap(page, 'table[aria-label="智能巡检计划列表"]');
      await assertPageInvariants(page, state, {pathname: "/channels/status", forbidRawAccountId: true});

      // 3. /usage: admin range switch, slow network race guard, donut view, profit accounting + reload persistence
      await gotoRoute(page, baseUrl, "/usage", {waitForSelector: '[aria-label="日期范围"]'});
      await withSlowNetwork(page, "**/api/admin/usage/summary*", 450, async () => {
        await humanClick(page.locator('[aria-label="日期范围"]').getByRole("button", {name: "今天"}));
        await humanClick(page.locator('[aria-label="日期范围"]').getByRole("button", {name: "7 天"}));
      });
      await waitForPageReady(page);
      const modelViewSwitch = page.locator('[aria-label="模型展示方式"]');
      if (await modelViewSwitch.isVisible().catch(() => false)) {
        await humanClick(modelViewSwitch.getByRole("button", {name: "占比"}));
        await page.waitForLoadState("domcontentloaded");
      }
      await assertTabularNumsPresent(page, ".weir-digits", "/usage");
      await assertNoRawAccountIdText(page, "/usage");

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
        await page.getByText(/降级模式/).first().waitFor({state: "visible", timeout: 10_000});
        await page.getByText("总计费营收").first().waitFor({state: "visible", timeout: 10_000});
      } else {
        await page.getByText("非自用营收").first().waitFor({state: "visible", timeout: 10_000});
        const excludeSelfCheckbox = page.getByRole("checkbox", {name: "排除站主自用"});
        const profitWithoutExclude = await captureApiResponse(
          page,
          res => res.url().includes("/api/admin/billing/profit") && res.url().includes("exclude_self=false"),
          () => humanClick(excludeSelfCheckbox),
          {method: "GET"},
        );
        verifyProfitAccounting(profitWithoutExclude.json);
        await captureApiResponse(
          page,
          res => res.url().includes("/api/admin/billing/profit") && res.url().includes("exclude_self=true"),
          () => humanClick(excludeSelfCheckbox),
          {method: "GET"},
        );
      }
      await page.reload({waitUntil: "domcontentloaded"});
      await waitForPageReady(page);
      assert(/[?&]tab=profit/.test(page.url()), `Expected ?tab=profit to persist after reload, got ${page.url()}`);
      await assertPageInvariants(page, state, {pathname: "/usage", forbidRawAccountId: true});

      // 4. /admin/redeem: masked redeem codes + masked promo codes redline + generate dialog
      const redeemCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/admin/redeem-codes?") || res.url().endsWith("/api/admin/redeem-codes"),
        () => gotoRoute(page, baseUrl, "/admin/redeem", {waitForSelector: 'table[aria-label="兑换码"] tbody tr'}),
        {method: "GET"},
      );
      assert(redeemCapture.status === 200, `Expected /api/admin/redeem-codes 200, got ${redeemCapture.status}`);
      for (const item of redeemCapture.json?.items ?? []) {
        assert(MASKED_CODE_RE.test(String(item.code ?? "")), `Redeem code list API leaked plaintext code: "${item.code}"`);
      }
      const redeemStrip = page.locator(".swift-strip", {hasNotText: "…"}).first();
      await redeemStrip.waitFor({state: "visible", timeout: 10_000});
      const redeemCells = await page.locator('table[aria-label="兑换码"] tbody tr td code.code-mono').allInnerTexts();
      assert(redeemCells.length > 0, "Expected >= 1 redeem code row on /admin/redeem");
      for (const text of redeemCells) {
        assert(MASKED_CODE_RE.test(text), `Visible redeem code not masked: "${text}"`);
      }

      const genRedeemBtn = page.getByRole("button", {name: /生成兑换码/});
      await humanClick(genRedeemBtn);
      const genDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "生成兑换码"}).first();
      await genDialog.waitFor({state: "visible", timeout: 10_000});
      await humanSelect(genDialog.locator(".field", {hasText: "类型"}).locator('[data-slot="select"]').first(), "并发扩容码");
      await pressEscapeAndCheckFocus(page, genRedeemBtn, {overlayLocator: genDialog});

      // Switch to 优惠码 tab and verify strict masking
      const codeTabSwitch = page.locator('[aria-label="卡密视图"]');
      const promoCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/admin/promo-codes"),
        () => humanClick(codeTabSwitch.getByRole("button", {name: "优惠码"})),
        {method: "GET"},
      );
      assert(promoCapture.status === 200, `Expected /api/admin/promo-codes 200, got ${promoCapture.status}`);
      for (const item of promoCapture.json?.items ?? []) {
        assert(MASKED_CODE_RE.test(String(item.code ?? "")), `Promo code list API leaked plaintext code: "${item.code}"`);
      }
      const promoTable = page.locator('table[aria-label="优惠码"]');
      await promoTable.waitFor({state: "visible", timeout: 10_000});
      const promoCopyCount = await promoTable.locator('tbody button[aria-label="复制优惠码"]').count();
      assert(promoCopyCount === 0, `Expected 0 copy buttons on masked promo codes list, found ${promoCopyCount}`);
      await assertPageInvariants(page, state, {pathname: "/admin/redeem", forbidRawAccountId: true});

      // 5. /admin/orders: list, filter, detail overlay, single USD format
      await gotoRoute(page, baseUrl, "/admin/orders", {waitForSelector: 'table[aria-label="支付订单"] tbody tr'});
      const ordersTable = page.locator('table[aria-label="支付订单"]');
      await checkNoTextOverlap(page, 'table[aria-label="支付订单"]');
      await assertTabularNumsPresent(page, ".weir-digits", "/admin/orders");
      const firstViewBtn = ordersTable.locator("tbody tr").first().getByRole("button", {name: "查看"});
      await humanClick(firstViewBtn);
      const orderDialog = page.locator('.overlay[role="dialog"]').filter({hasText: /订单 #/}).first();
      await orderDialog.waitFor({state: "visible", timeout: 10_000});
      await findVisibleCurrencyViolations(page);
      await page.keyboard.press("Escape");
      await orderDialog.waitFor({state: "hidden", timeout: 10_000});
      await humanFill(page.locator('input[placeholder*="搜索订单号或邮箱"]'), "no-such-order-xyz");
      await waitForPageReady(page);
      await humanFill(page.locator('input[placeholder*="搜索订单号或邮箱"]'), "");
      await waitForPageReady(page);
      await assertPageInvariants(page, state, {pathname: "/admin/orders", forbidRawAccountId: true});

      // 6. /admin/affiliates: all 4 sub-views, search, batch rate dialog validation
      await gotoRoute(page, baseUrl, "/admin/affiliates", {waitForSelector: 'table[aria-label="推广专属用户"]'});
      const affSwitch = page.locator('[aria-label="推广视图"]');
      const affUsersTable = page.locator('table[aria-label="推广专属用户"]');
      if ((await affUsersTable.locator("tbody tr").count()) > 0) {
        const firstCheckbox = affUsersTable.locator("tbody tr").first().locator('input[type="checkbox"], [role="checkbox"]').first();
        if (await firstCheckbox.isVisible().catch(() => false)) {
          await humanClick(firstCheckbox);
          const batchRateBtn = page.getByRole("button", {name: /批量设置返利比例/});
          await batchRateBtn.waitFor({state: "visible", timeout: 10_000});
          await humanClick(batchRateBtn);
          const batchDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "批量设置返利比例"}).first();
          await batchDialog.waitFor({state: "visible", timeout: 10_000});
          await humanFill(batchDialog.locator('input[type="number"]').first(), "12.5");
          await humanClick(batchDialog.getByRole("button", {name: "取消"}));
          await batchDialog.waitFor({state: "hidden", timeout: 10_000});
        }
      }
      for (const [label, tableLabel] of [
        ["邀请关系", "邀请关系"],
        ["返利记录", "返利记录"],
        ["转出记录", "转出记录"],
      ]) {
        await humanClick(affSwitch.getByRole("button", {name: label}));
        await page.locator(`table[aria-label="${tableLabel}"], .obs-empty`).first().waitFor({state: "visible", timeout: 10_000});
        await waitForPageReady(page);
      }
      await assertNoRawAccountIdText(page, "/admin/affiliates");
      await assertPageInvariants(page, state, {pathname: "/admin/affiliates", forbidRawAccountId: true});

      // Verify URL tab persistence on /admin/affiliates?view=rebates
      await gotoRoute(page, baseUrl, "/admin/affiliates?view=rebates", {waitForSelector: '[aria-label="推广视图"]'});
      await page.reload({waitUntil: "domcontentloaded"});
      await waitForPageReady(page);
      const rebateTabBtn = page.locator('[aria-label="推广视图"]').getByRole("button", {name: "返利记录"});
      await rebateTabBtn.waitFor({state: "visible", timeout: 10_000});
      assert((await rebateTabBtn.getAttribute("aria-pressed")) === "true", "Expected 返利记录 tab to remain active after reload");

      // Narrow 375px overflow & currency sanity sweep across all 6 admin routes
      await page.setViewportSize(NARROW_VIEWPORT);
      for (const route of ["/admin/ops", "/channels/status", "/usage", "/admin/redeem", "/admin/orders", "/admin/affiliates"]) {
        await gotoRoute(page, baseUrl, route);
        await checkHorizontalOverflow(page);
        await findVisibleCurrencyViolations(page);
        await checkZeroDateFree(page);
      }
    },
    {login: true, label: "domain3-admin"},
  );

  // ── Standard User Perspective ─────────────────────────────────────────────
  await pool.withRoleContext(
    "user",
    async handle => {
      const {page, state} = handle;

      // /channels/status: zero admin controls & zero upstream attribution leakage
      const userPatrolCapture = await captureApiResponse(
        page,
        res => res.url().includes("/api/patrol") && !res.url().includes("/runs/"),
        () => gotoRoute(page, baseUrl, "/channels/status", {waitForSelector: ".patrol-section-surface"}),
        {method: "GET"},
      );
      assert(userPatrolCapture.status === 200, `Expected user /api/patrol 200, got ${userPatrolCapture.status}`);
      const patrolLeaks = scanJsonLeaks(userPatrolCapture.json, USER_PATROL_LEAK_RULES);
      assert(patrolLeaks.length === 0, `User /api/patrol leaked forbidden keys: ${patrolLeaks.join(", ")}`);
      for (const forbiddenBtn of ["新增巡检计划", "探针模板", "测一次", "编辑计划", "计划管理"]) {
        assert((await page.getByRole("button", {name: forbiddenBtn}).count()) === 0, `User must not see "${forbiddenBtn}"`);
      }
      await assertPageInvariants(page, state, {pathname: "/channels/status"});

      // /usage: period switching, zero US$, no profit tab toggle for normal user
      await gotoRoute(page, baseUrl, "/usage", {waitForSelector: '[aria-label="日期范围"]'});
      assert((await page.locator('[aria-label="分析视图"]').count()) === 0, "Normal user must not see 经营净毛利 view switch");
      await humanClick(page.locator('[aria-label="日期范围"]').getByRole("button", {name: "今天"}));
      await humanClick(page.locator('[aria-label="日期范围"]').getByRole("button", {name: "30 天"}));
      await assertPageInvariants(page, state, {pathname: "/usage"});

      // 375px narrow check for user dual-perspective routes
      await page.setViewportSize(NARROW_VIEWPORT);
      for (const route of ["/channels/status", "/usage"]) {
        await gotoRoute(page, baseUrl, route);
        await checkHorizontalOverflow(page);
        await findVisibleCurrencyViolations(page);
      }
    },
    {login: true, label: "domain3-user"},
  );
}
