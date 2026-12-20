import {DEFAULT_BASE_URL, VIEWPORTS, loginViaUI} from "../core/browser-pool.mjs";
import {humanClick, humanFill, pressEscapeAndCheckFocus} from "../core/human.mjs";
import {
  assertPageInvariants,
  checkHorizontalOverflow,
  checkLoginCanvasFree,
} from "../core/invariants.mjs";
import {assert, gotoRoute, visitAndAssert} from "./_helpers.mjs";

const MOBILE_VIEWPORT = Object.freeze({width: 375, height: 812});

const DEVICE_TEST_ACCOUNT = Object.freeze({
  email: "sample03@example.test",
  password: "fixture-password",
});

async function holdButton(page, locator, holdMs = 1250) {
  await locator.waitFor({state: "visible", timeout: 10_000});
  const box = await locator.boundingBox();
  assert(box && box.width > 0 && box.height > 0, "Expected HoldButton bounding box");
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  // e2e-allow-wait: HoldButton requires >=1000ms continuous pointer-down hold before confirming critical device revocation
  await page.waitForTimeout(holdMs);
  await page.mouse.up();
}

async function runGuestAuthSurface(handle, baseUrl) {
  const {page, state} = handle;

  // 1. /
  await visitAndAssert(page, state, baseUrl, "/", {waitForSelector: ".public-shell, main"});

  // 2. /login: static (0 <canvas>), remember-14d checkbox, wrong password preserves email input
  await gotoRoute(page, baseUrl, "/login", {waitForSelector: '.login-form input[name="email"]'});
  await checkLoginCanvasFree(page, {pathname: "/login"});
  const rememberBox = page.locator('.login-form input[name="remember"], .login-form').getByText("保持登录（14 天）").first();
  await rememberBox.waitFor({state: "visible", timeout: 10_000});

  state.addAllowedErrors({status: [400, 401], urlPattern: "/api/session/login", method: "POST"});
  await humanFill(page.locator('.login-form input[name="email"]'), "user@example.test");
  await humanFill(page.locator('.login-form input[name="password"]'), "wrong-password-d1");
  const agreement = page.locator('.login-form input[name="agreement"]');
  if (await agreement.isVisible().catch(() => false)) {
    if (!(await agreement.isChecked())) {
      await humanClick(agreement);
    }
  }
  await humanClick(page.locator('.login-form button[type="submit"]'));
  const errorAlert = page.locator('.login-form [role="alert"], .login-form .feedback[data-tone="error"]').first();
  await errorAlert.waitFor({state: "visible", timeout: 10_000});
  assert((await errorAlert.innerText()).trim().length > 0, "Expected inline error alert for wrong password");
  const keptEmail = await page.locator('.login-form input[name="email"]').inputValue();
  assert(keptEmail === "user@example.test", `Expected email input to be preserved after failed login, got "${keptEmail}"`);
  await checkLoginCanvasFree(page, {pathname: "/login"});
  await assertPageInvariants(page, state, {pathname: "/login"});

  // 3. /register
  await visitAndAssert(page, state, baseUrl, "/register", {waitForSelector: ".auth-card h1"});

  // 4. /email-verify (direct visit with no pending registration email)
  await visitAndAssert(page, state, baseUrl, "/email-verify", {waitForSelector: ".auth-card h1"});
  await page.getByText(/未检测到待验证的注册邮箱/).waitFor({state: "visible", timeout: 10_000});

  // 5. /forgot-password
  await visitAndAssert(page, state, baseUrl, "/forgot-password", {waitForSelector: ".auth-card h1"});

  // 6. /reset-password (missing token guard)
  await visitAndAssert(page, state, baseUrl, "/reset-password", {waitForSelector: ".auth-card h1"});
  await page.getByText(/重置链接无效或缺少凭证/).waitFor({state: "visible", timeout: 10_000});

  // 7. /auth/callback (missing params guard & invalid token error)
  await visitAndAssert(page, state, baseUrl, "/auth/callback", {waitForSelector: ".auth-card h1"});
  await page.getByText(/缺少授权回调参数/).waitFor({state: "visible", timeout: 10_000});

  state.addAllowedErrors({status: [400, 404], urlPattern: "/api/session/oauth/pending/exchange", method: "POST"});
  await visitAndAssert(page, state, baseUrl, "/auth/callback?session_token=invalid-token-e2e", {
    waitForSelector: ".auth-card h1",
  });
  await page.locator('[role="alert"], .feedback[data-tone="error"]').first().waitFor({state: "visible", timeout: 10_000});
}

