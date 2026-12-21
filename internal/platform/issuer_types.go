package platform

type GrantWire struct {
	Invites int64   `json:"invites"`
	Budget  int64   `json:"budget_cents"`
	Amounts []int64 `json:"amounts_cents"`
}

type Grant = GrantWire

type GrantChange struct {
	Invites int64   `json:"invites"`
	Budget  int64   `json:"budget_cents"`
	Amounts []int64 `json:"amounts_cents"`
	TOTP    string  `json:"totp"`
}

type IssueInput struct {
	Operation          string `json:"operation_id"`
	Kind               string `json:"kind"`
	Amount             int64  `json:"amount_cents"`
	BatchType          string `json:"batch_type,omitempty"`
	UnitReceivedMicros *int64 `json:"unit_received_micros,omitempty"`
	BonusMicros        *int64 `json:"bonus_micros,omitempty"`
}

type IssueResult struct {
	Code string `json:"code"`
}

type IssueEvent struct {
	Operation          string `json:"operation_id"`
	SiteKey            string `json:"site_key,omitempty"`
	Actor              int64  `json:"actor_id,omitempty"`
	ActorName          string `json:"actor_name,omitempty"`
	Kind               string `json:"kind"`
	Amount             int64  `json:"amount_cents"`
	FaceValueMicros    int64  `json:"face_value_micros"`
	BatchType          string `json:"batch_type,omitempty"`
	UnitReceivedMicros int64  `json:"unit_received_micros"`
	BonusMicros        int64  `json:"bonus_micros"`
	BonusStatus        string `json:"bonus_status,omitempty"`
	BonusUsedBy        *int64 `json:"bonus_used_by,omitempty"`
	BonusUsedAt        *int64 `json:"bonus_used_at,omitempty"`
	BonusError         string `json:"bonus_error,omitempty"`
	BonusCreditedAt    *int64 `json:"bonus_credited_at,omitempty"`
	State              string `json:"state"`
	CodeID             *int64 `json:"code_id"`
	CodeMask           string `json:"code_mask,omitempty"`
	Created            int64  `json:"created_at"`
	QuotaDelta         int64  `json:"quota_delta"`
	RequestID          string `json:"request_id,omitempty"`
}

type Reconciliation struct {
	CodeID *int64 `json:"code_id"`
	TOTP   string `json:"totp,omitempty"`
}
