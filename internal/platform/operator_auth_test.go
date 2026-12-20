package platform

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashAndVerifyArgon2id(t *testing.T) {
	if _, err := HashPassword("short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("expected ErrWeakPassword, got %v", err)
	}
	encoded, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("correct-horse-battery-staple", encoded) {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword("wrong-password-123456", encoded) {
		t.Fatal("expected wrong password to fail")
	}
	// Extreme/malformed hashes must be rejected safely.
	for _, bad := range []string{
		"",
		"$bcrypt$v=1$m=65536,t=3,p=2$aa$bb",
		"$argon2id$v=19$m=99999999,t=3,p=2$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=18$m=65536,t=3,p=2$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaA",
	} {
		if VerifyPassword("correct-horse-battery-staple", bad) {
			t.Fatalf("expected malformed hash %q to fail", bad)
		}
	}
}

func TestTOTPVerifyAndReplayProtection(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret failed: %v", err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 15, 0, time.UTC)
	code, err := ComputeTOTP(secret, now)
	if err != nil {
		t.Fatalf("ComputeTOTP failed: %v", err)
	}
	step, ok := VerifyTOTP(secret, code, now, 0)
	if !ok || step <= 0 {
		t.Fatalf("expected valid TOTP code, got step=%d ok=%v", step, ok)
	}
	// Replay of the exact same step must be rejected.
	if _, ok := VerifyTOTP(secret, code, now, step); ok {
		t.Fatal("expected replayed TOTP code to be rejected")
	}
	// Adjacent window (+1 step) succeeds.
	nextCode, _ := ComputeTOTP(secret, now.Add(30*time.Second))
	if nextStep, ok := VerifyTOTP(secret, nextCode, now, step); !ok || nextStep != step+1 {
		t.Fatalf("expected +1 step to succeed, got nextStep=%d ok=%v", nextStep, ok)
	}
	// Malformed codes must fail.
	for _, bad := range []string{"", "12345", "abcdef", "0000000"} {
		if _, ok := VerifyTOTP(secret, bad, now, 0); ok {
			t.Fatalf("expected malformed code %q to fail", bad)
		}
	}
}

func TestSecretBoxAADBinding(t *testing.T) {
	box := NewSecretBox("0123456789abcdef0123456789abcdef-box-secret")
	enc := box.Seal("operator-totp:admin@example.test", []byte("JBSWY3DPEHPK3PXP"))
	plain, err := box.Open("operator-totp:admin@example.test", enc)
	if err != nil || string(plain) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("Open failed: plain=%q err=%v", plain, err)
	}
	if _, err := box.Open("operator-totp:other@example.test", enc); err == nil {
		t.Fatal("expected wrong AAD to fail decryption")
	}
}

func TestVerifyOperatorTOTPFailClosed(t *testing.T) {
	box := NewSecretBox("0123456789abcdef0123456789abcdef-box-secret")
	now := time.Now()
	if err := VerifyOperatorTOTP(context.Background(), nil, box, 1, "123456", now); err == nil {
		t.Fatal("expected nil DB to fail closed")
	}
	if err := VerifyOperatorTOTP(context.Background(), nil, nil, 1, "123456", now); err == nil {
		t.Fatal("expected nil box to fail closed")
	}
}

func TestInitTokensSingleUseExpiryAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for _, useKV := range []bool{false, true} {
		name := "memory"
		var kv KV
		if useKV {
			name = "kv"
			kv = newFakeKV()
		}
		t.Run(name, func(t *testing.T) {
			store := NewInitTokens(kv)
			tok, exp, err := store.Issue(context.Background(), now)
			if err != nil {
				t.Fatalf("Issue failed: %v", err)
			}
			if !exp.Equal(now.Add(InitTokenTTL)) || InitTokenTTL != 30*time.Minute {
				t.Fatalf("expected 30m TTL, got exp=%v ttl=%v", exp, InitTokenTTL)
			}
			// Wrong guess must NOT burn the real token.
			if err := store.Consume(context.Background(), "wrong-token-1234567890", now.Add(time.Minute)); err == nil {
				t.Fatal("expected wrong token to fail")
			}
			if err := store.Consume(context.Background(), tok, now.Add(2*time.Minute)); err != nil {
				t.Fatalf("expected valid token to succeed after wrong guess: %v", err)
			}
			// Second use must fail.
			if err := store.Consume(context.Background(), tok, now.Add(3*time.Minute)); err == nil {
				t.Fatal("expected second Consume to fail")
			}
			// Expired token must fail.
			expTok, _, err := store.Issue(context.Background(), now)
			if err != nil {
				t.Fatalf("Issue 2 failed: %v", err)
			}
			if err := store.Consume(context.Background(), expTok, now.Add(InitTokenTTL+time.Second)); err == nil {
				t.Fatal("expected expired token to fail")
			}
		})
	}
}

func TestCanPermissionTruthTable(t *testing.T) {
	owner := OperatorPrincipal{ID: 1, RoleCode: RoleOwner, Status: OperatorStatusActive}
	disabledOwner := OperatorPrincipal{ID: 2, RoleCode: RoleOwner, Status: OperatorStatusDisabled}
	opSite1 := OperatorPrincipal{
		ID:       3,
		RoleCode: RoleOperator,
		Status:   OperatorStatusActive,
		Grants:   []OperatorGrant{{RoleCode: RoleOperator, SiteID: 1}},
	}
	opAll := OperatorPrincipal{
		ID:       4,
		RoleCode: RoleOperator,
		Status:   OperatorStatusActive,
		Grants:   []OperatorGrant{{RoleCode: RoleOperator, SiteID: 0}},
	}
	viewerSite1 := OperatorPrincipal{
		ID:       5,
		RoleCode: RoleViewer,
		Status:   OperatorStatusActive,
		Grants:   []OperatorGrant{{RoleCode: RoleViewer, SiteID: 1}},
	}
	issuerSite2 := OperatorPrincipal{
		ID:       6,
		RoleCode: RoleIssuer,
		Status:   OperatorStatusActive,
		Grants:   []OperatorGrant{{RoleCode: RoleIssuer, SiteID: 2}},
	}
	noGrant := OperatorPrincipal{
		ID:       7,
		RoleCode: RoleOperator,
		Status:   OperatorStatusActive,
	}

	cases := []struct {
		op     OperatorPrincipal
		action string
		siteID int64
		want   bool
	}{
		{owner, ActionSystemSettings, 0, true},
		{owner, ActionCodeIssue, 99, true},
		{owner, "unknown.action", 0, false},
		{owner, ActionSiteRead, -1, false},
		{disabledOwner, ActionSiteRead, 0, false},

		{opSite1, ActionSiteRead, 1, true},
		{opSite1, ActionSiteWrite, 1, true},
		{opSite1, ActionBatchExecute, 1, true},
		{opSite1, ActionSiteWrite, 2, false},
		{opSite1, ActionSiteWrite, 0, false},
		{opSite1, ActionUpgradeExecute, 1, false},
		{opSite1, ActionOperatorManage, 0, false},
		{opSite1, ActionCodeIssue, 1, false},

		{opAll, ActionSiteWrite, 0, true},
		{opAll, ActionSiteWrite, 42, true},
		{opAll, ActionSystemSettings, 0, false},

		{viewerSite1, ActionSiteRead, 1, true},
		{viewerSite1, ActionAuditRead, 1, true},
		{viewerSite1, ActionSiteWrite, 1, false},
		{viewerSite1, ActionUserRead, 2, false},
		{viewerSite1, ActionAuditRead, 0, false},

		{issuerSite2, ActionSiteRead, 2, true},
		{issuerSite2, ActionCodeIssue, 2, true},
		{issuerSite2, ActionCodeIssue, 1, false},
		{issuerSite2, ActionAuditRead, 2, false},
		{issuerSite2, ActionPoolRead, 2, false},

		{noGrant, ActionSiteRead, 1, false},
	}

	for _, tc := range cases {
		got := Can(tc.op, tc.action, tc.siteID)
		if got != tc.want {
			t.Errorf("Can(op=%d/%s, %q, %d) = %v, want %v", tc.op.ID, tc.op.RoleCode, tc.action, tc.siteID, got, tc.want)
		}
	}

	if all, ids := AllowedSiteIDs(owner, ActionAuditRead); !all || ids != nil {
		t.Fatalf("expected owner AllowedSiteIDs=(true,nil), got (%v,%v)", all, ids)
	}
	if all, ids := AllowedSiteIDs(viewerSite1, ActionAuditRead); all || !slices.Equal(ids, []int64{1}) {
		t.Fatalf("expected viewer AllowedSiteIDs=(false,[1]), got (%v,%v)", all, ids)
	}
	if CanAny(issuerSite2, ActionAuditRead) {
		t.Fatal("expected issuer CanAny(audit.read)=false")
	}

	snap := BuildPermissionSnapshot(opSite1, map[int64]string{1: "site-alpha"})
	if len(snap.RoleRules[RoleOwner]) != len(AllActions) || len(snap.Effective) != 1 || snap.Effective[0].SiteKey != "site-alpha" {
		t.Fatalf("unexpected permission snapshot: %+v", snap)
	}
}

