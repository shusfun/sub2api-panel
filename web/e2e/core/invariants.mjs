import {isAllowedHttpError} from "./browser-pool.mjs";

const RAW_ACCOUNT_ID_RE = /账号\s*#\d+/;
const URL_PATTERN_RE = /https?:\/\/\S+/g;
const ZERO_DATE_PATTERNS = ["0001-01-01", "0001/1/1", "0001/01/01"];

/**
 * Assert runtime error invariants from contextState (0 pageerror, 0 console.error, 0 undeclared 4xx/5xx).
 * @param {import("./browser-pool.mjs").createContextState extends (...args: any) => infer R ? R : any} contextState
 * @param {{ allowedErrors?: Array<any> }} [opts]
 */
export function checkRuntimeErrors(contextState, opts = {}) {
  if (!contextState) return;
  const extraAllowed = opts.allowedErrors ?? [];
  const violations = [];

  if (contextState.pageErrors?.length > 0) {
    for (const err of contextState.pageErrors) {
      violations.push(`[pageerror] ${err.message} (${err.url})`);
    }
  }
  if (contextState.consoleErrors?.length > 0) {
    for (const err of contextState.consoleErrors) {
      violations.push(`[console.error] ${err.text} (${err.url})`);
    }
  }
  if (contextState.httpErrors?.length > 0) {
    for (const err of contextState.httpErrors) {
      if (isAllowedHttpError(err, extraAllowed)) continue;
      violations.push(`[http ${err.status}] ${err.method} ${err.url}`);
    }
  }

  if (violations.length > 0) {
    throw new Error(`Runtime errors detected:\n  - ${violations.join("\n  - ")}`);
  }
}

/**
 * Assert 0 horizontal overflow on documentElement.
 * @param {import("playwright-core").Page} page
 */
export async function checkHorizontalOverflow(page) {
  const result = await page.evaluate(() => {
    const doc = document.documentElement;
    const scrollWidth = doc.scrollWidth;
    const clientWidth = doc.clientWidth;
    if (scrollWidth <= clientWidth) {
      return {ok: true, scrollWidth, clientWidth, offenders: []};
    }
    const offenders = [];
    for (const el of document.querySelectorAll("*")) {
      const rect = el.getBoundingClientRect();
      if (rect.width > 0 && rect.right > clientWidth + 1) {
        const tag = el.tagName.toLowerCase();
        const cls = typeof el.className === "string" ? el.className.trim().split(/\s+/).slice(0, 3).join(".") : "";
        offenders.push(`${tag}${cls ? "." + cls : ""}(right=${Math.round(rect.right)})`);
        if (offenders.length >= 5) break;
      }
    }
    return {ok: false, scrollWidth, clientWidth, offenders};
  });

  if (!result.ok) {
    throw new Error(
      `Horizontal overflow detected: scrollWidth=${result.scrollWidth} > clientWidth=${result.clientWidth}` +
      (result.offenders.length ? ` (offenders: ${result.offenders.join(", ")})` : ""),
    );
  }
}

/**
 * Assert no visible .weir-savebar is obstructing the viewport when a form is in clean state.
 * @param {import("playwright-core").Page} page
 */
export async function checkCleanSaveBar(page) {
  const visibleBars = await page.evaluate(() => {
    const bars = [...document.querySelectorAll(".weir-savebar")];
    return bars
      .map(el => {
        const style = window.getComputedStyle(el);
        const rect = el.getBoundingClientRect();
        const visible = style.display !== "none" && style.visibility !== "hidden" && Number(style.opacity) > 0 && rect.width > 0 && rect.height > 0;
        return visible ? (el.textContent || "").trim().slice(0, 80) : null;
      })
      .filter(Boolean);
  });

  if (visibleBars.length > 0) {
    throw new Error(`Expected clean form without visible .weir-savebar, found: ${JSON.stringify(visibleBars)}`);
  }
}

/**
 * Assert visible page text contains 0 "US$" occurrences (ignoring URLs and code/pre/kbd/samp blocks).
 * @param {import("playwright-core").Page} page
 */
export async function findVisibleCurrencyViolations(page) {
  const snippets = await page.evaluate(urlSource => {
    const urlRe = new RegExp(urlSource, "g");
    const ignoredTags = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "CODE", "PRE", "KBD", "SAMP"]);

    function isHidden(el) {
      let cur = el;
      while (cur && cur.nodeType === Node.ELEMENT_NODE) {
        if (ignoredTags.has(cur.tagName)) return true;
        if (cur.hasAttribute("hidden") || cur.getAttribute("aria-hidden") === "true") return true;
        const style = window.getComputedStyle(cur);
        if (style.display === "none" || style.visibility === "hidden") return true;
        cur = cur.parentElement;
      }
      return false;
    }

    const hits = [];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    let node;
    while ((node = walker.nextNode())) {
      const raw = node.nodeValue || "";
      if (!raw.includes("US$")) continue;
      const parent = node.parentElement;
      if (!parent || isHidden(parent)) continue;
      const cleaned = raw.replace(urlRe, "");
      if (cleaned.includes("US$")) {
        hits.push(cleaned.trim().slice(0, 100));
        if (hits.length >= 5) break;
      }
    }
    return hits;
  }, URL_PATTERN_RE.source);

  if (snippets.length > 0) {
    throw new Error(`Forbidden "US$" currency label detected in visible text: ${JSON.stringify(snippets)}`);
  }
}

