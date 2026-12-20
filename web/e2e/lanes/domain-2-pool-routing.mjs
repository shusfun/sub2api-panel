import {DEFAULT_BASE_URL, VIEWPORTS} from "../core/browser-pool.mjs";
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
import {
  assert,
  captureApiResponse,
  checkNoTextOverlap,
  gotoRoute,
  humanSelect,
  scrollDialogAndAssert,
  waitForPageReady,
} from "./_helpers.mjs";

const MOBILE_VIEWPORT = Object.freeze({width: 375, height: 812});

async function holdButton(page, locator, holdMs = 1250) {
  await locator.waitFor({state: "visible", timeout: 10_000});
  const box = await locator.boundingBox();
  assert(box && box.width > 0 && box.height > 0, "Expected HoldButton bounding box");
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  // e2e-allow-wait: HoldButton requires >=1000ms continuous pointer-down hold before confirming critical delete
  await page.waitForTimeout(holdMs);
  await page.mouse.up();
}

async function assertMobileZeroOverflow(page, routeLabel) {
  await page.setViewportSize(MOBILE_VIEWPORT);
  await waitForPageReady(page);
  await checkHorizontalOverflow(page);
  await page.setViewportSize(VIEWPORTS.desktop);
  await waitForPageReady(page);
  assert(page.viewportSize()?.width === VIEWPORTS.desktop.width, `Failed to restore desktop viewport on ${routeLabel}`);
}

async function assertInspectorResizable(page, inspector) {
  const resizer = inspector.locator(".swift-inspector-resizer").first();
  await resizer.waitFor({state: "visible", timeout: 10_000});
  const beforeBox = await inspector.boundingBox();
  const handleBox = await resizer.boundingBox();
  assert(beforeBox && handleBox, "Inspector or resizer boundingBox missing");

  const startX = handleBox.x + handleBox.width / 2;
  const startY = handleBox.y + Math.min(120, handleBox.height / 2);
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX - 80, startY, {steps: 6});
  await page.mouse.up();

  const afterBox = await inspector.boundingBox();
  assert(afterBox && afterBox.width >= beforeBox.width + 40, `Expected Inspector width to grow after drag (before=${Math.round(beforeBox.width)}, after=${Math.round(afterBox?.width ?? 0)})`);

  // Double-click resizer to reset width back to default cleanly.
  const resetBox = await resizer.boundingBox();
  assert(resetBox, "Inspector resizer missing before reset double-click");
  await page.mouse.dblclick(resetBox.x + resetBox.width / 2, resetBox.y + Math.min(120, resetBox.height / 2));
}

async function assertDirtySubmitBlocked(page, scope, submitBtn, errorRe, label) {
  let sentMutation = false;
  const onReq = req => {
    const m = req.method().toUpperCase();
    if (m === "POST" || m === "PUT" || m === "PATCH") sentMutation = true;
  };
  page.on("request", onReq);
  try {
    await humanClick(submitBtn);
    const hasCustomError = await scope.getByText(errorRe).first().waitFor({state: "visible", timeout: 1500}).then(() => true).catch(() => false);
    if (!hasCustomError) {
      const invalidCount = await scope.locator(":invalid").count();
      assert(invalidCount > 0, `${label}: expected custom error matching ${errorRe} or native :invalid control after dirty submit`);
    }
    assert(!sentMutation, `${label}: dirty submit unexpectedly dispatched a mutating HTTP request`);
  } finally {
    page.off("request", onReq);
  }
}

