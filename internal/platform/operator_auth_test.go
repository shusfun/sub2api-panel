package platform

import (
	"context"
	"errors"
	"slices"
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

	snap := BuildPermissionSnapshot(opSite1)
	if len(snap.RoleRules[RoleOwner]) != len(AllActions) || len(snap.Effective) != 1 || snap.Effective[0].SiteID != 1 {
		t.Fatalf("unexpected permission snapshot: %+v", snap)
	}
}
