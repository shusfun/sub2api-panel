// Package jobs implements center-side batch job orchestration, configuration
// template versioning with optimistic locking, drift reporting, and offline Gate
// command replay.
package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	gateexec "sub2api-panel/internal/gate/exec"
)

// ValidateTemplateConfig delegates to Gate's single allowlist definition so center
// templates and site executors share identical validation semantics.
func ValidateTemplateConfig(cfg map[string]any) error {
	return gateexec.ValidateConfigWhitelist(cfg)
}

// DiffItem describes one planned or observed configuration/resource change.
type DiffItem struct {
	Field string          `json:"field"`
	From  json.RawMessage `json:"from"`
	To    json.RawMessage `json:"to"`
}

// DriftItem represents a site configuration drift detected against its bound template.
type DriftItem struct {
	Field         string          `json:"field"`
	TemplateValue json.RawMessage `json:"template_value"`
	ActualValue   json.RawMessage `json:"actual_value"`
}

// ComputeConfigDiff produces deterministic sorted field diffs from actual to desired.
func ComputeConfigDiff(actual, desired map[string]any) []DiffItem {
	keys := make([]string, 0, len(desired))
	for k := range desired {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]DiffItem, 0)
	for _, k := range keys {
		want := marshalRaw(desired[k])
		var got json.RawMessage
		if actual != nil {
			if v, ok := actual[k]; ok {
				got = marshalRaw(v)
			}
		}
		if got == nil {
			got = json.RawMessage(`null`)
		}
		if !jsonEqual(got, want) {
			out = append(out, DiffItem{
				Field: k,
				From:  got,
				To:    want,
			})
		}
	}
	return out
}

func marshalRaw(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage(`null`)
	}
	if r, ok := v.(json.RawMessage); ok {
		if len(r) == 0 {
			return json.RawMessage(`null`)
		}
		return r
	}
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return b
}

func jsonEqual(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var va, vb any
	if err := json.Unmarshal(a, &va); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		return false
	}
	ca, errA := json.Marshal(va)
	cb, errB := json.Marshal(vb)
	if errA != nil || errB != nil {
		return false
	}
	return bytes.Equal(ca, cb)
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func validateSupportedOperation(op string) error {
	switch op {
	case OpSyncRate, OpApplyTemplate, OpUpstreamEnable, OpUpstreamDisable, OpSyncModels, OpUserAction:
		return nil
	default:
		return errors.New("unsupported batch operation")
	}
}

func errInvalidParam(field, msg string) error {
	return fmt.Errorf("%s: %s", field, msg)
}