async function assertNoRawNumericAccountIdInTable(tableLocator, label) {
  const bodyText = await tableLocator.locator("tbody").innerText();
  assert(!/(?:^|\s)账号\s*#\d+|(?<!\w)#\d{1,6}(?=\s|$)/.test(bodyText), `Unexpected raw numeric account ID in ${label}: ${bodyText.slice(0, 200)}`);
}

async function runAccountsCoverage(page, state, baseUrl) {
  await gotoRoute(page, baseUrl, "/admin/accounts", {waitForSelector: 'table[aria-label="上游账号"]'});
  const cardToggleCount = await page
    .locator('button:has-text("卡片视图"), button:has-text("卡片墙"), [aria-label*="视图切换"], .view-toggle')
    .count();
  assert(cardToggleCount === 0, `Expected pure high-density table on /admin/accounts without card toggle, found ${cardToggleCount}`);

  const accountsTable = page.locator('table[aria-label="上游账号"]');
  await accountsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
  await assertNoRawNumericAccountIdInTable(accountsTable, "/admin/accounts");
  await checkNoTextOverlap(page, 'table[aria-label="上游账号"]');

  // Verify ledger alert bell popup & Esc dismissal without raw account IDs.
  const bellTrigger = page.locator(".weir-bell-trigger").first();
  if (await bellTrigger.isVisible().catch(() => false)) {
    await humanClick(bellTrigger);
    const bellPopup = page.locator(".weir-bell-popup").first();
    await bellPopup.waitFor({state: "visible", timeout: 10_000});
    await bellPopup.locator(".weir-bell-skeleton").waitFor({state: "hidden", timeout: 10_000}).catch(() => {});
    await assertPageInvariants(page, state, {pathname: "/admin/accounts", forbidRawAccountId: true});
    await page.keyboard.press("Escape");
    await bellPopup.waitFor({state: "hidden", timeout: 10_000});
  }

  // Search filter persists to URL & survives reload.
  const searchInput = page.locator('input[aria-label="搜索上游账号"]');
  await humanFill(searchInput, "Demo");
  await page.waitForURL(/[?&]search=Demo/, {timeout: 10_000});
  await page.reload({waitUntil: "domcontentloaded"});
  await waitForPageReady(page);
  assert(/[?&]search=Demo/.test(page.url()), `Expected search=Demo after reload on /admin/accounts, got ${page.url()}`);
  assert((await page.locator('input[aria-label="搜索上游账号"]').inputValue()) === "Demo", "Search input did not restore Demo after reload");

  await assertMobileZeroOverflow(page, "/admin/accounts");
  await assertPageInvariants(page, state, {pathname: "/admin/accounts", forbidRawAccountId: true});

  // Navigate to account detail via row click.
  const demoRow = accountsTable.locator("tbody tr", {hasText: "Demo upstream"}).first();
  await demoRow.waitFor({state: "visible", timeout: 10_000});
  await humanClick(demoRow.locator("td:not(.swift-select-col)").first());
  await page.waitForURL(/\/admin\/accounts\/5/, {timeout: 10_000});
  await page.locator('[role="tablist"][aria-label="账号详情分页"]').waitFor({state: "visible", timeout: 10_000});
  await checkCleanSaveBar(page);

  // Unified scroll container check.
  const scrollMeta = await page.evaluate(() => {
    const el = document.querySelector(".workspace-content-grid");
    if (!el) return {found: false};
    const style = window.getComputedStyle(el);
    return {found: true, overflowY: style.overflowY, canScroll: el.scrollHeight > el.clientHeight};
  });
  assert(scrollMeta.found, "Expected .workspace-content-grid on /admin/accounts/5");
  assert(
    scrollMeta.overflowY === "auto" || scrollMeta.overflowY === "scroll",
    `Expected unified scrollable .workspace-content-grid, got overflowY=${scrollMeta.overflowY}`,
  );

  // SaveBar appears only when dirty, and reset restores clean state.
  const notesInput = page.locator(".field", {hasText: "运维备注"}).locator("input").first();
  const originalNotes = await notesInput.inputValue();
  await humanFill(notesInput, `${originalNotes} [dirty-check]`);
  const saveBar = page.locator(".weir-savebar").first();
  await saveBar.waitFor({state: "visible", timeout: 10_000});
  await humanClick(saveBar.getByRole("button", {name: "撤销改动"}));
  await saveBar.waitFor({state: "hidden", timeout: 10_000});
  assert((await notesInput.inputValue()) === originalNotes, "Expected reset to restore original account notes");
  await checkCleanSaveBar(page);

  // Dirty-value interception on negative multiplier.
  const multInput = page.locator(".field", {hasText: "账号成本倍率"}).locator("input").first();
  const originalMult = await multInput.inputValue();
  await humanFill(multInput, "-0.5");
  await saveBar.waitFor({state: "visible", timeout: 10_000});
  await assertDirtySubmitBlocked(
    page,
    page.locator("main.main-content"),
    saveBar.getByRole("button", {name: "保存账号配置"}),
    /倍率不能小于 0|请先修正标红字段/,
    "account negative multiplier",
  );
  await humanClick(saveBar.getByRole("button", {name: "撤销改动"}));
  await saveBar.waitFor({state: "hidden", timeout: 10_000});
  assert((await multInput.inputValue()) === originalMult, "Expected reset to restore original multiplier");

  // Back navigation hits SWR cache cleanly while preserving search=Demo.
  await assertBackNavigationNoReload(page, {
    backTrigger: page.getByRole("button", {name: "返回上游账号"}),
    listApiPattern: "**/api/admin/accounts*",
    readySelector: 'table[aria-label="上游账号"] tbody tr',
    expectedQuerySubstr: "search=Demo",
    slowMs: 700,
  });

  // Re-enter detail & verify tab URL persistence across hard reloads.
  await humanClick(accountsTable.locator("tbody tr", {hasText: "Demo upstream"}).first().locator("td:not(.swift-select-col)").first());
  await page.waitForURL(/\/admin\/accounts\/5/, {timeout: 10_000});
  await verifyTabReloadPersistence(page, "并发与防封", {expectedUrlPattern: /[?&]tab=guard/});
  await checkCleanSaveBar(page);
  await verifyTabReloadPersistence(page, "上游账本", {expectedUrlPattern: /[?&]tab=ledger/});
  await verifyTabReloadPersistence(page, "测活与探测", {expectedUrlPattern: /[?&]tab=probe/});
  await verifyTabReloadPersistence(page, "基础与接入", {expectedUrlPattern: /[?&]tab=config/});

  await assertMobileZeroOverflow(page, "/admin/accounts/5");
  await assertPageInvariants(page, state, {pathname: "/admin/accounts/5", expectCleanForm: true});
}

async function runGroupsCoverage(page, state, baseUrl) {
  await gotoRoute(page, baseUrl, "/admin/groups", {waitForSelector: 'table[aria-label="调度分组"]'});
  const groupsTable = page.locator('table[aria-label="调度分组"]');
  await groupsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});

  await page.setViewportSize(VIEWPORTS.compact);
  await checkHorizontalOverflow(page);
  await checkNoTextOverlap(page, 'table[aria-label="调度分组"]');
  await assertMobileZeroOverflow(page, "/admin/groups");

  // Create group dialog scroll + dirty validation + cancel.
  await humanClick(page.getByRole("button", {name: /新建分组/}));
  const createDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新建调度分组"}).first();
  await createDialog.waitFor({state: "visible", timeout: 10_000});
  await scrollDialogAndAssert(page, createDialog, {scrollTop: 200});
  await humanFill(createDialog.locator('input[name="name"]'), "   ");
  await humanFill(createDialog.locator('input[name="rate_multiplier"]'), "-1");
  await assertDirtySubmitBlocked(
    page,
    createDialog,
    createDialog.getByRole("button", {name: "创建分组"}),
    /请填写分组名称|大于等于 0/,
    "create group dirty submit",
  );
  await page.keyboard.press("Escape");
  await createDialog.waitFor({state: "hidden", timeout: 10_000});

  // Search persistence & detail navigation.
  await humanFill(page.locator('input[aria-label="搜索分组"]'), "Example");
  await page.waitForURL(/[?&]search=Example/, {timeout: 10_000});
  const exampleRow = groupsTable.locator("tbody tr", {hasText: "Example"}).first();
  await exampleRow.waitFor({state: "visible", timeout: 10_000});
  await humanClick(exampleRow.locator("td").first());
  await page.waitForURL(/\/admin\/groups\/8/, {timeout: 10_000});
  await page.locator('[role="tablist"][aria-label="分组详情分页"]').waitFor({state: "visible", timeout: 10_000});
  await checkCleanSaveBar(page);

  // Core form SaveBar dirty/reset check.
  const grpNameInput = page.locator(".field", {hasText: "分组名称"}).locator("input").first();
  const origGrpName = await grpNameInput.inputValue();
  await humanFill(grpNameInput, `${origGrpName}-tmp`);
  const grpSaveBar = page.locator(".weir-savebar").first();
  await grpSaveBar.waitFor({state: "visible", timeout: 10_000});
  await humanClick(grpSaveBar.getByRole("button", {name: "撤销改动"}));
  await grpSaveBar.waitFor({state: "hidden", timeout: 10_000});
  assert((await grpNameInput.inputValue()) === origGrpName, "Expected reset to restore original group name");

  // Back navigation from detail (before full browser reload) renders instantly from warm list cache and retains search=Example.
  await assertBackNavigationNoReload(page, {
    backTrigger: page.getByRole("button", {name: "返回分组列表"}),
    listApiPattern: "**/api/admin/groups*",
    readySelector: 'table[aria-label="调度分组"] tbody tr',
    expectedQuerySubstr: "search=Example",
    slowMs: 700,
  });

  // Re-enter detail to test tab reload persistence, ModelSelect popover z-index/Esc isolation & dirty price check.
  await humanClick(groupsTable.locator("tbody tr", {hasText: "Example"}).first().locator("td").first());
  await page.waitForURL(/\/admin\/groups\/8/, {timeout: 10_000});
  await page.locator('[role="tablist"][aria-label="分组详情分页"]').waitFor({state: "visible", timeout: 10_000});

  await verifyTabReloadPersistence(page, "白名单与模型定价", {expectedUrlPattern: /[?&]tab=models/});
  await checkCleanSaveBar(page);
  const modelTrigger = page.locator('[data-slot="form-section"]', {hasText: "组级模型定价覆写"}).locator(".weir-model-trigger").first();
  await modelTrigger.waitFor({state: "visible", timeout: 10_000});
  await humanClick(modelTrigger);
  const modelPopover = page.locator(".weir-model-popover").last();
  await modelPopover.waitFor({state: "visible", timeout: 10_000});
  await assertPopoverOnTop(page, modelPopover);
  await page.keyboard.press("Escape");
  await modelPopover.waitFor({state: "hidden", timeout: 10_000});

  await humanModelSelect(modelTrigger, "gpt", {search: "gpt"});
  await humanFill(page.locator(".field", {hasText: "输入 $/1M"}).locator("input").first(), "-5");
  await humanClick(page.getByRole("button", {name: "添加组级模型定价"}));
  await page.getByText(/大于等于 0 的数字/).first().waitFor({state: "visible", timeout: 5_000});

  await humanClick(page.getByRole("button", {name: "返回分组列表"}));
  await groupsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
  assert(page.url().includes("search=Example"), `Expected search=Example retained after back navigation, got ${page.url()}`);

  await assertPageInvariants(page, state, {pathname: "/admin/groups"});
}

