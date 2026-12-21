import assert from "node:assert/strict";
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath, pathToFileURL} from "node:url";
import ts from "typescript";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");
const tmpRoot = mkdtempSync(join(tmpdir(), "sub2api-standalone-mcp-"));

let mcpLogic;

test.before(async () => {
  mkdirSync(tmpRoot, {recursive: true});
  const srcPath = join(webDir, "src", "features", "standalone", "user", "mcp-logic.ts");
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
    throw new Error(`Transpile failed: ${diagnostics.map(d => d.messageText).join("; ")}`);
  }
  const outPath = join(tmpRoot, "mcp-logic.mjs");
  writeFileSync(outPath, outputText, "utf8");
  mcpLogic = await import(pathToFileURL(outPath).href);
});

test.after(() => {
  try {
    rmSync(tmpRoot, {recursive: true, force: true});
  } catch {
    // Cleanup errors must not mask test failures.
  }
});

const CHALLENGE = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG";
const RESOURCE = "https://site.example.test/api/v1/mcp";
const REDIRECT = "http://127.0.0.1:54123/callback";

function makeSearch(overrides = {}) {
  const q = new URLSearchParams({
    response_type: "code",
    client_id: "mcp_client_01",
    redirect_uri: REDIRECT,
    code_challenge: CHALLENGE,
    code_challenge_method: "S256",
    resource: RESOURCE,
    scope: "mcp",
    state: "st-1",
    ...overrides,
  });
  return "?" + q.toString();
}

test("parseMCPAuthorizationQuery validates PKCE S256 params and rejects dirty/duplicate/unknown inputs", () => {
  const parsed = mcpLogic.parseMCPAuthorizationQuery(makeSearch());
  assert.equal(parsed.response_type, "code");
  assert.equal(parsed.client_id, "mcp_client_01");
  assert.equal(parsed.code_challenge_method, "S256");
  assert.equal(parsed.scope, "mcp");
  assert.equal(parsed.state, "st-1");

  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch() + "&extra=1"));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch() + "&client_id=dup"));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({response_type: "token"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({code_challenge_method: "plain"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({code_challenge: "too-short"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({scope: "admin"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({resource: "http://evil.example.test/api/v1/mcp"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({redirect_uri: "javascript:alert(1)"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({redirect_uri: "http://user:pass@127.0.0.1/cb"})));
  assert.throws(() => mcpLogic.parseMCPAuthorizationQuery(makeSearch({state: "x".repeat(4097)})));
});

test("validateMCPConsentPreview and validateMCPAuthorizeRedirect block parameter confusion and hijacking", () => {
  const req = mcpLogic.parseMCPAuthorizationQuery(makeSearch());
  const okConsent = {
    client_id: "mcp_client_01",
    client_name: "Claude Desktop",
    redirect_uri: REDIRECT,
    resource: RESOURCE,
    scope: "mcp",
  };
  assert.doesNotThrow(() => mcpLogic.validateMCPConsentPreview(okConsent, req));
  assert.throws(() => mcpLogic.validateMCPConsentPreview({...okConsent, client_id: "other"}, req));
  assert.throws(() => mcpLogic.validateMCPConsentPreview({...okConsent, redirect_uri: "http://127.0.0.1:54123/evil"}, req));
  assert.throws(() => mcpLogic.validateMCPConsentPreview({...okConsent, scope: "admin"}, req));

  assert.doesNotThrow(() => mcpLogic.validateMCPAuthorizeRedirect(`${REDIRECT}?code=abc&state=st-1`, REDIRECT));
  assert.throws(() => mcpLogic.validateMCPAuthorizeRedirect("https://evil.example.test/callback?code=abc", REDIRECT));
  assert.throws(() => mcpLogic.validateMCPAuthorizeRedirect("http://127.0.0.1:54123/other?code=abc", REDIRECT));
  assert.throws(() => mcpLogic.validateMCPAuthorizeRedirect(`${REDIRECT}?code=abc#frag`, REDIRECT));
});

test("grant status and forced admin-write TOTP predicates behave accurately", () => {
  const now = Date.parse("2026-12-21T00:00:00Z");
  assert.equal(mcpLogic.getMCPGrantStatus({revoked_at: null, invalidated: false, expires_at: "2027-01-01T00:00:00Z"}, now), "active");
  assert.equal(mcpLogic.getMCPGrantStatus({revoked_at: "2026-12-20T00:00:00Z", invalidated: false, expires_at: "2027-01-01T00:00:00Z"}, now), "revoked");
  assert.equal(mcpLogic.getMCPGrantStatus({revoked_at: null, invalidated: true, expires_at: "2027-01-01T00:00:00Z"}, now), "invalidated");
  assert.equal(mcpLogic.getMCPGrantStatus({revoked_at: null, invalidated: false, expires_at: "2026-12-20T00:00:00Z"}, now), "expired");
  assert.equal(mcpLogic.needsMCPForcedTotp(true, "admin", false), true);
  assert.equal(mcpLogic.needsMCPForcedTotp(true, "admin", true), false);
  assert.equal(mcpLogic.needsMCPForcedTotp(false, "admin", false), false);
  assert.equal(mcpLogic.needsMCPForcedTotp(true, "user", false), false);
});
