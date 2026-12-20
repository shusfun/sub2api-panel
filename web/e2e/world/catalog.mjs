/**
 * Sub2API Panel World Model — Authoritative Route Catalog & State Machines.
 *
 * Every public, callback, user workspace, and admin workspace route in
 * web/src/app/route.ts MUST appear here with an owning sweep domain so
 * full-panel E2E coverage is measured objectively against 100% of the surface.
 */

export const WORLD_ROUTES = Object.freeze([
  // ── Domain 1: Auth, Public Pages & User Workspace ─────────────────────────
  {path: "/", kind: "public", domain: "domain-1-auth-user", roles: ["guest", "user", "admin"]},
  {path: "/login", kind: "public", domain: "domain-1-auth-user", roles: ["guest"]},
  {path: "/register", kind: "public", domain: "domain-1-auth-user", roles: ["guest"]},
  {path: "/email-verify", kind: "public", domain: "domain-1-auth-user", roles: ["guest"]},
  {path: "/forgot-password", kind: "public", domain: "domain-1-auth-user", roles: ["guest"]},
  {path: "/reset-password", kind: "public", domain: "domain-1-auth-user", roles: ["guest"]},
  {path: "/auth/callback", kind: "public", domain: "domain-1-auth-user", roles: ["guest"]},
  {path: "/patrol", kind: "public", domain: "domain-1-auth-user", roles: ["guest", "user", "admin"]},
  {path: "/key-usage", kind: "public", domain: "domain-1-auth-user", roles: ["guest", "user", "admin"]},
  {path: "/model-plaza", kind: "shared", domain: "domain-1-auth-user", roles: ["guest", "user", "admin"]},
  {path: "/keys", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "subadmin", "admin"]},
  {path: "/settings", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/purchase", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/payment/result", kind: "callback", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/affiliate", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/mcp", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/oauth/mcp/authorize", kind: "callback", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/batch-image", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "admin"]},
  {path: "/announcements", kind: "workspace", domain: "domain-1-auth-user", roles: ["user", "admin"]},

  // ── Domain 2: Pool, Routing & Scheduling Control Plane ────────────────────
  {path: "/admin/accounts", kind: "workspace", domain: "domain-2-pool-routing", roles: ["admin"]},
  {path: "/admin/groups", kind: "workspace", domain: "domain-2-pool-routing", roles: ["admin"]},
  {path: "/admin/proxies", kind: "workspace", domain: "domain-2-pool-routing", roles: ["admin"]},
  {path: "/admin/channels", kind: "workspace", domain: "domain-2-pool-routing", roles: ["admin"]},
  {path: "/admin/upstream-rules", kind: "workspace", domain: "domain-2-pool-routing", roles: ["admin"]},

  // ── Domain 3: Observability, Patrol & Billing/Profit ──────────────────────
  {path: "/admin/ops", kind: "workspace", domain: "domain-3-observe-billing", roles: ["admin"]},
  {path: "/channels/status", kind: "workspace", domain: "domain-3-observe-billing", roles: ["user", "admin"]},
  {path: "/usage", kind: "workspace", domain: "domain-3-observe-billing", roles: ["user", "admin"]},
  {path: "/admin/redeem", kind: "workspace", domain: "domain-3-observe-billing", roles: ["admin"]},
  {path: "/admin/orders", kind: "workspace", domain: "domain-3-observe-billing", roles: ["admin"]},
  {path: "/admin/affiliates", kind: "workspace", domain: "domain-3-observe-billing", roles: ["admin"]},

  // ── Domain 4: Users, Governance, Plugins, Backups & Site Settings ─────────
  {path: "/admin/users", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/subscriptions", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/risk-control", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/audit-logs", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/announcements", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/plugins", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/backups", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
  {path: "/admin/settings", kind: "workspace", domain: "domain-4-governance-cross", roles: ["admin"]},
]);

export const WORLD_STATE_MACHINES = Object.freeze([
  {
    id: "session-lifecycle",
    domain: "domain-1-auth-user",
    states: ["anonymous", "pending_2fa", "active_default_7d", "active_remember_14d", "slid_renewed", "revoked"],
    invariants: [
      "Cookie is HttpOnly + SameSite=Lax (sub2api_panel_session); no browser IndexedDB key required",
      "Reload and backend restart preserve active session in PostgreSQL panel_sessions",
      "Active devices list shows current session and revoking other devices invalidates them immediately",
      "Unauthenticated or revoked requests return 401 sign_in_required; CSRF mismatch returns 403",
    ],
  },
  {
    id: "pool-account-ledger",
    domain: "domain-2-pool-routing",
    states: ["active", "cooldown", "disabled", "reconciled"],
    invariants: [
      "Never expose raw numeric account IDs (#49) in high-density tables",
      "Detail left-TOC anchors scroll smoothly inside unified container and persist URL tab/query",
      "SaveBar appears only when form has unsaved edits",
      "Single USD currency formatting ($), never US$",
    ],
  },
  {
    id: "observe-profit-patrol",
    domain: "domain-3-observe-billing",
    states: ["connecting", "live", "paused_hidden", "reconnecting", "patrol_passed", "patrol_failed"],
    invariants: [
      "Redeem/promo codes are plaintext only at creation time and strictly masked in list/history",
      "Net profit calculation matches shadow ledger multiplier-aware cost",
      "Public patrol API leaks zero upstream credentials, URLs, or internal keys",
    ],
  },
  {
    id: "governance-cross-role",
    domain: "domain-4-governance-cross",
    states: ["user_only", "subadmin_granted", "subadmin_revoked", "admin_step_up"],
    invariants: [
      "Admin managing user keys sees masked values only; owner can copy own created key",
      "Subadmin grant quotas and revocation take effect immediately across browser contexts",
      "Non-admin users navigating to any /admin/* route are denied with zero admin API leakage",
    ],
  },
]);
