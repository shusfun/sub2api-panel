import {existsSync, mkdirSync} from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
import {humanClick, humanFill} from "./human.mjs";

const CORE_DIR = path.dirname(fileURLToPath(import.meta.url));
const WEB_ROOT = path.resolve(CORE_DIR, "..", "..");
const DEFAULT_ARTIFACTS_DIR = path.join(WEB_ROOT, "e2e", "artifacts");

export const DEFAULT_BASE_URL = process.env.E2E_BASE_URL || "http://127.0.0.1:28741";

export const VIEWPORTS = Object.freeze({
  desktop: Object.freeze({width: 1440, height: 900}),
  compact: Object.freeze({width: 1280, height: 800}),
});

export const DEFAULT_VIEWPORT = VIEWPORTS.desktop;

export const BROWSER_CANDIDATES = Object.freeze([
  "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe",
  "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe",
  "C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe",
]);

export const VALID_ROLES = Object.freeze(["admin", "subadmin", "user", "guest"]);

export const ROLE_CREDENTIALS = Object.freeze({
  admin: Object.freeze({
    email: "admin@example.test",
    password: "fixture-password",
    totp: "123456",
  }),
  subadmin: Object.freeze({
    email: "other@example.test",
    password: "fixture-password",
    totp: "",
  }),
  user: Object.freeze({
    email: "user@example.test",
    password: "fixture-password",
    totp: "",
  }),
  guest: null,
});

/**
 * Resolve the local Chrome/Edge executable path, honoring E2E_BROWSER_PATH override.
 * @param {string} [overridePath]
 * @returns {string}
 */
export function resolveBrowserExecutable(overridePath = process.env.E2E_BROWSER_PATH) {
  const custom = typeof overridePath === "string" ? overridePath.trim() : "";
  if (custom) {
    if (!existsSync(custom)) {
      throw new Error(`E2E browser executable not found at override path: ${custom}`);
    }
    return custom;
  }
  for (const candidate of BROWSER_CANDIDATES) {
    if (existsSync(candidate)) {
      return candidate;
    }
  }
  throw new Error(
    `No supported Chrome/Edge binary found. Checked: ${BROWSER_CANDIDATES.join(", ")}. Set E2E_BROWSER_PATH to override.`,
  );
}

/**
 * Check whether an HTTP >=400 response matches an allowedErrors rule list.
 * Rule forms:
 * - number: matches exact HTTP status
 * - string: matches substring in URL
 * - RegExp: matches URL
 * - function(entry): returns truthy if allowed
 * - object: { status?: number | number[], urlPattern?: string | RegExp, method?: string }
 * @param {{ status: number, url: string, method?: string }} responseInfo
 * @param {Array<any>} [allowedErrors]
 * @returns {boolean}
 */
export function isAllowedHttpError(responseInfo, allowedErrors = []) {
  for (const rule of allowedErrors ?? []) {
    if (rule == null) continue;
    if (typeof rule === "number") {
      if (responseInfo.status === rule) return true;
      continue;
    }
    if (typeof rule === "string") {
      if (responseInfo.url.includes(rule)) return true;
      continue;
    }
    if (rule instanceof RegExp) {
      if (rule.test(responseInfo.url)) return true;
      continue;
    }
    if (typeof rule === "function") {
      if (rule(responseInfo)) return true;
      continue;
    }
    if (typeof rule === "object") {
      const statusOk = rule.status == null
        ? true
        : Array.isArray(rule.status)
          ? rule.status.includes(responseInfo.status)
          : responseInfo.status === rule.status;
      const methodOk =
        !rule.method ||
        responseInfo.fromConsole === true ||
        String(rule.method).toUpperCase() === String(responseInfo.method || "").toUpperCase();
      const urlOk = !rule.urlPattern
        ? true
        : rule.urlPattern instanceof RegExp
          ? rule.urlPattern.test(responseInfo.url)
          : responseInfo.url.includes(String(rule.urlPattern));
      if (statusOk && methodOk && urlOk) return true;
    }
  }
  return false;
}

