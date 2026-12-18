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
 * Assert all visible descendants of composite trigger controls stay within their trigger bounding box.
 * @param {import("playwright-core").Page} page
 * @param {{ scopeSelector?: string, tolerancePx?: number }} [opts]
 */
export async function assertControlsContained(page, opts = {}) {
  const scopeSelector = opts.scopeSelector ?? null;
  const tolerancePx = opts.tolerancePx ?? 2;

  const violations = await page.evaluate(({scopeSel, tol}) => {
    const root = scopeSel ? document.querySelector(scopeSel) : document;
    if (!root) return [];

    const triggerSelector = ".weir-model-trigger, .obs-combobox-trigger, .obs-select-trigger, .weir-date-trigger, .weir-input-shell";

    function getClassListText(el) {
      const raw = typeof el.className === "string" ? el.className : (el.getAttribute("class") || "");
      return raw.trim().split(/\s+/).filter(Boolean).slice(0, 3).join(".");
    }

    function describeEl(el) {
      const tag = el.tagName.toLowerCase();
      const id = el.id ? `#${el.id}` : "";
      const cls = getClassListText(el);
      return `${tag}${id}${cls ? "." + cls : ""}`;
    }

    function describeTrigger(el) {
      const base = describeEl(el);
      const ariaLabel = el.getAttribute("aria-label");
      const text = (el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
      const hint = ariaLabel ? `aria-label="${ariaLabel}"` : (text ? `text="${text}"` : "");
      return hint ? `${base}[${hint}]` : base;
    }

    function roundRect(r) {
      return {
        left: Number(r.left.toFixed(1)),
        top: Number(r.top.toFixed(1)),
        right: Number(r.right.toFixed(1)),
        bottom: Number(r.bottom.toFixed(1)),
        width: Number(r.width.toFixed(1)),
        height: Number(r.height.toFixed(1)),
      };
    }

    function isClippedOutByScrollAncestor(el, elRect) {
      let cur = el.parentElement;
      while (cur && cur !== document.body && cur !== document.documentElement) {
        const style = window.getComputedStyle(cur);
        const scrollableY = /(auto|scroll|overlay)/.test(style.overflowY) && cur.scrollHeight > cur.clientHeight;
        const scrollableX = /(auto|scroll|overlay)/.test(style.overflowX) && cur.scrollWidth > cur.clientWidth;
        if (scrollableY || scrollableX) {
          const pRect = cur.getBoundingClientRect();
          const outY = scrollableY && (elRect.bottom <= pRect.top || elRect.top >= pRect.bottom);
          const outX = scrollableX && (elRect.right <= pRect.left || elRect.left >= pRect.right);
          if (outY || outX) return true;
        }
        cur = cur.parentElement;
      }
      return false;
    }

    const hits = [];
    for (const trigger of root.querySelectorAll(triggerSelector)) {
      const tStyle = window.getComputedStyle(trigger);
      const tRect = trigger.getBoundingClientRect();
      if (tStyle.display === "none" || tStyle.visibility === "hidden" || tRect.width <= 0 || tRect.height <= 0) {
        continue;
      }
      if (isClippedOutByScrollAncestor(trigger, tRect)) {
        continue;
      }
      for (const child of trigger.querySelectorAll("*")) {
        if (child.classList.contains("sr-only") || child.closest(".sr-only")) {
          continue;
        }
        const cStyle = window.getComputedStyle(child);
        const cRect = child.getBoundingClientRect();
        if (cStyle.display === "none" || cStyle.visibility === "hidden" || cRect.width <= 0 || cRect.height <= 0) {
          continue;
        }
        const overflowLeft = tRect.left - cRect.left;
        const overflowTop = tRect.top - cRect.top;
        const overflowRight = cRect.right - tRect.right;
        const overflowBottom = cRect.bottom - tRect.bottom;
        if (overflowLeft > tol || overflowTop > tol || overflowRight > tol || overflowBottom > tol) {
          hits.push({
            trigger: describeTrigger(trigger),
            child: describeEl(child),
            triggerRect: roundRect(tRect),
            childRect: roundRect(cRect),
            overflow: {
              left: Number(overflowLeft.toFixed(1)),
              top: Number(overflowTop.toFixed(1)),
              right: Number(overflowRight.toFixed(1)),
              bottom: Number(overflowBottom.toFixed(1)),
            },
          });
          if (hits.length >= 10) return hits;
        }
      }
    }
    return hits;
  }, {scopeSel: scopeSelector, tol: tolerancePx});

  if (violations.length > 0) {
    const summary = violations
      .map(v => `${v.trigger} -> ${v.child} trigger=${JSON.stringify(v.triggerRect)} child=${JSON.stringify(v.childRect)} overflow=${JSON.stringify(v.overflow)}`)
      .join("\n  - ");
    throw new Error(`Trigger control descendants overflow detected (tolerance=${tolerancePx}px):\n  - ${summary}`);
  }
}

/**
 * Assert a popover/popup is inside the viewport, stacked above any visible dialog/overlay/sheet,
 * and genuinely hit-testable at >= 3 points via document.elementsFromPoint.
 * @param {import("playwright-core").Page} page
 * @param {import("playwright-core").Locator} popupLocator
 * @param {{ timeout?: number }} [opts]
 */
export async function assertPopoverOnTop(page, popupLocator, opts = {}) {
  const timeout = opts.timeout ?? 10_000;
  await popupLocator.waitFor({state: "visible", timeout});
  const box = await popupLocator.boundingBox({timeout});
  if (!box || box.width <= 0 || box.height <= 0) {
    throw new Error("assertPopoverOnTop: popup boundingBox is null or empty");
  }

  const result = await popupLocator.evaluate(popupEl => {
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const rect = popupEl.getBoundingClientRect();

    function describeEl(el) {
      if (!el) return "null";
      const tag = el.tagName.toLowerCase();
      const id = el.id ? `#${el.id}` : "";
      const rawCls = typeof el.className === "string" ? el.className : (el.getAttribute("class") || "");
      const cls = rawCls.trim().split(/\s+/).filter(Boolean).slice(0, 3).join(".");
      const z = window.getComputedStyle(el).zIndex;
      return `${tag}${id}${cls ? "." + cls : ""}(z-index=${z})`;
    }

    function roundRect(r) {
      return {
        left: Number(r.left.toFixed(1)),
        top: Number(r.top.toFixed(1)),
        right: Number(r.right.toFixed(1)),
        bottom: Number(r.bottom.toFixed(1)),
        width: Number(r.width.toFixed(1)),
        height: Number(r.height.toFixed(1)),
      };
    }

    const tol = 4;
    if (rect.left < -tol || rect.top < -tol || rect.right > vw + tol || rect.bottom > vh + tol) {
      return {
        ok: false,
        reason: `popup is clipped outside viewport (${vw}x${vh}): rect=${JSON.stringify(roundRect(rect))}`,
      };
    }

    const positioner =
      popupEl.parentElement?.closest(".obs-popover-positioner, .weir-popover-positioner, .weir-bell-positioner, .menu-positioner, [data-side]") ||
      popupEl.parentElement;
    const posZRaw = positioner ? window.getComputedStyle(positioner).zIndex : "auto";
    const posZ = posZRaw !== "auto" ? Number(posZRaw) : NaN;

    const overlays = [...document.querySelectorAll('.overlay[role="dialog"], .overlay[role="alertdialog"], aside.swift-inspector, [role="dialog"].swift-sheet')]
      .filter(el => {
        const s = window.getComputedStyle(el);
        const r = el.getBoundingClientRect();
        return s.display !== "none" && s.visibility !== "hidden" && r.width > 0 && r.height > 0;
      });

    if (overlays.length > 0) {
      let maxOverlayZ = -Infinity;
      let maxOverlayDesc = "";
      for (const ov of overlays) {
        const ovZRaw = window.getComputedStyle(ov).zIndex;
        const ovZ = ovZRaw !== "auto" && Number.isFinite(Number(ovZRaw)) ? Number(ovZRaw) : 0;
        if (ovZ > maxOverlayZ) {
          maxOverlayZ = ovZ;
          maxOverlayDesc = describeEl(ov);
        }
      }
      if (!Number.isFinite(posZ) || posZ <= maxOverlayZ) {
        return {
          ok: false,
          reason: `popover positioner ${describeEl(positioner)} z-index (${posZRaw}) is not strictly greater than visible overlay ${maxOverlayDesc} (z-index=${maxOverlayZ})`,
        };
      }
    }

    const clamp = (val, min, max) => Math.max(min, Math.min(max, val));
    const points = [
      {
        label: "top-center+18px",
        x: clamp(rect.left + rect.width / 2, 1, vw - 1),
        y: clamp(Math.min(rect.bottom - 2, rect.top + 18), 1, vh - 1),
      },
      {
        label: "center",
        x: clamp(rect.left + rect.width / 2, 1, vw - 1),
        y: clamp(rect.top + rect.height / 2, 1, vh - 1),
      },
    ];

    const firstInteractive = [...popupEl.querySelectorAll('[role="option"], input, button')]
      .find(el => {
        const s = window.getComputedStyle(el);
        const r = el.getBoundingClientRect();
        return s.display !== "none" && s.visibility !== "hidden" && r.width > 0 && r.height > 0;
      });

    if (firstInteractive) {
      const ir = firstInteractive.getBoundingClientRect();
      points.push({
        label: `interactive:${describeEl(firstInteractive)}`,
        x: clamp(ir.left + ir.width / 2, 1, vw - 1),
        y: clamp(ir.top + ir.height / 2, 1, vh - 1),
      });
    } else {
      points.push({
        label: "bottom-center-18px",
        x: clamp(rect.left + rect.width / 2, 1, vw - 1),
        y: clamp(Math.max(rect.top + 2, rect.bottom - 18), 1, vh - 1),
      });
    }

    for (const pt of points) {
      const hits = document.elementsFromPoint(pt.x, pt.y);
      const topEl = hits[0];
      if (!topEl || !(topEl === popupEl || popupEl.contains(topEl))) {
        return {
          ok: false,
          reason: `hit-test failed at ${pt.label} (${Math.round(pt.x)}, ${Math.round(pt.y)}): expected ${describeEl(popupEl)}, intercepted by ${describeEl(topEl)}`,
        };
      }
    }

    return {ok: true};
  });

  if (!result.ok) {
    throw new Error(`assertPopoverOnTop: ${result.reason}`);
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
 *   skipControlsContained?: boolean,
 * }} [opts]
 */
export async function assertPageInvariants(page, contextState, opts = {}) {
  checkRuntimeErrors(contextState, opts);

  if (!opts.skipHorizontalOverflow) {
    await checkHorizontalOverflow(page);
  }
  if (!opts.skipControlsContained) {
    await assertControlsContained(page);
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
