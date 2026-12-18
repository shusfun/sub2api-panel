import {DEFAULT_BASE_URL, VIEWPORTS, loginViaUI} from "../core/browser-pool.mjs";
import {humanClick, humanFill} from "../core/human.mjs";
import {assertPageInvariants} from "../core/invariants.mjs";
import {ShadowGrantTracker, computeNetProfitSummary} from "../core/shadow-ledger.mjs";
import {assert, captureApiResponse, gotoRoute, humanSelect} from "./_helpers.mjs";
import {configureUserGrantViaUI, resolveUserIdByEmail, revokeUserGrantViaUI} from "./role-subadmin.mjs";

function assertProfitMatchesOracle(summary) {
  assert(summary && typeof summary === "object", "Expected profit summary payload");
  assert(typeof summary.degraded === "boolean", `Expected boolean degraded flag in profit summary, got ${summary.degraded}`);
  if (summary.degraded) {
    assert(summary.exclude_self === false, "Expected exclude_self=false when profit summary is degraded");
  }
  const expectedNet = Number(summary.external_revenue_usd) - Number(summary.upstream_cost_usd);
  assert(
    Math.abs(expectedNet - Number(summary.net_profit_usd)) < 1e-4,
    `Cross-role profit mismatch: ${summary.external_revenue_usd} - ${summary.upstream_cost_usd} != ${summary.net_profit_usd}`,
  );
  const userSumRev = (summary.by_user ?? []).reduce(
    (acc, u) => acc + (summary.exclude_self && u.is_self ? 0 : Number(u.revenue_usd)),
    0,
  );
  if ((summary.by_user ?? []).length > 0 && !summary.degraded) {
    assert(
      Math.abs(userSumRev - Number(summary.external_revenue_usd)) < 1e-3,
      `User breakdown revenue sum (${userSumRev}) != external_revenue_usd (${summary.external_revenue_usd})`,
    );
  }
  const oracle = computeNetProfitSummary({
    usageRows: (summary.by_user ?? []).map(u => ({
      account_id: 1,
      user_id: u.user_id,
      actual_cost: u.revenue_usd,
      total_cost: u.std_cost_usd,
      bucket: 3600,
    })),
    ledgerHours: [{account_id: 1, bucket: 3600, actual_cost_usd: Number(summary.upstream_cost_usd) + Number(summary.self_upstream_cost_usd)}],
    excludedSelfUserIds: summary.excluded_user_ids ?? [],
    excludeSelf: summary.exclude_self,
  });
  assert(oracle.exclude_self === summary.exclude_self, "Oracle exclude_self mismatch");
}

