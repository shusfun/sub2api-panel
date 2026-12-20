import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {createRequire} from "node:module";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const require = createRequire(import.meta.url);
const zodUrl = pathToFileURL(require.resolve("zod")).href;
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-stream-session-"));
const schemasDir = join(tmpRoot, "schemas");
let httpMod;
let observeMod;

function transpileFile(srcPath, outPath, rewrite = s => s) {
  const src = readFileSync(srcPath, "utf8");
  const out = ts.transpileModule(src, {
    fileName: srcPath,
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for ${srcPath}: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }
  writeFileSync(outPath, rewrite(out.outputText), "utf8");
  return outPath;
}

test.before(async () => {
  mkdirSync(schemasDir, {recursive: true});
  const schemaNames = [
    "fleet-id",
    "common",
    "auth",
    "fleet-overview",
    "fleet-sites",
    "fleet-jobs",
    "fleet-upgrade",
    "fleet-supply",
    "fleet-users",
    "system",
    "ledger",
    "pool",
    "billing",
    "users",
    "affiliates",
    "observe",
    "user",
  ];
  for (const name of schemaNames) {
    transpileFile(
      join(webDir, "src", "schemas", `${name}.ts`),
      join(schemasDir, `${name}.mjs`),
      code => code
        .replaceAll('"zod"', JSON.stringify(zodUrl))
        .replace(/from\s+"\.\/([\w-]+)"/g, 'from "./$1.mjs"'),
    );
  }
  const barrel = schemaNames.map(name => `export * from "./${name}.mjs";`).join("\n");
  const schemasIndex = join(schemasDir, "index.mjs");
  writeFileSync(schemasIndex, barrel, "utf8");

  const httpOut = transpileFile(
    join(webDir, "src", "lib", "http.ts"),
    join(tmpRoot, "http.mjs"),
    code => code
      .replaceAll('"zod"', JSON.stringify(zodUrl))
      .replaceAll('"@/schemas"', JSON.stringify(pathToFileURL(schemasIndex).href)),
  );
  httpMod = await import(pathToFileURL(httpOut).href);
  observeMod = await import(pathToFileURL(join(schemasDir, "observe.mjs")).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

function installBrowserGlobals(fetchImpl) {
  const prev = {
    window: globalThis.window,
    document: globalThis.document,
    location: globalThis.location,
    fetch: globalThis.fetch,
  };
  const endedEvents = [];
  const docTarget = new EventTarget();
  Object.defineProperty(docTarget, "hidden", {value: false, configurable: true});
  globalThis.window = {
    setTimeout,
    clearTimeout,
    dispatchEvent: event => {
      if (event.type === "panel-session-ended") endedEvents.push(event);
      return true;
    },
  };
  globalThis.document = docTarget;
  globalThis.location = {origin: "https://panel.example.test"};
  globalThis.fetch = fetchImpl;
  return {
    endedEvents,
    restore() {
      globalThis.window = prev.window;
      globalThis.document = prev.document;
      globalThis.location = prev.location;
      globalThis.fetch = prev.fetch;
    },
  };
}

function sseResponse(frames) {
  const encoder = new TextEncoder();
  const body = new ReadableStream({
    start(controller) {
      for (const frame of frames) {
        controller.enqueue(encoder.encode(`event: ${frame.type}\ndata: ${JSON.stringify(frame)}\n\n`));
      }
      controller.close();
    },
  });
  return new Response(body, {
    status: 200,
    headers: {"Content-Type": "text/event-stream"},
  });
}

function jsonError(status, code) {
  return new Response(
    JSON.stringify({code, hint: "test", request_id: "req-1"}),
    {status, headers: {"Content-Type": "application/json"}},
  );
}

const nowISO = "2026-12-21T00:00:00Z";

test("usageStreamEvent accepts sign_in_required and rejects unknown reasons", () => {
  assert.equal(observeMod.usageStreamEvent.safeParse({type: "unavailable", reason: "sign_in_required", server_time: nowISO}).success, true);
  assert.equal(observeMod.usageStreamEvent.safeParse({type: "unavailable", reason: "not_allowed", server_time: nowISO}).success, true);
  assert.equal(observeMod.usageStreamEvent.safeParse({type: "unavailable", reason: "upstream_error", server_time: nowISO}).success, true);
  assert.equal(observeMod.usageStreamEvent.safeParse({type: "unavailable", reason: "other", server_time: nowISO}).success, false);
});

test("streamUsage handles unavailable reasons correctly", async () => {
  // 1. sign_in_required -> ends session without emitting denied
  {
    const env = installBrowserGlobals(async () => sseResponse([{type: "unavailable", reason: "sign_in_required", server_time: nowISO}]));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamUsage("/admin/usage/stream?period=today", () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 1);
      assert.equal(statuses.includes("denied"), false);
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }

  // 2. not_allowed -> emits denied without ending session
  {
    const env = installBrowserGlobals(async () => sseResponse([{type: "unavailable", reason: "not_allowed", server_time: nowISO}]));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamUsage("/admin/usage/stream?period=today", () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 0);
      assert.equal(statuses.at(-1), "denied");
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }

  // 3. upstream_error -> emits reconnecting without ending session
  {
    const ac = new AbortController();
    const env = installBrowserGlobals(async () => sseResponse([{type: "unavailable", reason: "upstream_error", server_time: nowISO}]));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamUsage("/admin/usage/stream?period=today", () => {}, s => {
        statuses.push(s);
        if (s === "reconnecting") ac.abort();
      }, ac.signal);
      assert.equal(env.endedEvents.length, 0);
      assert.equal(statuses.includes("reconnecting"), true);
      assert.equal(statuses.includes("denied"), false);
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }

  // 4. HTTP 401 sign_in_required on open -> ends session once without emitting denied
  {
    const env = installBrowserGlobals(async () => jsonError(401, "sign_in_required"));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamUsage("/admin/usage/stream?period=today", () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 1);
      assert.equal(statuses.includes("denied"), false);
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }
});

test("streamSnapshot handles unavailable reasons correctly", async () => {
  const {z} = await import(zodUrl);
  const snapSchema = z.object({ok: z.boolean()});

  // 1. sign_in_required -> ends session without emitting denied
  {
    const env = installBrowserGlobals(async () => sseResponse([{type: "unavailable", reason: "sign_in_required", server_time: nowISO}]));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamSnapshot("/admin/ops/stream?time_range=1h", snapSchema, () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 1);
      assert.equal(statuses.includes("denied"), false);
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }

  // 2. not_allowed -> emits denied without ending session
  {
    const env = installBrowserGlobals(async () => sseResponse([{type: "unavailable", reason: "not_allowed", server_time: nowISO}]));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamSnapshot("/admin/ops/stream?time_range=1h", snapSchema, () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 0);
      assert.equal(statuses.at(-1), "denied");
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }

  // 3. HTTP 403 not_allowed on open -> emits denied without ending session
  {
    const env = installBrowserGlobals(async () => jsonError(403, "not_allowed"));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamSnapshot("/admin/ops/stream?time_range=1h", snapSchema, () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 0);
      assert.equal(statuses.at(-1), "denied");
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }

  // 4. HTTP 401 sign_in_required on open -> ends session once without emitting denied
  {
    const env = installBrowserGlobals(async () => jsonError(401, "sign_in_required"));
    try {
      httpMod.setSession({csrf: "csrf-active"});
      const statuses = [];
      await httpMod.streamSnapshot("/admin/ops/stream?time_range=1h", snapSchema, () => {}, s => statuses.push(s));
      assert.equal(env.endedEvents.length, 1);
      assert.equal(statuses.includes("denied"), false);
    } finally {
      httpMod.clearSessionState();
      env.restore();
    }
  }
});