func TestPermissionTruthTableAndSnapshotFailClosed(t *testing.T) {
	type siteFixture struct {
		ID      int64  `json:"id"`
		SiteKey string `json:"site_key"`
	}
	type expectedRule struct {
		RoleCode string `json:"role_code"`
		SiteKey  string `json:"site_key"`
	}
	type opFixture struct {
		ID                int64           `json:"id"`
		RoleCode          string          `json:"role_code"`
		Status            string          `json:"status"`
		Grants            []OperatorGrant `json:"grants"`
		ExpectedEffective []expectedRule  `json:"expected_effective"`
	}
	type permCase struct {
		Op      string `json:"op"`
		Action  string `json:"action"`
		SiteID  int64  `json:"site_id"`
		SiteKey string `json:"site_key"`
		Want    bool   `json:"want"`
	}
	type canAnyCase struct {
		Op     string `json:"op"`
		Action string `json:"action"`
		Want   bool   `json:"want"`
	}
	type truthTable struct {
		Sites       []siteFixture        `json:"sites"`
		AllActions  []string             `json:"all_actions"`
		RoleRules   map[string][]string  `json:"role_rules"`
		Operators   map[string]opFixture `json:"operators"`
		Cases       []permCase           `json:"cases"`
		CanAnyCases []canAnyCase         `json:"can_any_cases"`
	}

	raw, err := os.ReadFile(filepath.Join("testdata", "permission_truth_table.json"))
	if err != nil {
		t.Fatalf("read shared truth table: %v", err)
	}
	var tbl truthTable
	if err := json.Unmarshal(raw, &tbl); err != nil {
		t.Fatalf("unmarshal shared truth table: %v", err)
	}

	if !slices.Equal(tbl.AllActions, AllActions) {
		t.Fatalf("truth table all_actions drifted from platform.AllActions: got %v want %v", tbl.AllActions, AllActions)
	}
	for role, actions := range RoleRuleTable {
		if !slices.Equal(tbl.RoleRules[role], actions) {
			t.Fatalf("truth table role_rules[%q] drifted: got %v want %v", role, tbl.RoleRules[role], actions)
		}
	}

	siteKeys := make(map[int64]string, len(tbl.Sites))
	for _, s := range tbl.Sites {
		siteKeys[s.ID] = s.SiteKey
	}

	ops := make(map[string]OperatorPrincipal, len(tbl.Operators))
	for name, f := range tbl.Operators {
		op := OperatorPrincipal{
			ID:       f.ID,
			RoleCode: f.RoleCode,
			Status:   f.Status,
			Grants:   f.Grants,
		}
		ops[name] = op

		snap := BuildPermissionSnapshot(op, siteKeys)
		encoded, err := json.Marshal(snap)
		if err != nil {
			t.Fatalf("marshal snapshot for %s: %v", name, err)
		}
		if strings.Contains(string(encoded), `"site_id"`) {
			t.Fatalf("snapshot for %s leaked legacy site_id: %s", name, string(encoded))
		}
		if len(snap.Effective) != len(f.ExpectedEffective) {
			t.Fatalf("snapshot effective len for %s = %d, want %d (%+v)", name, len(snap.Effective), len(f.ExpectedEffective), snap.Effective)
		}
		for i, want := range f.ExpectedEffective {
			got := snap.Effective[i]
			if got.RoleCode != want.RoleCode || got.SiteKey != want.SiteKey {
				t.Fatalf("snapshot effective[%d] for %s = %+v, want %+v", i, name, got, want)
			}
			if !slices.Equal(got.Actions, RoleRuleTable[want.RoleCode]) {
				t.Fatalf("snapshot effective[%d].Actions for %s = %v, want %v", i, name, got.Actions, RoleRuleTable[want.RoleCode])
			}
		}
	}

	for _, tc := range tbl.Cases {
		op := ops[tc.Op]
		if got := Can(op, tc.Action, tc.SiteID); got != tc.Want {
			t.Errorf("Can(%s, %q, %d) = %v, want %v", tc.Op, tc.Action, tc.SiteID, got, tc.Want)
		}
		checkErr := CheckAccess(op, tc.Action, tc.SiteID)
		if tc.Want && checkErr != nil {
			t.Errorf("CheckAccess(%s, %q, %d) returned unexpected error: %v", tc.Op, tc.Action, tc.SiteID, checkErr)
		}
		if !tc.Want {
			var prob *Problem
			if !errors.As(checkErr, &prob) || prob.Status != 403 || prob.Code != "not_allowed" {
				t.Errorf("CheckAccess(%s, %q, %d) = %v, want 403 not_allowed", tc.Op, tc.Action, tc.SiteID, checkErr)
			}
		}
	}

	for _, tc := range tbl.CanAnyCases {
		if got := CanAny(ops[tc.Op], tc.Action); got != tc.Want {
			t.Errorf("CanAny(%s, %q) = %v, want %v", tc.Op, tc.Action, got, tc.Want)
		}
	}

	// Unresolved, empty, or invalid site_key mappings must fail closed and never downgrade to global "".
	failClosedOp := OperatorPrincipal{
		ID:       90,
		RoleCode: RoleOperator,
		Status:   OperatorStatusActive,
		Grants: []OperatorGrant{
			{RoleCode: RoleOperator, SiteID: 404}, // missing
			{RoleCode: RoleOperator, SiteID: 500}, // empty
			{RoleCode: RoleOperator, SiteID: 501}, // invalid characters
			{RoleCode: RoleViewer, SiteID: 1},     // valid control
		},
	}
	snap := BuildPermissionSnapshot(failClosedOp, map[int64]string{
		1:   "site-alpha",
		500: "",
		501: "bad key!",
	})
	if len(snap.Effective) != 1 || snap.Effective[0].RoleCode != RoleViewer || snap.Effective[0].SiteKey != "site-alpha" {
		t.Fatalf("expected only valid site-alpha rule to survive fail-closed resolution, got %+v", snap.Effective)
	}
}

func TestResolveGrantSiteKeysNilDBBehavior(t *testing.T) {
	keys, err := ResolveGrantSiteKeys(context.Background(), nil, []OperatorGrant{{RoleCode: RoleOperator, SiteID: 0}})
	if err != nil || keys != nil {
		t.Fatalf("expected global-only grants to avoid DB lookup, got keys=%v err=%v", keys, err)
	}
	_, err = ResolveGrantSiteKeys(context.Background(), nil, []OperatorGrant{{RoleCode: RoleOperator, SiteID: 1}})
	var prob *Problem
	if !errors.As(err, &prob) || prob.Status != 503 || prob.Code != "service_unavailable" {
		t.Fatalf("expected nil DB with positive site_id grant to fail closed 503, got %v", err)
	}
}