/**
 * Assert /login (both initial and 2FA stage) renders 0 <canvas> elements.
 * @param {import("playwright-core").Page} page
 * @param {{ pathname?: string }} [opts]
 */
export async function checkLoginCanvasFree(page, opts = {}) {
  const pathname = opts.pathname ?? safePathname(page.url());
  if (pathname !== "/login") return;
  const canvasCount = await page.locator("canvas").count();
  if (canvasCount > 0) {
    throw new Error(`Expected 0 <canvas> elements on /login, found ${canvasCount}`);
  }
}

/**
 * Assert alert cards/list items do not display bare "账号 #N" fallback titles.
 * @param {import("playwright-core").Page} page
 * @param {{ alertSelectors?: string[] }} [opts]
 */
export async function checkRawAccountIdAlerts(page, opts = {}) {
  const selectors = opts.alertSelectors ?? [
    ".weir-bell-title",
    ".weir-bell-item",
    ".weir-bell-list [role='listitem']",
    "[data-slot='alert-title']",
    ".alert-card",
    ".weir-alert-card",
  ];

  const badTitles = await page.evaluate(({selectorList, rawPatternSource}) => {
    const rawRe = new RegExp(rawPatternSource);
    const hits = [];
    for (const sel of selectorList) {
      for (const el of document.querySelectorAll(sel)) {
        const style = window.getComputedStyle(el);
        const rect = el.getBoundingClientRect();
        if (style.display === "none" || style.visibility === "hidden" || rect.width === 0 || rect.height === 0) {
          continue;
        }
        const text = (el.textContent || "").trim();
        if (text && rawRe.test(text)) {
          hits.push({selector: sel, text: text.slice(0, 120)});
          if (hits.length >= 10) return hits;
        }
      }
    }
    return hits;
  }, {selectorList: selectors, rawPatternSource: RAW_ACCOUNT_ID_RE.source});

  if (badTitles.length > 0) {
    throw new Error(`Raw account fallback ID found in alert UI: ${JSON.stringify(badTitles)}`);
  }
}

/**
 * Assert visible page text contains no zero-value Go dates ("0001-01-01", "0001/1/1", "0001/01/01").
 * Ignores script/style/code/pre/kbd/samp blocks and hidden elements.
 * @param {import("playwright-core").Page} page
 */
export async function checkZeroDateFree(page) {
  const snippets = await page.evaluate(patterns => {
    const ignoredTags = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "CODE", "PRE", "KBD", "SAMP"]);

    function isHidden(el) {
      let cur = el;
      while (cur && cur.nodeType === Node.ELEMENT_NODE) {
        if (ignoredTags.has(cur.tagName)) return true;
        if (cur.hasAttribute("hidden") || cur.getAttribute("aria-hidden") === "true") return true;
        const style = window.getComputedStyle(cur);
        if (style.display === "none" || style.visibility === "hidden") return true;
        cur = cur.parentElement;
      }
      return false;
    }

    const hits = [];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    let node;
    while ((node = walker.nextNode())) {
      const raw = node.nodeValue || "";
      if (!patterns.some(p => raw.includes(p))) continue;
      const parent = node.parentElement;
      if (!parent || isHidden(parent)) continue;
      hits.push(raw.trim().slice(0, 100));
      if (hits.length >= 5) break;
    }
    return hits;
  }, ZERO_DATE_PATTERNS);

  if (snippets.length > 0) {
    throw new Error(`Zero-value date detected in visible text: ${JSON.stringify(snippets)}`);
  }
}

/**
 * Run all page-level invariants after a navigation or interaction.
 * @param {import("playwright-core").Page} page
 * @param {ReturnType<import("./browser-pool.mjs").createContextState>} contextState
 * @param {{
 *   allowedErrors?: Array<any>,
 *   expectCleanSaveBar?: boolean,
 *   expectCleanForm?: boolean,
 *   forbidRawAccountId?: boolean,
 *   alertSelectors?: string[],
 *   pathname?: string,
 *   skipHorizontalOverflow?: boolean,
 *   skipCurrencyCheck?: boolean,
 *   skipZeroDateCheck?: boolean,
 * }} [opts]
 */
export async function assertPageInvariants(page, contextState, opts = {}) {
  checkRuntimeErrors(contextState, opts);

  if (!opts.skipHorizontalOverflow) {
    await checkHorizontalOverflow(page);
  }
  const shouldCheckCleanSaveBar = opts.expectCleanSaveBar === true || (opts.expectCleanForm === true && opts.expectCleanSaveBar !== false);
  if (shouldCheckCleanSaveBar) {
    await checkCleanSaveBar(page);
  }
  if (!opts.skipCurrencyCheck) {
    await findVisibleCurrencyViolations(page);
  }
  if (!opts.skipZeroDateCheck) {
    await checkZeroDateFree(page);
  }
  await checkLoginCanvasFree(page, opts);
  if (opts.forbidRawAccountId) {
    await checkRawAccountIdAlerts(page, opts);
  }
}

function safePathname(rawUrl) {
  try {
    return new URL(rawUrl).pathname;
  } catch {
    return "";
  }
}