async function runProxiesCoverage(page, state, baseUrl) {
  await gotoRoute(page, baseUrl, "/admin/proxies", {waitForSelector: 'table[aria-label="代理"]'});
  const proxiesTable = page.locator('table[aria-label="代理"]');
  await proxiesTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
  await checkNoTextOverlap(page, 'table[aria-label="代理"]');
  await assertMobileZeroOverflow(page, "/admin/proxies");

  // Filter protocol persists in URL & Select Esc isolation inside dialog.
  await humanSelect(page.locator('[aria-label="按协议筛选"]').first(), "SOCKS5");
  await page.waitForURL(/[?&]protocol=socks5/, {timeout: 10_000});
  await page.reload({waitUntil: "domcontentloaded"});
  await waitForPageReady(page);
  assert(/[?&]protocol=socks5/.test(page.url()), `Expected protocol=socks5 after reload, got ${page.url()}`);

  // Reset protocol filter to all.
  await humanSelect(page.locator('[aria-label="按协议筛选"]').first(), "全部协议");
  await page.waitForFunction(() => !location.search.includes("protocol="), undefined, {timeout: 10_000});

  // Open CreateProxyDialog, test dirty-value validation (empty name / port 0), Esc inside nested Select does NOT close dialog.
  await humanClick(page.getByRole("button", {name: /添加代理/}));
  const createDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "添加代理出口"}).first();
  await createDialog.waitFor({state: "visible", timeout: 10_000});
  await scrollDialogAndAssert(page, createDialog, {scrollTop: 200});

  const protoSelect = createDialog.locator(".field", {hasText: "协议"}).locator('[data-slot="select"]').first();
  await humanClick(protoSelect);
  const selectPopup = page.locator(".obs-select-popup").last();
  await selectPopup.waitFor({state: "visible", timeout: 10_000});
  await assertPopoverOnTop(page, selectPopup);
  await page.keyboard.press("Escape");
  await selectPopup.waitFor({state: "hidden", timeout: 10_000});
  assert(await createDialog.isVisible(), "Pressing Escape on nested Select popup must not close CreateProxyDialog");

  // Dirty-value validation: port 0 and whitespace name.
  await humanFill(createDialog.locator('input[name="name"]'), "   ");
  await humanFill(createDialog.locator('input[name="host"]'), "127.0.0.1");
  await humanFill(createDialog.locator('input[name="port"]'), "0");
  await assertDirtySubmitBlocked(
    page,
    createDialog,
    createDialog.getByRole("button", {name: "添加代理"}),
    /请填写节点名称|1–65535/,
    "create proxy dirty submit",
  );

  // Create a temporary proxy, verify CRUD lifecycle (create -> inspector URL -> edit -> test -> delete).
  const tempName = `E2E-Proxy-${Date.now().toString(36)}`;
  await humanFill(createDialog.locator('input[name="name"]'), tempName);
  await humanFill(createDialog.locator('input[name="host"]'), "127.0.0.1");
  await humanFill(createDialog.locator('input[name="port"]'), "18080");
  const createRes = await captureApiResponse(
    page,
    res => res.url().includes("/api/admin/proxies") && res.request().method() === "POST",
    () => humanClick(createDialog.getByRole("button", {name: "添加代理"})),
    {method: "POST"},
  );
  assert(createRes.status === 201 || createRes.status === 200, `Expected POST /api/admin/proxies 200/201, got ${createRes.status}`);
  await createDialog.waitFor({state: "hidden", timeout: 10_000});

  const inspector = page.locator("aside.swift-inspector").first();
  await inspector.waitFor({state: "visible", timeout: 10_000});
  await page.waitForURL(/\/admin\/proxies\/\d+/, {timeout: 10_000});
  await assertInspectorResizable(page, inspector);
  await checkCleanSaveBar(page);

  // Edit port to invalid 0 -> intercepted; edit name -> SaveBar appears -> save -> persisted.
  const portInput = inspector.locator(".field", {hasText: "端口"}).locator("input").first();
  await humanFill(portInput, "0");
  const saveBar = inspector.locator(".weir-savebar").first();
  await saveBar.waitFor({state: "visible", timeout: 10_000});
  await assertDirtySubmitBlocked(
    page,
    inspector,
    saveBar.getByRole("button", {name: "保存代理"}),
    /1–65535/,
    "proxy inspector port 0",
  );
  await humanClick(saveBar.getByRole("button", {name: "撤销改动"}));
  await saveBar.waitFor({state: "hidden", timeout: 10_000});

  const updatedName = `${tempName}-Edited`;
  await humanFill(inspector.locator(".field", {hasText: "名称"}).locator("input").first(), updatedName);
  await saveBar.waitFor({state: "visible", timeout: 10_000});
  const putRes = await captureApiResponse(
    page,
    res => /\/api\/admin\/proxies\/\d+$/.test(new URL(res.url()).pathname) && res.request().method() === "PUT",
    () => humanClick(saveBar.getByRole("button", {name: "保存代理"})),
    {method: "PUT"},
  );
  assert(putRes.status === 200, `Expected PUT /api/admin/proxies/:id 200, got ${putRes.status}`);
  await saveBar.waitFor({state: "hidden", timeout: 10_000});

  // Connectivity test button on row.
  const createdRow = proxiesTable.locator("tbody tr", {hasText: updatedName}).first();
  await createdRow.waitFor({state: "visible", timeout: 10_000});
  const testRes = await captureApiResponse(
    page,
    res => /\/api\/admin\/proxies\/\d+\/test$/.test(new URL(res.url()).pathname),
    () => humanClick(createdRow.getByRole("button", {name: `测试 ${updatedName}`})),
    {method: "POST"},
  );
  assert(testRes.status === 200, `Expected POST /api/admin/proxies/:id/test 200, got ${testRes.status}`);

  // Delete temporary proxy with confirmation dialog (clean up fixture).
  await humanClick(inspector.getByRole("button", {name: "删除代理"}));
  const confirmDel = page.locator('.overlay[role="alertdialog"], .overlay[role="dialog"]').filter({hasText: "删除代理节点"}).first();
  await confirmDel.waitFor({state: "visible", timeout: 10_000});
  const delRes = await captureApiResponse(
    page,
    res => /\/api\/admin\/proxies\/\d+$/.test(new URL(res.url()).pathname) && res.request().method() === "DELETE",
    () => humanClick(confirmDel.getByRole("button", {name: "删除"})),
    {method: "DELETE"},
  );
  assert(delRes.status === 200, `Expected DELETE /api/admin/proxies/:id 200, got ${delRes.status}`);
  await inspector.waitFor({state: "hidden", timeout: 10_000});
  await page.waitForURL(/\/admin\/proxies(?:\?|$)/, {timeout: 10_000});
  await assertPageInvariants(page, state, {pathname: "/admin/proxies"});
}

