import {DEFAULT_BASE_URL, VIEWPORTS} from "../core/browser-pool.mjs";
import {assertPageInvariants} from "../core/invariants.mjs";
import {assert, gotoRoute} from "./_helpers.mjs";

/**
 * Verify non-admin accounts are denied access to console routes and admin APIs.
 * @param {ReturnType<import("../core/browser-pool.mjs").createBrowserPool>} pool
 * @param {{ baseUrl?: string }} [options]
 */
export async function runUserLane(pool, options = {}) {
  const baseUrl = options.baseUrl ?? pool.baseUrl ?? DEFAULT_BASE_URL;

  await pool.withRoleContext(
    "user",
    async handle => {
      const {page, state} = handle;

      for (const adminPath of ["/admin/ops", "/admin/accounts", "/admin/settings", "/usage", "/channels/status"]) {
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
