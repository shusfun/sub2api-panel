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
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-step-up-dialog-"));

let stepUpMod;
let requestedPaths = [];
let currentMode = "center";

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});

  const reactStub = join(tmpRoot, "react-stub.mjs");
  writeFileSync(reactStub, "export const useId = () => 'id'; export const useState = v => [v, () => {}];\n", "utf8");
  const jsxStub = join(tmpRoot, "jsx-stub.mjs");
  writeFileSync(jsxStub, "export const jsx = () => null; export const jsxs = () => null; export const Fragment = Symbol('Fragment');\n", "utf8");
  const httpStub = join(tmpRoot, "http-stub.mjs");
  writeFileSync(httpStub, "export async function api(path) { return {path}; }\n", "utf8");
  const navStub = join(tmpRoot, "nav-stub.mjs");
  writeFileSync(
    navStub,
    "export const __state = { mode: 'center', navigated: [] }; export function getNavigationMode() { return __state.mode; } export function navigatePath(p) { __state.navigated.push(p); }\n",
    "utf8",
  );
  const reqStub = join(tmpRoot, "req-stub.mjs");
  writeFileSync(
    reqStub,
    "export const __calls = []; export function useResource(load, key, enabled, revision) { __calls.push({key, enabled, revision}); return undefined; }\n",
    "utf8",
  );
  const noopStub = join(tmpRoot, "noop-stub.mjs");
  writeFileSync(
    noopStub,
    [
      "export const Button = () => null;",
      "export const ErrorLine = () => null;",
      "export const Feedback = () => null;",
      "export const Field = () => null;",
      "export const Form = () => null;",
      "export const FormActions = () => null;",
      "export const HoldButton = () => null;",
      "export const InsetGroup = () => null;",
      "export const InsetRow = () => null;",
      "export const OtpInput = () => null;",
      "export const Overlay = () => null;",
      "export const PasswordInput = () => null;",
    ].join("\n"),
    "utf8",
  );

  const src = readFileSync(join(webDir, "src", "ui", "patterns", "step-up-dialog.tsx"), "utf8");
  const out = ts.transpileModule(src, {
    fileName: "step-up-dialog.tsx",
    reportDiagnostics: true,
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    },
  });
  if (out.diagnostics?.length) {
    throw new Error(`Transpile failed for step-up-dialog.tsx: ${out.diagnostics.map(d => d.messageText).join("; ")}`);
  }

  const rewritten = out.outputText
    .replaceAll('"zod"', JSON.stringify(zodUrl))
    .replaceAll('"react/jsx-runtime"', JSON.stringify(pathToFileURL(jsxStub).href))
    .replaceAll('"react"', JSON.stringify(pathToFileURL(reactStub).href))
    .replaceAll('"@/lib/http"', JSON.stringify(pathToFileURL(httpStub).href))
    .replaceAll('"@/lib/navigation"', JSON.stringify(pathToFileURL(navStub).href))
    .replaceAll('"@/lib/requests"', JSON.stringify(pathToFileURL(reqStub).href))
    .replaceAll('"../primitives/button"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"./feedback"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"./field"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"./form"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"../primitives/hold-button"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"./inset-group"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"../primitives/otp-input"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"./overlay"', JSON.stringify(pathToFileURL(noopStub).href))
    .replaceAll('"../primitives/password-input"', JSON.stringify(pathToFileURL(noopStub).href));

  const outPath = join(tmpRoot, "step-up-dialog.mjs");
  writeFileSync(outPath, rewritten, "utf8");
  stepUpMod = await import(pathToFileURL(outPath).href);
  requestedPaths = (await import(pathToFileURL(reqStub).href)).__calls;
  const nav = await import(pathToFileURL(navStub).href);
  currentMode = nav.__state;
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

