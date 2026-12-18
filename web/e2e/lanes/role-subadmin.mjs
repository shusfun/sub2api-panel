import {DEFAULT_BASE_URL, VIEWPORTS, loginViaUI} from "../core/browser-pool.mjs";
import {humanClick, humanFill} from "../core/human.mjs";
import {assertPageInvariants} from "../core/invariants.mjs";
import {ShadowGrantTracker} from "../core/shadow-ledger.mjs";
import {assert, captureApiResponse, gotoRoute, humanSelect, submitStepUpTotp} from "./_helpers.mjs";

/**
 * Find a user's numeric ID by searching their email on /admin/users.
 * @param {import("playwright-core").Page} adminPage
 * @param {string} baseUrl
 * @param {string} email
 * @returns {Promise<number>}
 */
export async function resolveUserIdByEmail(adminPage, baseUrl, email) {
  await gotoRoute(adminPage, baseUrl, "/admin/users", {waitForSelector: 'input[aria-label="搜索用户"]'});
  const searchInput = adminPage.locator('input[aria-label="搜索用户"]');
  await captureApiResponse(
    adminPage,
    res => res.url().includes("/api/admin/users") && res.url().includes("search="),
    () => humanFill(searchInput, email),
    {method: "GET"},
  );
  const usersTable = adminPage.locator('table[aria-label="用户列表"]');
  const matchingRow = usersTable.locator("tbody tr", {hasText: email}).first();
  await matchingRow.waitFor({state: "visible", timeout: 10_000});
  await humanClick(matchingRow);
  await adminPage.waitForURL(/\/admin\/users\/\d+/, {timeout: 10_000});
  const match = /\/admin\/users\/(\d+)/.exec(adminPage.url());
  assert(match, `Failed to resolve user ID from URL: ${adminPage.url()}`);
  return Number(match[1]);
}

/**
 * Configure delegated issuance grant for a user via Admin UI GrantEditor + TOTP step-up.
 * @param {import("playwright-core").Page} adminPage
 * @param {string} baseUrl
 * @param {number} userId
 * @param {{ invites: number, budgetUsd: string, amountsUsd: string[] }} spec
 */
export async function configureUserGrantViaUI(adminPage, baseUrl, userId, {invites, budgetUsd, amountsUsd}) {
  await gotoRoute(adminPage, baseUrl, `/admin/users/${userId}?tab=extras`, {
    waitForSelector: 'input[name="invites"]',
  });

  const invitesInput = adminPage.locator('input[name="invites"]');
  const budgetInput = adminPage.locator('input[name="budget"]');
  await humanFill(invitesInput, String(invites));
  await humanFill(budgetInput, String(budgetUsd));

  // Clear existing denomination tags and enter desired amounts
  const tagBox = adminPage.locator(".weir-tag-box").first();
  await tagBox.waitFor({state: "visible", timeout: 10_000});
  while ((await tagBox.locator('button[aria-label^="移除 "]').count()) > 0) {
    await humanClick(tagBox.locator('button[aria-label^="移除 "]').first());
  }

  const tagEntry = tagBox.locator("input.weir-tag-entry");
  for (const amount of amountsUsd) {
    await humanFill(tagEntry, String(amount), {verifyValue: false, blur: true});
    await tagBox.locator(".weir-tag-pill", {hasText: String(amount)}).waitFor({state: "visible", timeout: 5_000});
  }

  const saveGrantBtn = adminPage.getByRole("button", {name: "保存授权"});
  await humanClick(saveGrantBtn);

  const putCapture = await captureApiResponse(
    adminPage,
    res => res.url().includes(`/api/admin/grants/${userId}`),
    () => submitStepUpTotp(adminPage, "123456", /验证并保存/),
    {method: "PUT"},
  );
  assert(putCapture.status === 200, `Expected PUT /api/admin/grants/${userId} 200, got ${putCapture.status}`);
}

/**
 * Revoke delegated issuance grant via Admin UI GrantEditor ConfirmDialog.
 * @param {import("playwright-core").Page} adminPage
 * @param {string} baseUrl
 * @param {number} userId
 */
