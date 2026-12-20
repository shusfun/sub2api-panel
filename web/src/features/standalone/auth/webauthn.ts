// Browser-only WebAuthn helpers for standalone passkey login.

function decodeBase64URL(input: string): Uint8Array {
  const normalized = input.replace(/-/g, "+").replace(/_/g, "/");
  const pad = "=".repeat((4 - (normalized.length % 4)) % 4);
  const bin = atob(normalized + pad);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i += 1) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

function encodeBase64URL(buf: ArrayBuffer): string {
  const bytes = new Uint8Array(buf);
  let binary = "";
  for (let i = 0; i < bytes.length; i += 1) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function isWebAuthnSupported(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.PublicKeyCredential === "function" &&
    typeof navigator !== "undefined" &&
    typeof navigator.credentials?.get === "function"
  );
}

export function prepareWebAuthnGetOptions(
  raw: Record<string, unknown>,
): PublicKeyCredentialRequestOptions {
  const inner = (raw.publicKey && typeof raw.publicKey === "object"
    ? (raw.publicKey as Record<string, unknown>)
    : raw);
  const allowRaw = Array.isArray(inner.allowCredentials) ? inner.allowCredentials : [];
  const allowCredentials: PublicKeyCredentialDescriptor[] = [];
  for (const item of allowRaw) {
    if (!item || typeof item !== "object") continue;
    const entry = item as Record<string, unknown>;
    if (typeof entry.id !== "string" || !entry.id) continue;
    allowCredentials.push({
      type: "public-key",
      id: decodeBase64URL(entry.id) as BufferSource,
      transports: Array.isArray(entry.transports)
        ? (entry.transports as AuthenticatorTransport[])
        : undefined,
    });
  }
  return {
    challenge: decodeBase64URL(String(inner.challenge ?? "")) as BufferSource,
    timeout: typeof inner.timeout === "number" && inner.timeout > 0 ? inner.timeout : 60000,
    rpId: typeof inner.rpId === "string" && inner.rpId ? inner.rpId : undefined,
    userVerification: (inner.userVerification as UserVerificationRequirement | undefined) ?? "preferred",
    allowCredentials: allowCredentials.length > 0 ? allowCredentials : undefined,
  };
}

export function serializeWebAuthnAssertion(cred: PublicKeyCredential): Record<string, unknown> {
  const resp = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: encodeBase64URL(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: encodeBase64URL(resp.clientDataJSON),
      authenticatorData: encodeBase64URL(resp.authenticatorData),
      signature: encodeBase64URL(resp.signature),
      userHandle: resp.userHandle ? encodeBase64URL(resp.userHandle) : null,
    },
  };
}
