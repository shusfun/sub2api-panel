package platform

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/site"
)

// OperatorTOTPAAD returns the domain-separated associated data used to bind
// encrypted TOTP secrets to the operator's normalized email address.
func OperatorTOTPAAD(email string) string {
	return "operator-totp:" + strings.ToLower(strings.TrimSpace(email))
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// CountOperators returns the number of persisted console operator accounts.
func CountOperators(ctx context.Context, db *ent.Client) (int, error) {
	if db == nil {
		return 0, Fail(503, "service_unavailable")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return db.Operator.Query().Count(dbCtx)
}

// LoadOperatorPrincipal loads an operator and its site grants from PostgreSQL.
func LoadOperatorPrincipal(ctx context.Context, db *ent.Client, operatorID int64) (OperatorPrincipal, error) {
	if db == nil || operatorID <= 0 {
		return OperatorPrincipal{}, Fail(401, "sign_in_required")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	op, err := db.Operator.Get(dbCtx, int(operatorID))
	if ent.IsNotFound(err) {
		return OperatorPrincipal{}, Fail(401, "sign_in_required")
	}
	if err != nil {
		return OperatorPrincipal{}, Fail(503, "service_unavailable")
	}
	if string(op.Status) != OperatorStatusActive {
		return OperatorPrincipal{}, Fail(403, "not_allowed")
	}
	grantRows, err := db.OperatorSiteGrant.Query().
		Where(operatorsitegrant.OperatorIDEQ(int64(op.ID))).
		All(dbCtx)
	if err != nil {
		return OperatorPrincipal{}, Fail(503, "service_unavailable")
	}
	grants := make([]OperatorGrant, 0, len(grantRows))
	for _, g := range grantRows {
		grants = append(grants, OperatorGrant{
			RoleCode: string(g.RoleCode),
			SiteID:   g.SiteID,
		})
	}
	return OperatorPrincipal{
		ID:          int64(op.ID),
		Email:       op.Email,
		DisplayName: op.DisplayName,
		RoleCode:    string(op.RoleCode),
		Status:      string(op.Status),
		TOTPEnabled: op.TotpEnabled,
		Grants:      grants,
	}, nil
}

// ResolveGrantSiteKeys resolves positive site IDs in grants to their unique non-empty
// site_key values via Ent. Global (SiteID == 0) and negative entries are skipped.
// Missing or invalid site_key records are omitted so BuildPermissionSnapshot fails closed.
func ResolveGrantSiteKeys(ctx context.Context, db *ent.Client, grants []OperatorGrant) (map[int64]string, error) {
	seen := make(map[int64]struct{})
	ids := make([]int, 0, len(grants))
	for _, g := range grants {
		if g.SiteID <= 0 {
			continue
		}
		if int64(int(g.SiteID)) != g.SiteID {
			continue
		}
		if _, ok := seen[g.SiteID]; ok {
			continue
		}
		seen[g.SiteID] = struct{}{}
		ids = append(ids, int(g.SiteID))
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if db == nil {
		return nil, Fail(503, "service_unavailable")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := db.Site.Query().
		Where(site.IDIn(ids...)).
		Select(site.FieldID, site.FieldSiteKey).
		All(dbCtx)
	if err != nil {
		return nil, Fail(503, "service_unavailable")
	}
	out := make(map[int64]string, len(rows))
	for _, row := range rows {
		if IsFleetSegmentID(row.SiteKey) {
			out[int64(row.ID)] = row.SiteKey
		}
	}
	return out, nil
}

// VerifyOperatorTOTP performs strict fail-closed TOTP verification against the
// console's own Operator row, enforcing monotonic replay protection.
// Any missing DB, missing/disabled TOTP, decryption error, invalid code, or DB
// update failure results in denial.
func VerifyOperatorTOTP(ctx context.Context, db *ent.Client, box *SecretBox, operatorID int64, code string, now time.Time) error {
	if db == nil || box == nil {
		return Fail(403, "totp_required")
	}
	if operatorID <= 0 || !OTPPattern.MatchString(strings.TrimSpace(code)) {
		return Fail(403, "totp_required")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	op, err := db.Operator.Get(dbCtx, int(operatorID))
	if err != nil {
		return Fail(403, "totp_required")
	}
	if string(op.Status) != OperatorStatusActive || !op.TotpEnabled || op.TotpSecretEnc == "" {
		return Fail(403, "totp_required")
	}
	secretBytes, err := box.Open(OperatorTOTPAAD(op.Email), op.TotpSecretEnc)
	if err != nil {
		return Fail(403, "totp_required")
	}
	step, ok := VerifyTOTP(string(secretBytes), code, now, op.TotpLastStep)
	if !ok {
		return Fail(403, "totp_required")
	}
	// Atomically advance totp_last_step so concurrent replays of the same code fail.
	updated, err := db.Operator.Update().
		Where(
			operator.IDEQ(op.ID),
			operator.TotpLastStepLT(step),
		).
		SetTotpLastStep(step).
		SetUpdatedAt(now.Unix()).
		Save(dbCtx)
	if err != nil || updated == 0 {
		return Fail(403, "totp_required")
	}
	return nil
}

// FindOperatorByEmail fetches an operator row by normalized email address.
func FindOperatorByEmail(ctx context.Context, db *ent.Client, email string) (*ent.Operator, error) {
	if db == nil {
		return nil, Fail(503, "service_unavailable")
	}
	norm := NormalizeEmail(email)
	if !ValidEmail(norm) {
		return nil, Fail(401, "login_rejected")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := db.Operator.Query().Where(operator.EmailEQ(norm)).Only(dbCtx)
	if ent.IsNotFound(err) {
		return nil, Fail(401, "login_rejected")
	}
	if err != nil {
		return nil, Fail(503, "service_unavailable")
	}
	return row, nil
}

// FormatOperatorID formats a human-safe operator label for audit logs.
func FormatOperatorID(id int64) string {
	return fmt.Sprintf("op:%d", id)
}