test("resolveStepUpTotpTarget maps center and standalone to their own endpoints and bind pages", () => {
  const center = stepUpMod.resolveStepUpTotpTarget("center");
  assert.equal(center.statusPath, "/settings/totp");
  assert.equal(center.bindPath, "/settings?section=password");

  const standalone = stepUpMod.resolveStepUpTotpTarget("standalone");
  assert.equal(standalone.statusPath, "/user/totp/status");
  assert.equal(standalone.bindPath, "/profile");
});

test("useTotpStatus queries the mode-specific endpoint", () => {
  requestedPaths.length = 0;
  currentMode.mode = "center";
  stepUpMod.useTotpStatus(1, true);
  stepUpMod.useTotpStatus(2, true, "standalone");
  stepUpMod.useTotpStatus(3, true, "center");

  assert.deepEqual(
    requestedPaths.map(item => [item.key, item.enabled, item.revision]),
    [
      ["/settings/totp", true, 1],
      ["/user/totp/status", true, 2],
      ["/settings/totp", true, 3],
    ],
  );
});

test("resolveStepUpState handles center and standalone across bound, unbound, optional, and fail-closed states", () => {
  for (const mode of ["center", "standalone"]) {
    const expectedStatus = mode === "standalone" ? "/user/totp/status" : "/settings/totp";
    const expectedBind = mode === "standalone" ? "/profile" : "/settings?section=password";

    // Bound
    const bound = stepUpMod.resolveStepUpState({
      fallbackMode: "center",
      sessionLoading: false,
      sessionValue: {mode, step_up_enabled: true},
      totpLoading: false,
      totpValue: {enabled: true, feature_enabled: true},
    });
    assert.equal(bound.targetMode, mode);
    assert.equal(bound.target.statusPath, expectedStatus);
    assert.equal(bound.target.bindPath, expectedBind);
    assert.equal(bound.needTotp, true);
    assert.equal(bound.totpBound, true);
    assert.equal(bound.totpUnbound, false);
    assert.equal(bound.readyToRenderForm, true);

    // Unbound
    const unbound = stepUpMod.resolveStepUpState({
      fallbackMode: "center",
      sessionLoading: false,
      sessionValue: {mode, step_up_enabled: true},
      totpLoading: false,
      totpValue: {enabled: false, feature_enabled: true},
    });
    assert.equal(unbound.targetMode, mode);
    assert.equal(unbound.target.statusPath, expectedStatus);
    assert.equal(unbound.target.bindPath, expectedBind);
    assert.equal(unbound.needTotp, true);
    assert.equal(unbound.totpBound, false);
    assert.equal(unbound.totpUnbound, true);
    assert.equal(unbound.readyToRenderForm, false);

    // Step-up disabled skips TOTP check
    const noStepUp = stepUpMod.resolveStepUpState({
      fallbackMode: "center",
      sessionLoading: false,
      sessionValue: {mode, step_up_enabled: false},
      totpLoading: false,
      totpValue: undefined,
    });
    assert.equal(noStepUp.needTotp, false);
    assert.equal(noStepUp.totpFailed, false);
    assert.equal(noStepUp.readyToRenderForm, true);

    // Fail-closed on session failure
    const sessionFail = stepUpMod.resolveStepUpState({
      fallbackMode: mode,
      sessionLoading: false,
      sessionError: "network error",
      totpLoading: false,
      totpValue: {enabled: true, feature_enabled: true},
    });
    assert.equal(sessionFail.sessionFailed, true);
    assert.equal(sessionFail.needTotp, true);
    assert.equal(sessionFail.readyToRenderForm, false);

    // Fail-closed on totp status failure
    const totpFail = stepUpMod.resolveStepUpState({
      fallbackMode: "center",
      sessionLoading: false,
      sessionValue: {mode, step_up_enabled: true},
      totpLoading: false,
      totpError: "upstream unavailable",
    });
    assert.equal(totpFail.totpFailed, true);
    assert.equal(totpFail.totpBound, false);
    assert.equal(totpFail.totpUnbound, false);
    assert.equal(totpFail.readyToRenderForm, false);
  }
});
