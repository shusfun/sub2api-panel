package platform

import "testing"

func TestNewOperationIDMatchesOperationPattern(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 256; i++ {
		id := NewOperationID()
		if !OperationPattern.MatchString(id) {
			t.Fatalf("NewOperationID %q does not match OperationPattern", id)
		}
		if seen[id] {
			t.Fatalf("duplicate operation id %q", id)
		}
		seen[id] = true
	}
}