/**
 * Create isolated diagnostic state for a BrowserContext.
 * @param {{ role?: string, allowedErrors?: Array<any> }} [options]
 */
export function createContextState(options = {}) {
  const allowedErrors = [...(options.allowedErrors ?? [])];
  const state = {
    role: options.role ?? "guest",
    allowedErrors,
    pageErrors: [],
    consoleErrors: [],
    suppressedConsoleErrors: [],
    httpErrors: [],
    addAllowedErrors(...rules) {
      state.allowedErrors.push(...rules);
    },
    setAllowedErrors(rules = []) {
      state.allowedErrors.length = 0;
      state.allowedErrors.push(...rules);
    },
    clearRecordedErrors() {
      state.pageErrors.length = 0;
      state.consoleErrors.length = 0;
      state.suppressedConsoleErrors.length = 0;
      state.httpErrors.length = 0;
    },
  };
  return state;
}

const NETWORK_CONSOLE_STATUS_RE = /Failed to load resource: the server responded with a status of (\d{3})/;

/**
 * Attach pageerror, console.error, and >=400 HTTP response listeners to a Playwright Page.
 * @param {import("playwright-core").Page} page
 * @param {ReturnType<typeof createContextState>} contextState
 */
export function attachPageListeners(page, contextState) {
  page.on("pageerror", error => {
    contextState.pageErrors.push({
      message: error?.message || String(error),
      stack: error?.stack || "",
      url: page.url(),
      timestamp: new Date().toISOString(),
    });
  });

  page.on("console", msg => {
    if (msg.type() !== "error") return;
    const text = msg.text();
    const loc = msg.location();
    const statusMatch = NETWORK_CONSOLE_STATUS_RE.exec(text);
    if (statusMatch && loc?.url) {
      const status = Number(statusMatch[1]);
      if (isAllowedHttpError({status, url: loc.url, method: "", fromConsole: true}, contextState.allowedErrors)) {
        contextState.suppressedConsoleErrors.push({
          text,
          location: loc,
          url: page.url(),
          timestamp: new Date().toISOString(),
        });
        return;
      }
    }
    contextState.consoleErrors.push({
      text,
      location: loc,
      url: page.url(),
      timestamp: new Date().toISOString(),
    });
  });

  page.on("response", response => {
    const status = response.status();
    if (status < 400) return;
    const req = response.request();
    const entry = {
      status,
      statusText: response.statusText(),
      url: response.url(),
      method: req.method(),
      resourceType: req.resourceType(),
      timestamp: new Date().toISOString(),
    };
    if (!isAllowedHttpError(entry, contextState.allowedErrors)) {
      contextState.httpErrors.push(entry);
    }
  });
}

/**
 * Sign in through the real /login UI form (including real 6-digit TOTP input when prompted).
 * @param {import("playwright-core").Page} page
 * @param {{ email?: string, password?: string, totp?: string, role?: keyof typeof ROLE_CREDENTIALS, baseUrl?: string, timeout?: number }} [options]
 */
