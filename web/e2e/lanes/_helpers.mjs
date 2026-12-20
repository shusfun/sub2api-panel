import {humanClick, humanFill} from "../core/human.mjs";
import {assertControlsContained, assertPageInvariants, assertPopoverOnTop} from "../core/invariants.mjs";

const DEFAULT_TIMEOUT = 15_000;

/**
 * Simple assertion helper with clear contextual error messages.
 * @param {unknown} condition
 * @param {string} message
 */
export function assert(condition, message) {
  if (!condition) {
    throw new Error(`Assertion failed: ${message}`);
  }
}

/**
 * Resolve a full URL from baseUrl and path.
 * @param {string} baseUrl
 * @param {string} targetPath
 * @returns {string}
 */
export function buildUrl(baseUrl, targetPath) {
  return new URL(targetPath, baseUrl).toString();
}

/**
 * Navigate to a panel route and wait until initial DOM & loading skeletons settle.
 * @param {import("playwright-core").Page} page
 * @param {string} baseUrl
 * @param {string} targetPath
 * @param {{ timeout?: number, waitForSelector?: string }} [options]
 */
export async function gotoRoute(page, baseUrl, targetPath, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT;
  const url = buildUrl(baseUrl, targetPath);
  await page.goto(url, {waitUntil: "domcontentloaded", timeout});
  await waitForPageReady(page, timeout);
  if (options.waitForSelector) {
    await page.locator(options.waitForSelector).first().waitFor({state: "visible", timeout});
  }
}

/**
 * Wait for app shell / page skeleton placeholders to finish loading.
 * @param {import("playwright-core").Page} page
 * @param {number} [timeout]
 */
export async function waitForPageReady(page, timeout = DEFAULT_TIMEOUT) {
  await page.waitForFunction(
    () => {
      const root = document.querySelector("#root");
      if (!root || root.childElementCount === 0) return false;
      const loadingSkeletons = document.querySelectorAll(
        ".obs-page-skeleton, .obs-detail-skeleton, .obs-dashboard-skeleton, .obs-settings-skeleton, .obs-cards-skeleton, .obs-table-skeleton, .obs-form-skeleton, .obs-stats-skeleton",
      );
      return loadingSkeletons.length === 0;
    },
    undefined,
    {timeout},
  ).catch(() => {});
  await page.waitForLoadState("networkidle", {timeout: Math.min(timeout, 5_000)}).catch(() => {});
}

/**
 * Set panel theme ("light" | "dark") via localStorage and reload so ThemeControl applies it cleanly.
 * @param {import("playwright-core").Page} page
 * @param {"light" | "dark"} mode
 */
export async function applyTheme(page, mode) {
  const alreadyMatches = await page.evaluate(targetMode => {
    localStorage.setItem("panel-theme", targetMode);
    return document.documentElement.classList.contains("dark") === (targetMode === "dark");
  }, mode);
  if (!alreadyMatches) {
    await page.reload({waitUntil: "domcontentloaded"});
    await waitForPageReady(page);
  }
  await page.waitForFunction(
    expectedDark => document.documentElement.classList.contains("dark") === expectedDark,
    mode === "dark",
    {timeout: 5_000},
  );
}

/**
 * Wait for a JSON API response matching urlPredicate while executing triggerFn.
 * @param {import("playwright-core").Page} page
 * @param {string | RegExp | ((res: import("playwright-core").Response) => boolean)} matcher
 * @param {() => Promise<void>} triggerFn
 * @param {{ timeout?: number, method?: string }} [options]
 * @returns {Promise<{ response: import("playwright-core").Response, json: any, status: number }>}
 */
export async function captureApiResponse(page, matcher, triggerFn, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT;
  const wantMethod = options.method ? options.method.toUpperCase() : null;

  const predicate = res => {
    if (wantMethod && res.request().method().toUpperCase() !== wantMethod) {
      return false;
    }
    if (typeof matcher === "function") return matcher(res);
    if (matcher instanceof RegExp) return matcher.test(res.url());
    return res.url().includes(String(matcher));
  };

  const parsedPromise = page.waitForResponse(predicate, {timeout}).then(async response => {
    let json = null;
    try {
      json = await response.json();
    } catch {
      json = null;
    }
    return {response, json, status: response.status()};
  });
  // Attach noop catch while triggerFn runs so a trigger failure doesn't cause unhandledRejection.
  parsedPromise.catch(() => {});
  await triggerFn();
  return await parsedPromise;
}

/**
 * Recursively scan a JSON value for forbidden key names or regex value matches.
 * @param {unknown} value
 * @param {{ forbiddenKeys?: string[], forbiddenValuePatterns?: RegExp[] }} rules
 * @param {string} [prefix]
 * @returns {string[]}
 */
export function scanJsonLeaks(value, rules = {}, prefix = "$") {
  const forbiddenKeys = new Set(rules.forbiddenKeys ?? []);
  const patterns = rules.forbiddenValuePatterns ?? [];
  const hits = [];

  function walk(node, path) {
    if (hits.length >= 20 || node == null) return;
    if (typeof node === "string") {
      for (const re of patterns) {
        if (re.test(node)) {
          hits.push(`${path} matches ${re}`);
          break;
        }
      }
      return;
    }
    if (Array.isArray(node)) {
      for (let i = 0; i < node.length; i += 1) {
        walk(node[i], `${path}[${i}]`);
      }
      return;
    }
    if (typeof node === "object") {
      for (const [k, v] of Object.entries(node)) {
        const nextPath = `${path}.${k}`;
        if (forbiddenKeys.has(k) && v !== undefined && v !== null && v !== "" && (!Array.isArray(v) || v.length > 0)) {
          hits.push(`forbidden key "${k}" at ${nextPath}`);
        }
        walk(v, nextPath);
      }
    }
  }

  walk(value, prefix);
  return hits;
}