async function runChannelsCoverage(page, state, baseUrl) {
  await gotoRoute(page, baseUrl, "/admin/channels", {waitForSelector: 'table[aria-label="调价模板"]'});
  const channelsTable = page.locator('table[aria-label="调价模板"]');
  await channelsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
  await checkNoTextOverlap(page, 'table[aria-label="调价模板"]');
  await assertMobileZeroOverflow(page, "/admin/channels");

  // Search filter URL persistence.
  const searchInput = page.locator('input[aria-label="搜索调价模板"]');
  await humanFill(searchInput, "Enterprise");
  await page.waitForURL(/[?&]search=Enterprise/, {timeout: 10_000});
  await page.reload({waitUntil: "domcontentloaded"});
  await waitForPageReady(page);
  assert(/[?&]search=Enterprise/.test(page.url()), `Expected search=Enterprise after reload on /admin/channels, got ${page.url()}`);

  // Open channel inspector -> URL updates with inspect=ID -> check SaveBar & dirty pricing validation.
  await humanClick(channelsTable.locator("tbody tr").first().locator("td").first());
  const inspector = page.locator("aside.swift-inspector").first();
  await inspector.waitFor({state: "visible", timeout: 10_000});
  await page.waitForURL(/[?&]inspect=\d+/, {timeout: 10_000});
  await checkCleanSaveBar(page);
  await assertInspectorResizable(page, inspector);

  // Dirty pricing validation (negative price rejected before adding rule).
  await humanModelSelect(inspector.locator(".weir-model-trigger").first(), "gpt", {search: "gpt"});
  await humanFill(inspector.locator(".field", {hasText: "输入 $/1M"}).locator("input").first(), "-2");
  await humanClick(inspector.getByRole("button", {name: "加入规则列表"}));
  await inspector.getByText(/大于等于 0 的数字/).first().waitFor({state: "visible", timeout: 5_000});

  // Dirty template edit -> SaveBar appears -> reset restores clean state.
  const descInput = inspector.locator(".field", {hasText: "说明"}).locator("input").first();
  const origDesc = await descInput.inputValue();
  await humanFill(descInput, `${origDesc} [draft]`);
  const saveBar = inspector.locator(".weir-savebar").first();
  await saveBar.waitFor({state: "visible", timeout: 10_000});
  await humanClick(saveBar.getByRole("button", {name: "撤销改动"}));
  await saveBar.waitFor({state: "hidden", timeout: 10_000});
  assert((await descInput.inputValue()) === origDesc, "Expected reset to restore original channel description");

  await humanClick(inspector.getByRole("button", {name: "关闭检查器"}));
  await inspector.waitFor({state: "hidden", timeout: 10_000});
  await page.waitForFunction(() => !location.search.includes("inspect="), undefined, {timeout: 10_000});

  // Refresh echo check.
  const refreshCapture = await captureApiResponse(
    page,
    res => res.url().includes("/api/admin/channels") && res.request().method() === "GET",
    () => humanClick(page.getByRole("button", {name: "刷新"})),
    {method: "GET"},
  );
  assert(refreshCapture.status === 200, `Expected channels refresh 200, got ${refreshCapture.status}`);
  await assertPageInvariants(page, state, {pathname: "/admin/channels"});
}

