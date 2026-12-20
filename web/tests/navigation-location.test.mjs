import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const fixturesDir = join(webDir, "scripts", "fixtures");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-nav-location-"));

let navMod;
let routeTablesMod;
let redirectMod;
let mockWindow;

function installMockWindow(initialUrl) {
  const listeners = new Map();
  let current = new URL(initialUrl, "http://127.0.0.1:28741");

  const applyUrl = next => {
    current = new URL(next, current.origin);
  };

  mockWindow = {
    location: {
      get origin() { return current.origin; },
      get pathname() { return current.pathname; },
      get search() { return current.search; },
      get hash() { return current.hash; },
    },
    history: {
      replaceState(_state, _title, url) {
        applyUrl(url);
      },
      pushState(_state, _title, url) {
        applyUrl(url);
      },
    },
    addEventListener(type, fn) {
      const list = listeners.get(type) ?? new Set();
      list.add(fn);
      listeners.set(type, list);
    },
    removeEventListener(type, fn) {
      listeners.get(type)?.delete(fn);
    },
    dispatchEvent(event) {
      for (const fn of [...(listeners.get(event.type) ?? [])]) {
        fn(event);
      }
      return true;
    },
    __setUrlAndEmit(url, eventType) {
      applyUrl(url);
      mockWindow.dispatchEvent({type: eventType});
    },
    __clearPopstateListeners() {
      listeners.delete("popstate");
    },
  };

  globalThis.window = mockWindow;
  globalThis.location = mockWindow.location;
}

function transpileFile(srcPath, outName, rewrites = []) {
  const src = readFileSync(srcPath, "utf8");
  const {outputText, diagnostics} = ts.transpileModule(src, {
    fileName: srcPath,
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (diagnostics?.length) {
    throw new Error(`Transpile failed for ${srcPath}: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  let rewritten = outputText;
  for (const [pattern, replacement] of rewrites) {
    rewritten = rewritten.replace(pattern, replacement);
  }
  const outPath = join(tmpRoot, `${outName}.mjs`);
  writeFileSync(outPath, rewritten, "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  installMockWindow("/keys");

  transpileFile(join(webDir, "src", "lib", "navigation.ts"), "navigation");
  transpileFile(join(webDir, "src", "app", "route-tables.ts"), "route-tables");
  transpileFile(join(webDir, "src", "features", "standalone", "auth", "logic.ts"), "auth-logic", [
    [/from\s+"\.\.\/\.\.\/\.\.\/app\/route-tables"/g, 'from "./route-tables.mjs"'],
  ]);
  transpileFile(join(webDir, "src", "entry", "standalone-redirect.ts"), "standalone-redirect", [
    [/from\s+"\.\.\/app\/route-tables"/g, 'from "./route-tables.mjs"'],
    [/from\s+"\.\.\/features\/standalone\/auth\/logic"/g, 'from "./auth-logic.mjs"'],
  ]);

  navMod = await import(pathToFileURL(join(tmpRoot, "navigation.mjs")).href);
  routeTablesMod = await import(pathToFileURL(join(tmpRoot, "route-tables.mjs")).href);
  redirectMod = await import(pathToFileURL(join(tmpRoot, "standalone-redirect.mjs")).href);
});

test.after(() => {
  delete globalThis.window;
  delete globalThis.location;
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("navigatePath notifies subscribers immediately without waiting for popstate", () => {
  installMockWindow("/keys");
  const seen = [];
  const unsubscribe = navMod.subscribeLocation(() => {
    seen.push(navMod.getLocationSnapshot());
  });
  try {
    // Simulate link-interceptor swap or missing popstate listener during React commit.
    mockWindow.__clearPopstateListeners();

    navMod.navigatePath("/login?redirect=%2Fkeys", true);
    assert.equal(navMod.getLocationSnapshot(), "/login?redirect=%2Fkeys");
    assert.deepEqual(seen, ["/login?redirect=%2Fkeys"]);

    // Navigating to the exact same URL is a no-op.
    navMod.navigatePath("/login?redirect=%2Fkeys", true);
    assert.deepEqual(seen, ["/login?redirect=%2Fkeys"]);

    navMod.navigatePath("/home", false);
    assert.deepEqual(seen, ["/login?redirect=%2Fkeys", "/home"]);
  } finally {
    unsubscribe();
  }
});

test("initial render redirect from protected routes lands on /login without getting stuck on skeleton", () => {
  const config = JSON.parse(readFileSync(join(fixturesDir, "standalone_config.json"), "utf8"));

  for (const protectedPath of ["/keys", "/admin/dashboard", "/keys?tab=active"]) {
    installMockWindow(protectedPath);
    let renderedPage = "skeleton";

    const render = () => {
      const snapshot = navMod.getLocationSnapshot();
      const parsed = new URL(snapshot, "http://127.0.0.1:28741");
      const matched = routeTablesMod.matchStandaloneRoute(parsed.pathname);
      const redirectTarget = redirectMod.resolveStandaloneRedirect({
        matched,
        active: null,
        config,
        pathname: parsed.pathname,
        search: parsed.search,
        hash: parsed.hash,
      });
      if (redirectTarget && redirectTarget !== snapshot) {
        renderedPage = "skeleton";
        return {redirectTarget, snapshot};
      }
      renderedPage = matched?.page ?? "missing";
      return {redirectTarget: undefined, snapshot};
    };

    // Simulate React commit: parent subscribes with useSyncExternalStore BEFORE effects,
    // then child effect redirects immediately on first render when config flips standalone.
    const unsubscribe = navMod.subscribeLocation(() => {
      render();
    });
    try {
      const first = render();
      assert.equal(renderedPage, "skeleton");
      assert.equal(first.redirectTarget, `/login?redirect=${encodeURIComponent(protectedPath)}`);

      // Even if popstate listeners were cleared during parent effect re-run, redirect resolves to login.
      mockWindow.__clearPopstateListeners();
      navMod.navigatePath(first.redirectTarget, true);

      assert.equal(renderedPage, "login", `expected ${protectedPath} to settle on login page, got ${renderedPage}`);
      assert.equal(navMod.getLocationSnapshot(), first.redirectTarget);
    } finally {
      unsubscribe();
    }
  }
});

test("browser popstate and hashchange events propagate through subscribeLocation", async () => {
  installMockWindow("/dashboard");
  const freshNav = await import(`${pathToFileURL(join(tmpRoot, "navigation.mjs")).href}?fresh=${Date.now()}`);
  const seen = [];
  const unsubscribe = freshNav.subscribeLocation(() => {
    seen.push(freshNav.getLocationSnapshot());
  });
  try {
    mockWindow.__setUrlAndEmit("/usage", "popstate");
    mockWindow.__setUrlAndEmit("/usage#details", "hashchange");
    // Emitting the same URL again is deduplicated.
    mockWindow.__setUrlAndEmit("/usage#details", "popstate");
    assert.deepEqual(seen, ["/usage", "/usage#details"]);
  } finally {
    unsubscribe();
  }
});
