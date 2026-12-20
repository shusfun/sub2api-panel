import {DEFAULT_BASE_URL, VIEWPORTS} from "../core/browser-pool.mjs";
import {humanClick, humanFill} from "../core/human.mjs";
import {assertPageInvariants, checkLoginCanvasFree} from "../core/invariants.mjs";
import {applyTheme, assert, gotoRoute} from "./_helpers.mjs";

async function runGuestPass(handle, {baseUrl, theme, verifyInteractive}) {
  const {page, state} = handle;

  // 1. Public home /
  await gotoRoute(page, baseUrl, "/");
  await applyTheme(page, theme);
  await page.locator(".public-shell, main").first().waitFor({state: "visible", timeout: 15_000});
  await assertPageInvariants(page, state, {pathname: "/"});

  // 2. /login (0 <canvas> + wrong password inline error on interactive pass)
  await gotoRoute(page, baseUrl, "/login", {waitForSelector: '.login-form input[name="email"]'});
  await checkLoginCanvasFree(page, {pathname: "/login"});
  assert((await page.locator("canvas").count()) === 0, "Expected 0 <canvas> on /login");

  if (verifyInteractive) {
    state.addAllowedErrors({status: [400, 401], urlPattern: "/api/session/login", method: "POST"});
    await humanFill(page.locator('.login-form input[name="email"]'), "user@example.test");
    await humanFill(page.locator('.login-form input[name="password"]'), "wrong-password-e2e");
    const agreement = page.locator('.login-form input[name="agreement"]');
    if (await agreement.isVisible().catch(() => false)) {
      if (!(await agreement.isChecked())) {
        await humanClick(agreement);
      }
    }
    await humanClick(page.locator('.login-form button[type="submit"]'));
    const errorAlert = page.locator('.login-form [role="alert"], .login-form .feedback[data-tone="error"]').first();
    await errorAlert.waitFor({state: "visible", timeout: 10_000});
    const errorText = (await errorAlert.innerText()).trim();
    assert(errorText.length > 0, "Expected non-empty inline error alert after wrong password login");
    await checkLoginCanvasFree(page, {pathname: "/login"});
  }
  await assertPageInvariants(page, state, {pathname: "/login"});

  // 3. /register
  await gotoRoute(page, baseUrl, "/register", {waitForSelector: ".auth-card h1"});
  await assertPageInvariants(page, state, {pathname: "/register"});

  // 4. /forgot-password
  await gotoRoute(page, baseUrl, "/forgot-password", {waitForSelector: ".auth-card h1"});
  await assertPageInvariants(page, state, {pathname: "/forgot-password"});
}

/**
 * Run the guest role E2E lane across 1440x900 light mode and 1280x800 dark mode.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runGuestLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;

  await pool.withRoleContext(
    "guest",
    async handle => {
      await runGuestPass(handle, {baseUrl, theme: "light", verifyInteractive: true});
    },
    {viewport: VIEWPORTS.desktop, label: "guest-1440x900-light"},
  );

  await pool.withRoleContext(
    "guest",
    async handle => {
      await runGuestPass(handle, {baseUrl, theme: "dark", verifyInteractive: false});
    },
    {viewport: VIEWPORTS.compact, label: "guest-1280x800-dark"},
  );
}