async function runUpstreamRulesCoverage(page, state, baseUrl) {
  await gotoRoute(page, baseUrl, "/admin/upstream-rules", {waitForSelector: 'table[aria-label="错误透传规则"]'});
  const ruleTable = page.locator('table[aria-label="错误透传规则"]');
  await ruleTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
  await checkNoTextOverlap(page, 'table[aria-label="错误透传规则"]');
  await assertMobileZeroOverflow(page, "/admin/upstream-rules");

  // Passthrough rule dialog: dirty-value validation (empty name / missing match condition).
  await humanClick(page.getByRole("button", {name: /新建规则/}));
  const ruleDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新建错误透传规则"}).first();
  await ruleDialog.waitFor({state: "visible", timeout: 10_000});
  await scrollDialogAndAssert(page, ruleDialog, {scrollTop: 220});
  await humanFill(ruleDialog.locator(".field", {hasText: "规则名称"}).locator("input").first(), "   ");
  await humanClick(ruleDialog.getByRole("button", {name: "保存规则"}));
  await ruleDialog.getByText(/请填写规则名称/).first().waitFor({state: "visible", timeout: 5_000});

  const tempRuleName = `E2E-Rule-${Date.now().toString(36)}`;
  await humanFill(ruleDialog.locator(".field", {hasText: "规则名称"}).locator("input").first(), tempRuleName);
  await humanFill(ruleDialog.locator(".field", {hasText: "上游状态码"}).locator("input").first(), "999");
  await humanClick(ruleDialog.getByRole("button", {name: "保存规则"}));
  await ruleDialog.getByText(/100-599/).first().waitFor({state: "visible", timeout: 5_000});

  // Create -> toggle enable/disable -> edit -> delete.
  await humanFill(ruleDialog.locator(".field", {hasText: "上游状态码"}).locator("input").first(), "429, 503");
  const createRuleRes = await captureApiResponse(
    page,
    res => res.url().includes("/api/admin/error-passthrough-rules") && res.request().method() === "POST",
    () => humanClick(ruleDialog.getByRole("button", {name: "保存规则"})),
    {method: "POST"},
  );
  assert(createRuleRes.status === 201 || createRuleRes.status === 200, `Expected POST passthrough rule 200/201, got ${createRuleRes.status}`);
  await ruleDialog.waitFor({state: "hidden", timeout: 10_000});

  const tempRuleRow = ruleTable.locator("tbody tr", {hasText: tempRuleName}).first();
  await tempRuleRow.waitFor({state: "visible", timeout: 10_000});
  const toggleRes = await captureApiResponse(
    page,
    res => /\/api\/admin\/error-passthrough-rules\/\d+$/.test(new URL(res.url()).pathname) && res.request().method() === "PUT",
    () => humanClick(tempRuleRow.getByRole("button", {name: "停用"})),
    {method: "PUT"},
  );
  assert(toggleRes.status === 200, `Expected PUT passthrough toggle 200, got ${toggleRes.status}`);
  await tempRuleRow.getByRole("button", {name: "启用"}).waitFor({state: "visible", timeout: 10_000});

  await humanClick(tempRuleRow.getByRole("button", {name: "删除"}));
  const confirmRuleDel = page.locator('.overlay[role="alertdialog"], .overlay[role="dialog"]').filter({hasText: "删除错误透传规则"}).first();
  await confirmRuleDel.waitFor({state: "visible", timeout: 10_000});
  const delRuleRes = await captureApiResponse(
    page,
    res => /\/api\/admin\/error-passthrough-rules\/\d+$/.test(new URL(res.url()).pathname) && res.request().method() === "DELETE",
    () => holdButton(page, confirmRuleDel.getByRole("button", {name: /删除/})),
    {method: "DELETE"},
  );
  assert(delRuleRes.status === 200, `Expected DELETE passthrough rule 200, got ${delRuleRes.status}`);
  await confirmRuleDel.waitFor({state: "hidden", timeout: 10_000});

  // Switch to TLS Fingerprint Profiles view -> URL ?view=tls persists across reload!
  await humanClick(page.locator('[aria-label="上游规则视图"]').getByRole("button", {name: "TLS 指纹档案"}));
  await page.waitForURL(/[?&]view=tls/, {timeout: 10_000});
  await page.reload({waitUntil: "domcontentloaded"});
  await waitForPageReady(page);
  assert(/[?&]view=tls/.test(page.url()), `Expected ?view=tls after reload, got ${page.url()}`);

  const tlsTable = page.locator('table[aria-label="TLS 指纹档案"]');
  await tlsTable.locator("tbody tr").first().waitFor({state: "visible", timeout: 10_000});
  await checkNoTextOverlap(page, 'table[aria-label="TLS 指纹档案"]');
  await assertMobileZeroOverflow(page, "/admin/upstream-rules?view=tls");

  // TLS profile dialog: dirty-value validation + create + edit + delete.
  await humanClick(page.getByRole("button", {name: /新建档案/}));
  const tlsDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "新建 TLS 指纹档案"}).first();
  await tlsDialog.waitFor({state: "visible", timeout: 10_000});
  await scrollDialogAndAssert(page, tlsDialog, {scrollTop: 220});

  await humanFill(tlsDialog.locator(".field", {hasText: "档案名称"}).locator("input").first(), "   ");
  await humanClick(tlsDialog.getByRole("button", {name: "保存档案"}));
  await tlsDialog.getByText(/请填写档案名称/).first().waitFor({state: "visible", timeout: 5_000});

  const tempTlsName = `E2E-TLS-${Date.now().toString(36)}`;
  await humanFill(tlsDialog.locator(".field", {hasText: "档案名称"}).locator("input").first(), tempTlsName);
  await humanFill(tlsDialog.locator(".field", {hasText: "加密套件"}).locator("textarea").first(), "70000");
  await humanClick(tlsDialog.getByRole("button", {name: "保存档案"}));
  await tlsDialog.getByText(/0-65535/).first().waitFor({state: "visible", timeout: 5_000});

  await humanFill(tlsDialog.locator(".field", {hasText: "加密套件"}).locator("textarea").first(), "4865, 4866");
  const createTlsRes = await captureApiResponse(
    page,
    res => res.url().includes("/api/admin/tls-fingerprint-profiles") && res.request().method() === "POST",
    () => humanClick(tlsDialog.getByRole("button", {name: "保存档案"})),
    {method: "POST"},
  );
  assert(createTlsRes.status === 201 || createTlsRes.status === 200, `Expected POST TLS profile 200/201, got ${createTlsRes.status}`);
  await tlsDialog.waitFor({state: "hidden", timeout: 10_000});

  const tempTlsRow = tlsTable.locator("tbody tr", {hasText: tempTlsName}).first();
  await tempTlsRow.waitFor({state: "visible", timeout: 10_000});
  await humanClick(tempTlsRow.getByRole("button", {name: "删除"}));
  const confirmTlsDel = page.locator('.overlay[role="alertdialog"], .overlay[role="dialog"]').filter({hasText: "删除 TLS 指纹档案"}).first();
  await confirmTlsDel.waitFor({state: "visible", timeout: 10_000});
  const delTlsRes = await captureApiResponse(
    page,
    res => /\/api\/admin\/tls-fingerprint-profiles\/\d+$/.test(new URL(res.url()).pathname) && res.request().method() === "DELETE",
    () => holdButton(page, confirmTlsDel.getByRole("button", {name: /删除/})),
    {method: "DELETE"},
  );
  assert(delTlsRes.status === 200, `Expected DELETE TLS profile 200, got ${delTlsRes.status}`);
  await confirmTlsDel.waitFor({state: "hidden", timeout: 10_000});
  await assertPageInvariants(page, state, {pathname: "/admin/upstream-rules"});
}

/**
 * Run Domain 2 (Pool, Scheduling & Routing Control Plane) deep E2E lane.
 * Covers /admin/accounts(/:id), /admin/groups(/:id), /admin/proxies(/:id),
 * /admin/channels, and /admin/upstream-rules (passthrough & TLS profiles).
 *
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runDomain2PoolRoutingLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;

  await pool.withRoleContext(
    "admin",
    async handle => {
      const {page, state} = handle;
      await runAccountsCoverage(page, state, baseUrl);
      await runGroupsCoverage(page, state, baseUrl);
      await runProxiesCoverage(page, state, baseUrl);
      await runChannelsCoverage(page, state, baseUrl);
      await runUpstreamRulesCoverage(page, state, baseUrl);
    },
    {
      viewport: VIEWPORTS.desktop,
      login: true,
      label: "domain-2-pool-routing",
    },
  );
}
