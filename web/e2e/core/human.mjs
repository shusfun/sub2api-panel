const DEFAULT_TIMEOUT_MS = 10_000;

/**
 * Wait for a locator to become visible and enabled, then perform a genuine user click.
 * @param {import("playwright-core").Locator} locator
 * @param {{ timeout?: number, position?: { x: number, y: number }, button?: "left" | "right" | "middle" }} [options]
 */
export async function humanClick(locator, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT_MS;
  await locator.waitFor({state: "visible", timeout});
  const enabled = await locator.isEnabled({timeout});
  if (!enabled) {
    throw new Error("humanClick: target locator is disabled and cannot be clicked");
  }
  await locator.scrollIntoViewIfNeeded({timeout});
  const box = await locator.boundingBox();
  if (!box || box.width <= 0 || box.height <= 0) {
    throw new Error("humanClick: target locator has zero bounding box");
  }
  await locator.click({
    timeout,
    position: options.position,
    button: options.button,
  });
}

/**
 * Focus an input, clear any existing content, type each character with real keyboard events, and blur.
 * @param {import("playwright-core").Locator} locator
 * @param {string | number} value
 * @param {{ timeout?: number, delay?: number, blur?: boolean, verifyValue?: boolean }} [options]
 */
export async function humanFill(locator, value, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT_MS;
  const text = String(value ?? "");
  await locator.waitFor({state: "visible", timeout});
  const editable = await locator.isEditable({timeout});
  if (!editable) {
    throw new Error("humanFill: target locator is not editable");
  }
  await locator.scrollIntoViewIfNeeded({timeout});
  await locator.click({timeout});
  const currentValue = await locator.inputValue({timeout});
  if (currentValue.length > 0) {
    await locator.press("ControlOrMeta+a", {timeout});
    await locator.press("Backspace", {timeout});
  }
  if (text.length > 0) {
    await locator.pressSequentially(text, {delay: options.delay ?? 12, timeout});
  }
  if (options.blur !== false) {
    await locator.blur({timeout});
  }
  if (options.verifyValue !== false) {
    const actual = await locator.inputValue({timeout});
    if (actual !== text) {
      throw new Error(`humanFill: expected input value ${JSON.stringify(text)}, got ${JSON.stringify(actual)}`);
    }
  }
}

/**
 * Perform two rapid real clicks to verify anti-double-submit and inflight lock behavior.
 * @param {import("playwright-core").Locator} locator
 * @param {{ page?: import("playwright-core").Page, urlPattern?: string | RegExp | ((url: string) => boolean), timeout?: number, delayMs?: number, maxRequests?: number, assertSingleRequest?: boolean }} [options]
 * @returns {Promise<{ requestCount: number, requests: Array<{ url: string, method: string }>, secondClickBlockedByDisabled: boolean }>}
 */
export async function rapidDoubleClick(locator, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT_MS;
  await locator.waitFor({state: "visible", timeout});
  if (!(await locator.isEnabled({timeout}))) {
    throw new Error("rapidDoubleClick: target locator is initially disabled");
  }
  await locator.scrollIntoViewIfNeeded({timeout});

  const matchedRequests = [];
  const page = options.page ?? locator.page();
  const matcher = toUrlPredicate(options.urlPattern);
  const onRequest = req => {
    if (!matcher || matcher(req.url())) {
      matchedRequests.push({url: req.url(), method: req.method()});
    }
  };
  if (options.urlPattern) {
    page.on("request", onRequest);
  }

  let secondClickBlockedByDisabled = false;
  try {
    await locator.click({timeout});
    const stillEnabled = await locator.isEnabled().catch(() => false);
    if (!stillEnabled) {
      secondClickBlockedByDisabled = true;
    } else {
      try {
        await locator.click({timeout: options.delayMs ?? 250});
      } catch {
        secondClickBlockedByDisabled = !(await locator.isEnabled().catch(() => false));
      }
    }
  } finally {
    if (options.urlPattern) {
      page.off("request", onRequest);
    }
  }

  const maxRequests = options.maxRequests ?? 1;
  if (options.urlPattern && options.assertSingleRequest !== false && matchedRequests.length > maxRequests) {
    throw new Error(
      `rapidDoubleClick: expected at most ${maxRequests} matching request(s), observed ${matchedRequests.length}`,
    );
  }

  return {
    requestCount: matchedRequests.length,
    requests: matchedRequests,
    secondClickBlockedByDisabled,
  };
}

/**
 * Delay matching network requests via page.route to verify race-condition safety on tab/page switches.
 * Uses Node setTimeout inside route interception without page.waitForTimeout.
 * @template T
 * @param {import("playwright-core").Page} page
 * @param {string | RegExp | ((url: URL) => boolean)} urlPattern
 * @param {number} delayMs
 * @param {(controls: { getInterceptedCount: () => number, releaseAll: () => void }) => Promise<T>} fn
 * @returns {Promise<T>}
 */