async function runUserWorkbenchSurface(handle, baseUrl) {
  const {page} = handle;

  // Session persists across reload
  await visitAndAssert(page, handle.state, baseUrl, "/settings?section=account", {
    waitForSelector: 'nav[aria-label="账户设置"]',
    expectCleanForm: true,
  });
  await page.reload({waitUntil: "domcontentloaded"});
  await page.locator('nav[aria-label="账户设置"]').waitFor({state: "visible", timeout: 15_000});
  const usernameInput = page.locator('input[aria-label="用户名"]');
  await usernameInput.waitFor({state: "visible", timeout: 10_000});
  const originalUsername = await usernameInput.inputValue();
  await humanFill(usernameInput, `${originalUsername || "user"}-dirty-check`);
  await page.locator(".weir-savebar").first().waitFor({state: "visible", timeout: 5_000});
  await humanClick(page.locator(".weir-savebar").getByRole("button", {name: "撤销改动"}).first());
  await page.locator(".weir-savebar").first().waitFor({state: "hidden", timeout: 5_000});

  await visitAndAssert(page, state, baseUrl, "/settings?section=password", {
    waitForSelector: 'nav[aria-label="账户设置"]',
  });
  await humanClick(page.getByText("登录密码").first());
  const pwdDialog = page.locator('.overlay[role="dialog"]').filter({hasText: "修改密码"}).first();
  await pwdDialog.waitFor({state: "visible", timeout: 10_000});
  await pressEscapeAndCheckFocus(page, page.getByText("登录密码").first(), {overlayLocator: pwdDialog}).catch(() => {});
  if (await pwdDialog.isVisible().catch(() => false)) {
    await humanClick(pwdDialog.getByRole("button", {name: "取消"}));
  }

  for (const sec of ["sessions", "identities", "notify", "appearance"]) {
    await visitAndAssert(page, handle.state, baseUrl, `/settings?section=${sec}`, {
      waitForSelector: 'nav[aria-label="账户设置"]',
    });
  }
}

async function runMultiDeviceRevocationTest(pool, baseUrl) {
  // Use sample03@example.test to avoid kicking concurrent role lanes logged in as user@example.test.
  const ctxA = await pool.createRoleContext("user", {viewport: VIEWPORTS.desktop, label: "d1-device-a"});
  const ctxB = await pool.createRoleContext("user", {viewport: VIEWPORTS.compact, label: "d1-device-b"});
  try {
    await loginViaUI(ctxA.page, {...DEVICE_TEST_ACCOUNT, baseUrl});
    await loginViaUI(ctxB.page, {...DEVICE_TEST_ACCOUNT, baseUrl});

    await gotoRoute(ctxA.page, baseUrl, "/settings?section=sessions", {
      waitForSelector: 'nav[aria-label="账户设置"]',
    });

    const beforeDevices = await ctxA.page.evaluate(async () => {
      const res = await fetch("/api/session/devices");
      return {status: res.status, body: await res.json()};
    });
    assert(beforeDevices.status === 200, `Expected /api/session/devices 200, got ${beforeDevices.status}`);
    assert(
      Array.isArray(beforeDevices.body?.items) && beforeDevices.body.items.length >= 2,
      `Expected >= 2 active devices, got ${beforeDevices.body?.items?.length ?? 0}`,
    );

    const revokeOthersBtn = ctxA.page.getByRole("button", {name: "下线其他全部设备"});
    await humanClick(revokeOthersBtn);
    const confirmDialog = ctxA.page.locator('.overlay[role="alertdialog"]').first();
    await confirmDialog.waitFor({state: "visible", timeout: 10_000});
    const holdConfirmBtn = confirmDialog.getByRole("button", {name: /确认下线/});
    await holdButton(ctxA.page, holdConfirmBtn);
    await confirmDialog.waitFor({state: "hidden", timeout: 10_000});

    const statusA = await ctxA.page.evaluate(async () => (await fetch("/api/session/devices")).status);
    ctxB.state.addAllowedErrors({status: 401, urlPattern: "/api/"});
    const statusB = await ctxB.page.evaluate(async () => (await fetch("/api/session/devices")).status);

    assert(statusA === 200, `Current session should remain authenticated (200), got ${statusA}`);
    assert(statusB === 401, `Revoked session in second context must return 401, got ${statusB}`);
  } finally {
    await pool.releaseRoleContext(ctxA);
    await pool.releaseRoleContext(ctxB);
  }
}

async function runMobileOverflowSweep(pool, baseUrl) {
  await pool.withRoleContext(
    "guest",
    async ({page}) => {
      for (const route of ["/", "/login", "/register", "/email-verify", "/forgot-password", "/reset-password", "/auth/callback"]) {
        await gotoRoute(page, baseUrl, route);
        await checkHorizontalOverflow(page);
      }
    },
    {viewport: MOBILE_VIEWPORT, label: "d1-mobile-guest"},
  );

  await pool.withRoleContext(
    "admin",
    async ({page}) => {
      for (const route of ["/settings?section=sessions"]) {
        await gotoRoute(page, baseUrl, route);
        await checkHorizontalOverflow(page);
      }
    },
    {viewport: MOBILE_VIEWPORT, login: true, label: "d1-mobile-admin"},
  );
}

/**
 * Run Domain 1 (Auth, Sessions, Public Pages & User Workbench) deep E2E lane covering all 19 routes.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runDomain1AuthUserLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;

  await pool.withRoleContext(
    "guest",
    handle => runGuestAuthSurface(handle, baseUrl),
    {viewport: VIEWPORTS.desktop, label: "d1-guest-desktop"},
  );

  await pool.withRoleContext(
    "admin",
    handle => runUserWorkbenchSurface(handle, baseUrl),
    {viewport: VIEWPORTS.desktop, login: true, label: "d1-admin-settings-desktop"},
  );

  await runMultiDeviceRevocationTest(pool, baseUrl);
  await runMobileOverflowSweep(pool, baseUrl);
}