export async function loginViaUI(page, options = {}) {
  const timeout = options.timeout ?? 15_000;
  const baseUrl = options.baseUrl ?? DEFAULT_BASE_URL;
  const preset = options.role ? ROLE_CREDENTIALS[options.role] : null;
  const email = options.email ?? preset?.email;
  const password = options.password ?? preset?.password;
  const totp = options.totp ?? preset?.totp ?? "";

  if (!email || !password) {
    throw new Error("loginViaUI requires email and password (or a non-guest role)");
  }

  const loginUrl = new URL("/login", baseUrl).toString();
  const currentPathname = safePathname(page.url());
  if (currentPathname !== "/login") {
    await page.goto(loginUrl, {waitUntil: "domcontentloaded", timeout});
  }

  const emailInput = page.locator('.login-form input[name="email"]');
  const passwordInput = page.locator('.login-form input[name="password"]');
  await emailInput.waitFor({state: "visible", timeout});

  await humanFill(emailInput, email, {timeout});
  await humanFill(passwordInput, password, {timeout});

  const agreementCheckbox = page.locator('.login-form input[name="agreement"]');
  if (await agreementCheckbox.isVisible().catch(() => false)) {
    const checked = await agreementCheckbox.isChecked();
    if (!checked) {
      await humanClick(agreementCheckbox, {timeout});
    }
  }

  const submitButton = page.locator('.login-form button[type="submit"]');
  await humanClick(submitButton, {timeout});

  const otpInput = page.locator('.login-form input[name="otp"]');
  const errorLine = page.locator('.login-form [role="alert"], .login-form .feedback[data-tone="error"]');

  const outcome = await Promise.race([
    otpInput.waitFor({state: "visible", timeout}).then(() => "otp"),
    page.waitForURL(url => safePathname(url.toString()) !== "/login", {timeout}).then(() => "logged_in"),
    errorLine.first().waitFor({state: "visible", timeout}).then(async () => {
      const msg = (await errorLine.first().innerText()).trim();
      throw new Error(`loginViaUI failed before 2FA: ${msg || "unknown login error"}`);
    }),
  ]);

  if (outcome === "otp") {
    if (!totp || String(totp).trim().length !== 6) {
      throw new Error("loginViaUI encountered 2FA OTP prompt but no 6-digit totp was provided");
    }
    await humanFill(otpInput, String(totp).trim(), {timeout});
    const verifyButton = page.locator('.login-form button[type="submit"]');
    await humanClick(verifyButton, {timeout});

    await Promise.race([
      page.waitForURL(url => safePathname(url.toString()) !== "/login", {timeout}),
      errorLine.first().waitFor({state: "visible", timeout}).then(async () => {
        const msg = (await errorLine.first().innerText()).trim();
        throw new Error(`loginViaUI 2FA verification failed: ${msg || "unknown 2FA error"}`);
      }),
    ]);
  }

  await page.waitForLoadState("domcontentloaded", {timeout});
}

/**
 * Create a single-process Chromium/Edge browser pool supporting multi-role isolated contexts and retain-on-failure artifacts.
 * @param {{ baseUrl?: string, headless?: boolean, executablePath?: string, viewport?: { width: number, height: number }, trace?: "retain-on-failure" | "on" | "off", artifactsDir?: string }} [options]
 */
