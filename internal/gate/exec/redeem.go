package exec

import (
	"context"
	"encoding/json"
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

const (
	maxRedeemIssueCents int64 = 100_000_000 // $1,000,000 (migrated from internal/issuer)
	minRedeemDays             = 1
	maxRedeemDays             = 3650
)

type redeemIssuePayload struct {
	Kind          string `json:"kind"`
	AmountCents   int64  `json:"amount_cents"`
	ExpiresInDays *int   `json:"expires_in_days,omitempty"`
}

type redeemIssueResult struct {
	CodeID      int64  `json:"code_id"`
	Kind        string `json:"kind"`
	AmountCents int64  `json:"amount_cents"`
	Code        string `json:"code,omitempty"`
	Replayed    bool   `json:"replayed,omitempty"`
}

type officialIssuedCode struct {
	ID    int64       `json:"id"`
	Code  string      `json:"code"`
	Kind  string      `json:"type"`
	Value json.Number `json:"value"`
}

// handleRedeemIssue migrates redeem code generation and verification from
// internal/issuer/issue.go, comparing amounts in exact integer cents via
// json.Number + big.Rat instead of floating-point equality.
// Plaintext code is returned strictly once and never logged or cached.
func (rt *runtime) handleRedeemIssue(ctx context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, json.RawMessage, error) {
	var in redeemIssuePayload
	if err := decodeStrict(cmd.Payload, &in); err != nil {
		return nil, nil, err
	}
	validBalance := in.Kind == "balance" && in.AmountCents > 0 && in.AmountCents <= maxRedeemIssueCents
	validInvite := in.Kind == "invitation" && in.AmountCents == 0
	if !validBalance && !validInvite {
		return nil, nil, newCmdError(errCodeInvalidInput, "invalid redeem kind or amount_cents", false)
	}

	days := 30
	if in.Kind == "invitation" {
		days = 7
		var settings struct {
			Enabled *bool `json:"invitation_code_enabled"`
		}
		if err := rt.official.doJSON(ctx, http.MethodGet, "/settings/public", "", nil, &settings); err != nil {
			return nil, nil, err
		}
		if settings.Enabled == nil {
			return nil, nil, newCmdError(errCodeInvalidResponse, "missing invitation_code_enabled setting", false)
		}
		if !*settings.Enabled {
			return nil, nil, newCmdError(errCodeNotAllowed, "invitation codes are disabled on site", false)
		}
	}
	if in.ExpiresInDays != nil {
		if *in.ExpiresInDays < minRedeemDays || *in.ExpiresInDays > maxRedeemDays {
			return nil, nil, newCmdError(errCodeInvalidInput, "invalid expires_in_days", false)
		}
		days = *in.ExpiresInDays
	}

	genBody := struct {
		Count int         `json:"count"`
		Kind  string      `json:"type"`
		Value json.Number `json:"value"`
		Days  int         `json:"expires_in_days"`
	}{
		Count: 1,
		Kind:  in.Kind,
		Value: centsToJSONNumber(in.AmountCents),
		Days:  days,
	}

	var codes []officialIssuedCode
	if err := rt.official.doJSON(ctx, http.MethodPost, "/admin/redeem-codes/generate", cmd.OpID, genBody, &codes); err != nil {
		return nil, nil, err
	}
	if len(codes) != 1 || codes[0].ID <= 0 || codes[0].Code == "" || codes[0].Kind != in.Kind {
		return nil, nil, newCmdError(errCodeInvalidResponse, "official returned unexpected redeem code response", false)
	}
	gotCents, err := parseExactCents(codes[0].Value)
	if err != nil {
		return nil, nil, err
	}
	if gotCents != in.AmountCents {
		rt.log.Warn("redeem code amount mismatch",
			"op_id", cmd.OpID,
			"code_id", codes[0].ID,
			"want_cents", in.AmountCents,
			"got_cents", gotCents,
		)
		return nil, nil, newCmdError(errCodeCodeMismatch, "generated redeem code amount mismatch", false)
	}

	rt.log.Info("redeem code issued", "op_id", cmd.OpID, "code_id", codes[0].ID, "kind", in.Kind, "amount_cents", in.AmountCents)

	first := redeemIssueResult{
		CodeID:      codes[0].ID,
		Kind:        in.Kind,
		AmountCents: in.AmountCents,
		Code:        codes[0].Code,
	}
	// Strip plaintext before storing in the idempotency cache so code is returned once only.
	replay := redeemIssueResult{
		CodeID:      codes[0].ID,
		Kind:        in.Kind,
		AmountCents: in.AmountCents,
		Replayed:    true,
	}
	firstRaw, err := marshalJSON(first)
	if err != nil {
		return nil, nil, err
	}
	replayRaw, err := marshalJSON(replay)
	if err != nil {
		return nil, nil, err
	}
	return firstRaw, replayRaw, nil
}