export async function revokeUserGrantViaUI(adminPage, baseUrl, userId) {
  await gotoRoute(adminPage, baseUrl, `/admin/users/${userId}?tab=extras`, {
    waitForSelector: 'button:has-text("撤销授权")',
  });
  const revokeBtn = adminPage.getByRole("button", {name: "撤销授权"});
  await humanClick(revokeBtn);

  const confirmDialog = adminPage.locator('.overlay[role="alertdialog"], .overlay[role="dialog"]').filter({hasText: "撤销发码授权"}).first();
  await confirmDialog.waitFor({state: "visible", timeout: 10_000});

  const delCapture = await captureApiResponse(
    adminPage,
    res => res.url().includes(`/api/admin/grants/${userId}`),
    () => humanClick(confirmDialog.getByRole("button", {name: "确认撤销"})),
    {method: "DELETE"},
  );
  assert(delCapture.status === 200, `Expected DELETE /api/admin/grants/${userId} 200, got ${delCapture.status}`);
  await confirmDialog.waitFor({state: "hidden", timeout: 10_000});
}

/**
 * Run the subadmin delegated code-issuance lifecycle lane.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runSubadminLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;
  const tracker = new ShadowGrantTracker();

  const adminHandle = await pool.createRoleContext("admin", {viewport: VIEWPORTS.desktop});
  const subHandle = await pool.createRoleContext("subadmin", {viewport: VIEWPORTS.desktop});
  let failed = false;

  try {
    // 1. Main admin configures grant for other@example.test
    await loginViaUI(adminHandle.page, {role: "admin", baseUrl});
    const subadminId = await resolveUserIdByEmail(adminHandle.page, baseUrl, "other@example.test");
    await configureUserGrantViaUI(adminHandle.page, baseUrl, subadminId, {
      invites: 2,
      budgetUsd: "30",
      amountsUsd: ["10", "20"],
    });
    tracker.setGrant(subadminId, {
      invites: 2,
      budgetCents: 3000,
      amountsCents: [1000, 2000],
    });
    await assertPageInvariants(adminHandle.page, adminHandle.state, {pathname: `/admin/users/${subadminId}`});

    // 2. Subadmin logs in within an independent BrowserContext and visits /keys?tab=codes
    await loginViaUI(subHandle.page, {role: "subadmin", baseUrl});
    const initialGrantCapture = await captureApiResponse(
      subHandle.page,
      res => res.url().endsWith("/api/grant") || res.url().includes("/api/grant?"),
      () => gotoRoute(subHandle.page, baseUrl, "/keys?tab=codes", {waitForSelector: ".obs-panel"}),
      {method: "GET"},
    );
    assert(initialGrantCapture.status === 200, `Expected GET /api/grant 200, got ${initialGrantCapture.status}`);
    tracker.assertGrantMatches(subadminId, initialGrantCapture.json);

    const codePanel = subHandle.page.locator(".obs-panel", {hasText: "授权发码工作区"}).first();
    await codePanel.waitFor({state: "visible", timeout: 10_000});

    // 3. Switch to balance mode, verify $30.00 budget, issue one $10.00 balance code
    const kindSelect = codePanel.locator('[data-slot="select"]').first();
    await humanSelect(kindSelect, /余额兑换码/);
    const panelTextBefore = await codePanel.innerText();
    assert(panelTextBefore.includes("$30.00"), `Expected subadmin remaining budget $30.00 in UI, got: ${panelTextBefore}`);
    const amountSelect = codePanel.locator('[data-slot="select"]').nth(1);
    await humanSelect(amountSelect, /\$10\.00/);

    const issueBtn = codePanel.getByRole("button", {name: /签发一张/});
    const issueCapture = await captureApiResponse(
      subHandle.page,
      res => res.url().endsWith("/api/issues") || res.url().includes("/api/issues?"),
      () => humanClick(issueBtn),
      {method: "POST"},
    );
    assert(issueCapture.status === 200 || issueCapture.status === 201, `Expected POST /api/issues success, got ${issueCapture.status}`);

    const reqBody = issueCapture.response.request().postDataJSON();
    const operationId = reqBody?.operation_id || `subadmin-issue-${Date.now()}`;
    const issuedCode = issueCapture.json?.code;
    assert(typeof issuedCode === "string" && issuedCode.length >= 8, `Expected plaintext issued code, got: ${JSON.stringify(issueCapture.json)}`);
    assert(!issuedCode.includes("*"), `Issued code must be plaintext on creation, got: ${issuedCode}`);

    tracker.reserveIssue({
      operation: operationId,
      actorId: subadminId,
      actorRole: "subadmin",
      kind: "balance",
      amountCents: 1000,
    });
    tracker.finishIssue({
      operation: operationId,
      state: "issued",
      code: issuedCode,
    });

    // Verify UI CopyValue displays the full plaintext code
    const copyResult = codePanel.locator(".copy-result", {hasText: "新签发的码"}).first();
    await copyResult.waitFor({state: "visible", timeout: 10_000});
    const shownCode = (await copyResult.locator("code").innerText()).trim();
    assert(shownCode === issuedCode, `UI plaintext code "${shownCode}" does not match API code "${issuedCode}"`);

    // 4. Reload /keys?tab=codes to verify quota reservation & masked history
    let refreshedGrant = null;
    let refreshedIssues = null;
    const grantWait = subHandle.page.waitForResponse(
      res => res.request().method() === "GET" && (res.url().endsWith("/api/grant") || res.url().includes("/api/grant?")),
      {timeout: 15_000},
    );
    const issuesWait = subHandle.page.waitForResponse(
      res => res.request().method() === "GET" && res.url().includes("/api/issues"),
      {timeout: 15_000},
    );
    await gotoRoute(subHandle.page, baseUrl, "/keys?tab=codes", {waitForSelector: 'table[aria-label="我的签发流水"]'});
    refreshedGrant = await (await grantWait).json();
    refreshedIssues = await (await issuesWait).json();

    tracker.assertGrantMatches(subadminId, refreshedGrant);
    const codePanelAfter = subHandle.page.locator(".obs-panel", {hasText: "授权发码工作区"}).first();
    await humanSelect(codePanelAfter.locator('[data-slot="select"]').first(), /余额兑换码/);
    const panelTextAfter = await codePanelAfter.innerText();
    assert(panelTextAfter.includes("$20.00"), `Expected updated remaining budget $20.00 after issuing $10.00, got: ${panelTextAfter}`);

    const historyTable = subHandle.page.locator('table[aria-label="我的签发流水"]');
    await historyTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
    const historyDomText = await historyTable.innerText();
    assert(!historyDomText.includes(issuedCode), "Issued plaintext code must NOT be exposed in history table");
    assert(!JSON.stringify(refreshedIssues).includes(issuedCode), "GET /api/issues history must NOT leak plaintext code");

    await assertPageInvariants(subHandle.page, subHandle.state, {pathname: "/keys"});

    // 5. Admin revokes grant and subadmin verifies zeroed quota
    await revokeUserGrantViaUI(adminHandle.page, baseUrl, subadminId);
    tracker.revokeGrant(subadminId);

    const revokedGrantCapture = await captureApiResponse(
      subHandle.page,
      res => res.url().endsWith("/api/grant") || res.url().includes("/api/grant?"),
      () => gotoRoute(subHandle.page, baseUrl, "/keys?tab=codes", {waitForSelector: ".obs-panel"}),
      {method: "GET"},
    );
    assert(revokedGrantCapture.status === 200, `Expected GET /api/grant 200 after revoke, got ${revokedGrantCapture.status}`);
    tracker.assertGrantMatches(subadminId, revokedGrantCapture.json);

    await subHandle.page.getByText("当前暂无可用发码授权额度。").waitFor({state: "visible", timeout: 10_000});
    await assertPageInvariants(subHandle.page, subHandle.state, {pathname: "/keys"});
  } catch (err) {
    failed = true;
    throw err;
  } finally {
    await subHandle.close({failed, label: "subadmin-context"});
    await adminHandle.close({failed, label: "subadmin-admin-context"});
  }
}