export function createBrowserPool(options = {}) {
  const baseUrl = options.baseUrl ?? DEFAULT_BASE_URL;
  const headless = options.headless ?? (process.env.HEADLESS !== "false");
  const defaultViewport = options.viewport ?? DEFAULT_VIEWPORT;
  const traceMode = options.trace ?? "retain-on-failure";
  const artifactsDir = options.artifactsDir ?? DEFAULT_ARTIFACTS_DIR;

  let browser = null;
  let resolvedExecutable = null;
  const openHandles = new Set();

  async function launch() {
    if (browser && browser.isConnected()) {
      return browser;
    }
    resolvedExecutable = resolveBrowserExecutable(options.executablePath);
    browser = await chromium.launch({
      executablePath: resolvedExecutable,
      headless,
      args: ["--no-first-run", "--no-default-browser-check"],
    });
    return browser;
  }

  async function createRoleContext(role = "guest", ctxOpts = {}) {
    if (!VALID_ROLES.includes(role)) {
      throw new Error(`Invalid role "${role}". Expected one of: ${VALID_ROLES.join(", ")}`);
    }
    const instance = await launch();
    const context = await instance.newContext({
      viewport: ctxOpts.viewport ?? defaultViewport,
      baseURL: ctxOpts.baseUrl ?? baseUrl,
    });
    const tracingActive = traceMode === "retain-on-failure" || traceMode === "on";
    if (tracingActive) {
      await context.tracing.start({screenshots: true, snapshots: true, sources: true});
    }

    const state = createContextState({
      role,
      allowedErrors: ctxOpts.allowedErrors,
    });
    context.on("page", extraPage => attachPageListeners(extraPage, state));
    const page = await context.newPage();

    const handle = {
      role,
      context,
      page,
      state,
      tracingActive,
      closed: false,
      saveFailureArtifacts: label => saveFailureArtifacts(handle, label),
      close: opts => releaseRoleContext(handle, opts),
    };
    openHandles.add(handle);
    return handle;
  }

  async function saveFailureArtifacts(handle, label = "failure") {
    mkdirSync(artifactsDir, {recursive: true});
    const stamp = new Date().toISOString().replaceAll(":", "-").replaceAll(".", "-");
    const safeLabel = String(label || "failure").replace(/[^a-zA-Z0-9._-]+/g, "-").slice(0, 60);
    const prefix = `${stamp}-${handle.role}-${safeLabel}`;
    const tracePath = path.join(artifactsDir, `${prefix}-trace.zip`);
    const screenshotPath = path.join(artifactsDir, `${prefix}.png`);

    let savedTrace = null;
    let savedScreenshot = null;

    if (handle.tracingActive) {
      handle.tracingActive = false;
      try {
        await handle.context.tracing.stop({path: tracePath});
        savedTrace = tracePath;
      } catch {
        // Ignore tracing stop failure if context already terminated.
      }
    }

    const pages = handle.context.pages();
    const targetPage = handle.page && !handle.page.isClosed() ? handle.page : pages.find(p => !p.isClosed());
    if (targetPage) {
      try {
        await targetPage.screenshot({path: screenshotPath, fullPage: true});
        savedScreenshot = screenshotPath;
      } catch {
        // Ignore screenshot failure if page crashed.
      }
    }

    return {tracePath: savedTrace, screenshotPath: savedScreenshot};
  }

  async function releaseRoleContext(handle, releaseOpts = {}) {
    if (!handle || handle.closed) return null;
    handle.closed = true;
    openHandles.delete(handle);

    let artifacts = null;
    const failed = Boolean(releaseOpts.failed);
    if (failed && (traceMode === "retain-on-failure" || traceMode === "on")) {
      artifacts = await saveFailureArtifacts(handle, releaseOpts.label);
    } else if (handle.tracingActive) {
      handle.tracingActive = false;
      try {
        if (traceMode === "on") {
          mkdirSync(artifactsDir, {recursive: true});
          const tracePath = path.join(artifactsDir, `${Date.now()}-${handle.role}-trace.zip`);
          await handle.context.tracing.stop({path: tracePath});
          artifacts = {tracePath, screenshotPath: null};
        } else {
          await handle.context.tracing.stop();
        }
      } catch {
        // Ignore if context already closed.
      }
    }

    await handle.context.close().catch(() => {});
    return artifacts;
  }

  async function withRoleContext(role, fn, ctxOpts = {}) {
    const handle = await createRoleContext(role, ctxOpts);
    let failed = false;
    try {
      if (ctxOpts.login && role !== "guest") {
        await loginViaUI(handle.page, {
          role,
          baseUrl: ctxOpts.baseUrl ?? baseUrl,
          ...(typeof ctxOpts.login === "object" ? ctxOpts.login : {}),
        });
      }
      return await fn(handle);
    } catch (error) {
      failed = true;
      throw error;
    } finally {
      await releaseRoleContext(handle, {
        failed,
        label: ctxOpts.label ?? role,
      });
    }
  }

  async function close() {
    for (const handle of [...openHandles]) {
      await releaseRoleContext(handle, {failed: false});
    }
    if (browser) {
      await browser.close().catch(() => {});
      browser = null;
    }
  }

  return {
    baseUrl,
    headless,
    defaultViewport,
    traceMode,
    artifactsDir,
    get executablePath() {
      return resolvedExecutable ?? resolveBrowserExecutable(options.executablePath);
    },
    launch,
    createRoleContext,
    saveFailureArtifacts,
    releaseRoleContext,
    withRoleContext,
    close,
  };
}

function safePathname(rawUrl) {
  try {
    return new URL(rawUrl).pathname;
  } catch {
    return "";
  }
}