export async function withSlowNetwork(page, urlPattern, delayMs, fn) {
  let interceptedCount = 0;
  let released = false;
  const waiters = new Set();

  const waitDelay = () => new Promise(resolve => {
    if (released || delayMs <= 0) {
      resolve();
      return;
    }
    const entry = {};
    // e2e-allow-wait: simulate slow network latency inside page.route
    const timer = setTimeout(() => {
      waiters.delete(entry);
      resolve();
    }, delayMs);
    entry.release = () => {
      clearTimeout(timer);
      waiters.delete(entry);
      resolve();
    };
    waiters.add(entry);
  });

  const handler = async route => {
    interceptedCount += 1;
    await waitDelay();
    try {
      await route.continue();
    } catch {
      // Route may already be aborted or page closed while testing fast navigation races.
    }
  };

  await page.route(urlPattern, handler);
  try {
    return await fn({
      getInterceptedCount: () => interceptedCount,
      releaseAll: () => {
        released = true;
        for (const entry of [...waiters]) entry.release();
      },
    });
  } finally {
    released = true;
    for (const entry of [...waiters]) entry.release();
    await page.unroute(urlPattern, handler).catch(() => {});
  }
}

/**
 * Click a tab, verify the URL updates, reload the page, and assert the same tab remains active.
 * @param {import("playwright-core").Page} page
 * @param {string | RegExp | import("playwright-core").Locator} tabMatcher
 * @param {{ timeout?: number, expectUrlChange?: boolean, expectedUrlPattern?: RegExp, waitUntil?: "load" | "domcontentloaded" | "networkidle" }} [options]
 * @returns {Promise<{ beforeUrl: string, afterClickUrl: string, afterReloadUrl: string }>}
 */
export async function verifyTabReloadPersistence(page, tabMatcher, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT_MS;
  const resolveTab = () => {
    if (typeof tabMatcher === "string" || tabMatcher instanceof RegExp) {
      return page.getByRole("tab", {name: tabMatcher});
    }
    return tabMatcher;
  };

  const beforeUrl = page.url();
  const tab = resolveTab();
  await humanClick(tab, {timeout});

  if (options.expectedUrlPattern) {
    await page.waitForURL(options.expectedUrlPattern, {timeout});
  } else if (options.expectUrlChange !== false) {
    await page.waitForFunction(prev => location.href !== prev, beforeUrl, {timeout});
  }

  const afterClickUrl = page.url();
  await waitTabSelected(tab, timeout);

  await page.reload({waitUntil: options.waitUntil ?? "domcontentloaded", timeout});
  const reloadedTab = resolveTab();
  await reloadedTab.waitFor({state: "visible", timeout});
  await waitTabSelected(reloadedTab, timeout);

  const afterReloadUrl = page.url();
  if (options.expectedUrlPattern && !options.expectedUrlPattern.test(afterReloadUrl)) {
    throw new Error(`verifyTabReloadPersistence: URL ${afterReloadUrl} lost expected pattern after reload`);
  }
  return {beforeUrl, afterClickUrl, afterReloadUrl};
}

/**
 * Press Escape to dismiss an active modal/popover and verify focus restores to the trigger element.
 * @param {import("playwright-core").Page} page
 * @param {import("playwright-core").Locator | null} [restoreLocator]
 * @param {{ overlayLocator?: import("playwright-core").Locator, timeout?: number }} [options]
 */
export async function pressEscapeAndCheckFocus(page, restoreLocator = null, options = {}) {
  const timeout = options.timeout ?? DEFAULT_TIMEOUT_MS;
  await page.keyboard.press("Escape");

  if (options.overlayLocator) {
    await options.overlayLocator.waitFor({state: "hidden", timeout});
  }

  if (restoreLocator) {
    await restoreLocator.waitFor({state: "visible", timeout});
    const isFocused = await restoreLocator.evaluate(el => {
      const active = document.activeElement;
      return Boolean(active && (el === active || el.contains(active)));
    });
    if (!isFocused) {
      throw new Error("pressEscapeAndCheckFocus: focus was not restored to the expected element after Escape");
    }
  }
}

async function waitTabSelected(tab, timeout) {
  const handle = await tab.elementHandle({timeout});
  if (!handle) {
    throw new Error("verifyTabReloadPersistence: tab element handle was null");
  }
  try {
    await tab.page().waitForFunction(el => el?.getAttribute("aria-selected") === "true", handle, {timeout});
  } finally {
    await handle.dispose().catch(() => {});
  }
}

function toUrlPredicate(pattern) {
  if (!pattern) return null;
  if (typeof pattern === "function") return pattern;
  if (pattern instanceof RegExp) return url => pattern.test(url);
  return url => url.includes(String(pattern));
}