/**
 * Verify no two visible text/cell elements overlap horizontally or vertically within a container.
 * @param {import("playwright-core").Page} page
 * @param {string} [containerSelector]
 */
export async function checkNoTextOverlap(page, containerSelector = 'table[data-slot="table"]') {
  const overlaps = await page.evaluate(sel => {
    const container = document.querySelector(sel);
    if (!container) return [];
    const cells = [...container.querySelectorAll("th, td")].filter(el => {
      const style = window.getComputedStyle(el);
      const rect = el.getBoundingClientRect();
      return style.display !== "none" && style.visibility !== "hidden" && rect.width > 0 && rect.height > 0;
    });

    const hits = [];
    for (let i = 0; i < cells.length; i += 1) {
      const a = cells[i].getBoundingClientRect();
      for (let j = i + 1; j < cells.length; j += 1) {
        const b = cells[j].getBoundingClientRect();
        const overlapX = Math.min(a.right, b.right) - Math.max(a.left, b.left);
        const overlapY = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
        if (overlapX > 2 && overlapY > 2) {
          hits.push({
            a: (cells[i].textContent || "").trim().slice(0, 30),
            b: (cells[j].textContent || "").trim().slice(0, 30),
            overlapX: Math.round(overlapX),
            overlapY: Math.round(overlapY),
          });
          if (hits.length >= 5) return hits;
        }
      }
    }
    return hits;
  }, containerSelector);

  assert(overlaps.length === 0, `Detected overlapping cells in ${containerSelector}: ${JSON.stringify(overlaps)}`);
}

/**
 * Fill and confirm a StepUpDialog when prompted for 6-digit TOTP.
 * @param {import("playwright-core").Page} page
 * @param {string} totp
 * @param {string | RegExp} [confirmButtonName]
 */
export async function submitStepUpTotp(page, totp = "123456", confirmButtonName = /验证并保存|验证并继续|确认/) {
  const dialog = page.locator(".overlay[role='dialog']").last();
  await dialog.waitFor({state: "visible", timeout: DEFAULT_TIMEOUT});
  const confirmBtn = dialog.getByRole("button", {name: confirmButtonName}).first();
  await confirmBtn.waitFor({state: "visible", timeout: DEFAULT_TIMEOUT});
  const otpInput = dialog.locator("input").first();
  if (await otpInput.isVisible().catch(() => false)) {
    await humanFill(otpInput, totp);
  }
  await humanClick(confirmBtn);
  await confirmBtn.waitFor({state: "hidden", timeout: DEFAULT_TIMEOUT});
}

/**
 * Open a custom @/ui <Select> popover trigger and choose the matching option.
 * @param {import("playwright-core").Locator} triggerLocator
 * @param {string | RegExp} optionMatcher
 * @param {{ timeout?: number }} [options]
 */
export async function humanSelect(triggerLocator, optionMatcher, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT;
  const page = triggerLocator.page();
  await humanClick(triggerLocator, {timeout});
  const popup = page.locator(".obs-select-popup").last();
  await popup.waitFor({state: "visible", timeout});
  await assertPopoverOnTop(page, popup, {timeout});
  const listbox = popup.locator('[role="listbox"]').first();
  await listbox.waitFor({state: "visible", timeout});
  const option = listbox.locator('[role="option"]').filter({hasText: optionMatcher}).first();
  await humanClick(option, {timeout});
  await popup.waitFor({state: "hidden", timeout});
}

/**
 * Scroll a dialog's .overlay-body (when vertically scrollable) and assert trigger controls remain contained.
 * @param {import("playwright-core").Page} page
 * @param {import("playwright-core").Locator} dialogLocator
 * @param {{ scrollTop?: number, tolerancePx?: number }} [options]
 */
export async function scrollDialogAndAssert(page, dialogLocator, options = {}) {
  const scrollTop = options.scrollTop ?? 200;
  await dialogLocator.evaluate(async (dialogEl, targetScrollTop) => {
    const body = dialogEl.querySelector(".overlay-body");
    if (!body || body.scrollHeight <= body.clientHeight) {
      return;
    }
    const maxScroll = body.scrollHeight - body.clientHeight;
    body.scrollTop = Math.min(targetScrollTop, maxScroll);
    await new Promise(resolve => requestAnimationFrame(() => resolve()));
  }, scrollTop);
  await assertControlsContained(page, {tolerancePx: options.tolerancePx});
}

/**
 * Navigate to a route and run standard page invariants.
 * @param {import("playwright-core").Page} page
 * @param {ReturnType<import("../core/browser-pool.mjs").createContextState>} state
 * @param {string} baseUrl
 * @param {string} targetPath
 * @param {Parameters<typeof assertPageInvariants>[2] & { waitForSelector?: string }} [opts]
 */
export async function visitAndAssert(page, state, baseUrl, targetPath, opts = {}) {
  await gotoRoute(page, baseUrl, targetPath, {waitForSelector: opts.waitForSelector});
  await assertPageInvariants(page, state, {
    pathname: new URL(targetPath, baseUrl).pathname,
    ...opts,
  });
}