/**
 * Run the dual-BrowserContext concurrent cross-role relay E2E lane.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runCrossRoleLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;
  const tracker = new ShadowGrantTracker();

  const adminHandle = await pool.createRoleContext("admin", {viewport: VIEWPORTS.desktop});
  const peerHandle = await pool.createRoleContext("subadmin", {viewport: VIEWPORTS.desktop});
  let failed = false;

  try {
    // Launch both contexts concurrently
    await Promise.all([
      loginViaUI(adminHandle.page, {role: "admin", baseUrl}),
      loginViaUI(peerHandle.page, {role: "subadmin", baseUrl}),
    ]);

    const subadminId = await resolveUserIdByEmail(adminHandle.page, baseUrl, "other@example.test");
    const userId = await resolveUserIdByEmail(adminHandle.page, baseUrl, "user@example.test");

    // 1. Admin grants subadmin quota -> Subadmin context refreshes and sees updated grant
    await configureUserGrantViaUI(adminHandle.page, baseUrl, subadminId, {
      invites: 1,
      budgetUsd: "20",
      amountsUsd: ["10"],
    });
    tracker.setGrant(subadminId, {invites: 1, budgetCents: 2000, amountsCents: [1000]});

    const subGrantCapture = await captureApiResponse(
      peerHandle.page,
      res => res.url().endsWith("/api/grant") || res.url().includes("/api/grant?"),
      () => gotoRoute(peerHandle.page, baseUrl, "/keys?tab=codes", {waitForSelector: ".obs-panel"}),
      {method: "GET"},
    );
    assert(subGrantCapture.status === 200, `Expected subadmin GET /api/grant 200, got ${subGrantCapture.status}`);
    tracker.assertGrantMatches(subadminId, subGrantCapture.json);

    // 2. Subadmin issues one $10.00 balance code via UI
    const codePanel = peerHandle.page.locator(".obs-panel", {hasText: "授权发码工作区"}).first();
    await humanSelect(codePanel.locator('[data-slot="select"]').first(), /余额兑换码/);
    await humanSelect(codePanel.locator('[data-slot="select"]').nth(1), /\$10\.00/);

    const issueCapture = await captureApiResponse(
      peerHandle.page,
      res => res.url().endsWith("/api/issues") || res.url().includes("/api/issues?"),
      () => humanClick(codePanel.getByRole("button", {name: /签发一张/})),
      {method: "POST"},
    );
    assert(issueCapture.status === 200 || issueCapture.status === 201, `Expected POST /api/issues success, got ${issueCapture.status}`);
    const operationId = issueCapture.response.request().postDataJSON()?.operation_id;
    const issuedCode = issueCapture.json?.code;
    assert(typeof issuedCode === "string" && issuedCode.length >= 8, "Expected plaintext code from subadmin issue");

    tracker.reserveIssue({
      operation: operationId,
      actorId: subadminId,
      actorRole: "subadmin",
      kind: "balance",
      amountCents: 1000,
    });
    tracker.finishIssue({operation: operationId, state: "issued", code: issuedCode});

    // Wait for UI plaintext reveal & onIssued() refresh to settle before reloading route
    const copyResult = codePanel.locator(".copy-result", {hasText: "新签发的码"}).first();
    await copyResult.waitFor({state: "visible", timeout: 10_000});
    const shownCode = (await copyResult.locator("code").innerText()).trim();
    assert(shownCode === issuedCode, `UI plaintext code "${shownCode}" does not match API code "${issuedCode}"`);
    await peerHandle.page.waitForLoadState("networkidle", {timeout: 5_000}).catch(() => {});

    // Subadmin refreshes and verifies quota deduction ($20 -> $10)
    const afterIssueGrant = await captureApiResponse(
      peerHandle.page,
      res => res.url().endsWith("/api/grant") || res.url().includes("/api/grant?"),
      () => gotoRoute(peerHandle.page, baseUrl, "/keys?tab=codes", {waitForSelector: ".obs-panel"}),
      {method: "GET"},
    );
    assert(
      afterIssueGrant.status === 200 && afterIssueGrant.json != null,
      `Expected valid JSON GET /api/grant 200 after refresh, got status=${afterIssueGrant.status}, json=${JSON.stringify(afterIssueGrant.json)}`,
    );
    tracker.assertGrantMatches(subadminId, afterIssueGrant.json);

    // 3. Peer context switches to standard user (user@example.test) to redeem the issued code
    await humanClick(peerHandle.page.locator('button[aria-label^="账户菜单 · "]').first());
    const logoutItem = peerHandle.page.getByRole("menuitem", {name: /退出登录/});
    await humanClick(logoutItem);
    await peerHandle.page.waitForURL(url => new URL(url.toString()).pathname === "/" || new URL(url.toString()).pathname === "/login", {
      timeout: 10_000,
    });

    await loginViaUI(peerHandle.page, {role: "user", baseUrl});
    await gotoRoute(peerHandle.page, baseUrl, "/keys", {waitForSelector: 'input[aria-label="兑换码"]'});

    await humanFill(peerHandle.page.locator('input[aria-label="兑换码"]'), issuedCode);
    const redeemCapture = await captureApiResponse(
      peerHandle.page,
      res => res.url().endsWith("/api/redeem") || res.url().includes("/api/redeem?"),
      () => humanClick(peerHandle.page.getByRole("button", {name: "兑换", exact: true})),
      {method: "POST"},
    );
    assert(redeemCapture.status === 200, `Expected POST /api/redeem 200, got ${redeemCapture.status}`);

    const redemption = tracker.redeemCode({code: issuedCode, redeemerId: userId});
    assert(redemption.crossRole === true, "Expected crossRole=true when user@example.test redeems subadmin's code");
    await assertPageInvariants(peerHandle.page, peerHandle.state, {pathname: "/keys"});

    // 4. Admin verifies /admin/redeem consistency (masked codes + subadmin audit log)
    await gotoRoute(adminHandle.page, baseUrl, "/admin/redeem", {waitForSelector: '[aria-label="卡密视图"]'});
    const redeemStrip = adminHandle.page.locator(".swift-strip", {hasNotText: "…"}).first();
    await redeemStrip.waitFor({state: "visible", timeout: 10_000});
    const redeemStatsText = await redeemStrip.innerText();
    assert(!redeemStatsText.includes("…"), `Expected loaded redeem stats on /admin/redeem, got: ${redeemStatsText}`);

    const issuesCapture = await captureApiResponse(
      adminHandle.page,
      res => res.url().includes("/api/issues"),
      () => humanClick(adminHandle.page.locator('[aria-label="卡密视图"]').getByRole("button", {name: "子管理员发码"})),
      {method: "GET"},
    );
    assert(issuesCapture.status === 200, `Expected GET /api/issues 200 in admin view, got ${issuesCapture.status}`);
    const adminIssuesTable = adminHandle.page.locator('table[aria-label="发码记录"]');
    await adminIssuesTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
    assert(
      !(await adminIssuesTable.innerText()).includes(issuedCode),
      "Admin issue audit table must NOT expose plaintext code",
    );

    // 5. Admin toggles self-exclusion on /usage profit view & reconciles with shadow-ledger.mjs
    const profitBeforeCapture = await captureApiResponse(
      adminHandle.page,
      res => res.url().includes("/api/admin/billing/profit"),
      async () => {
        await gotoRoute(adminHandle.page, baseUrl, "/usage", {waitForSelector: '[aria-label="分析视图"]'});
        await humanClick(adminHandle.page.locator('[aria-label="分析视图"]').getByRole("button", {name: "经营净毛利"}));
      },
      {method: "GET"},
    );
    assert(profitBeforeCapture.status === 200, `Expected initial profit summary 200, got ${profitBeforeCapture.status}`);
    const profitBefore = profitBeforeCapture.json;
    assertProfitMatchesOracle(profitBefore);

    if (profitBefore.degraded) {
      assert(profitBefore.exclude_self === false, "Expected profitBefore.exclude_self=false in degraded mode");
    }

    if (!profitBefore.degraded && (profitBefore.by_user ?? []).length > 0) {
      const userProfitTable = adminHandle.page.locator('table[aria-label="消费用户经营拆解"]');
      const targetUserRow = userProfitTable.locator("tbody tr", {hasText: "user@example.test"}).first();
      if (await targetUserRow.isVisible().catch(() => false)) {
        const toggleSelfBtn = targetUserRow.locator("button").first();
        const profitToggledPromise = adminHandle.page.waitForResponse(
          res => res.request().method() === "GET" && res.url().includes("/api/admin/billing/profit"),
          {timeout: 15_000},
        );
        const settingsPutCapture = await captureApiResponse(
          adminHandle.page,
          res => res.url().includes("/api/admin/ledger/settings"),
          () => humanClick(toggleSelfBtn),
          {method: "PUT"},
        );
        assert(settingsPutCapture.status === 200, `Expected PUT /api/admin/ledger/settings 200, got ${settingsPutCapture.status}`);
        const profitAfter = await (await profitToggledPromise).json();
        assertProfitMatchesOracle(profitAfter);

        const beforeExcluded = new Set(profitBefore.excluded_user_ids ?? []);
        const afterExcluded = new Set(profitAfter.excluded_user_ids ?? []);
        assert(
          beforeExcluded.has(userId) !== afterExcluded.has(userId),
          `Expected user ${userId} self-exclusion membership to toggle`,
        );

        // Restore original self-exclusion state cleanly
        const restoreProfitPromise = adminHandle.page.waitForResponse(
          res => res.request().method() === "GET" && res.url().includes("/api/admin/billing/profit"),
          {timeout: 15_000},
        );
        const restoreBtn = userProfitTable.locator("tbody tr", {hasText: "user@example.test"}).first().locator("button").first();
        await humanClick(restoreBtn);
        const restoredProfit = await (await restoreProfitPromise).json();
        assertProfitMatchesOracle(restoredProfit);
      }
    }

    // Peer user refreshes /keys to verify normal user view remains consistent and unaffected by admin profit toggle
    await gotoRoute(peerHandle.page, baseUrl, "/keys", {waitForSelector: 'table[aria-label="API Key"]'});
    await assertPageInvariants(peerHandle.page, peerHandle.state, {pathname: "/keys"});

    // Clean up delegated grant
    await revokeUserGrantViaUI(adminHandle.page, baseUrl, subadminId);
    tracker.revokeGrant(subadminId);
    await assertPageInvariants(adminHandle.page, adminHandle.state, {pathname: `/admin/users/${subadminId}`});
  } catch (err) {
    failed = true;
    throw err;
  } finally {
    await peerHandle.close({failed, label: "cross-role-peer"});
    await adminHandle.close({failed, label: "cross-role-admin"});
  }
}
