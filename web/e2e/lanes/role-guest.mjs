import {DEFAULT_BASE_URL, VIEWPORTS} from "../core/browser-pool.mjs";
import {humanClick, humanFill} from "../core/human.mjs";
import {assertPageInvariants, checkLoginCanvasFree, findVisibleCurrencyViolations} from "../core/invariants.mjs";
import {applyTheme, assert, captureApiResponse, gotoRoute, scanJsonLeaks} from "./_helpers.mjs";

const PUBLIC_PATROL_LEAK_RULES = {
  forbiddenKeys: [
    "routed_account_name",
    "routed_account_id",
    "account_breakdown",
    "base_url",
    "endpoint",
    "upstream_url",
    "api_key",
    "probe_key",
    "credentials",
  ],
  forbiddenValuePatterns: [
    /^https?:\/\//i,
    /\bsk-[a-zA-Z0-9_-]{8,}/,
  ],
};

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

  // 5. /patrol (topbar back-to-home arrow + zero leak in /api/patrol/public)
  const patrolCapture = await captureApiResponse(
    page,
    res => res.url().includes("/api/patrol/public") && !res.url().includes("/runs/"),
    () => gotoRoute(page, baseUrl, "/patrol", {waitForSelector: ".patrol-section-surface, .public-shell"}),
    {method: "GET"},
  );
  assert(patrolCapture.status === 200, `Expected /api/patrol/public HTTP 200, got ${patrolCapture.status}`);
  assert(patrolCapture.json && typeof patrolCapture.json === "object", "Expected JSON object from /api/patrol/public");

  const leakHits = scanJsonLeaks(patrolCapture.json, PUBLIC_PATROL_LEAK_RULES);
  assert(leakHits.length === 0, `Public patrol response leaked sensitive fields: ${leakHits.join("; ")}`);

  const backHomeBtn = page.getByRole("button", {name: /返回首页/}).first();
  await backHomeBtn.waitFor({state: "visible", timeout: 10_000});
  assert((await backHomeBtn.locator("svg").count()) > 0, "Expected back-to-home arrow SVG icon in /patrol topbar");
  await assertPageInvariants(page, state, {pathname: "/patrol"});

  // 6. /key-usage
  await gotoRoute(page, baseUrl, "/key-usage", {waitForSelector: 'button[type="submit"]'});
  await assertPageInvariants(page, state, {pathname: "/key-usage"});

  // 7. /model-plaza (0 US$)
  await gotoRoute(page, baseUrl, "/model-plaza", {waitForSelector: ".public-shell, .auth-card"});
  await findVisibleCurrencyViolations(page);
  await assertPageInvariants(page, state, {pathname: "/model-plaza"});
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
