package official_test

import (
	"testing"

	"sub2api-panel/internal/entgen"
)

var officialSpec = entgen.Spec{
	Dir:       "official",
	Package:   "sub2api-panel/official",
	Generator: "../internal/entgen/cmd/entc.go",
	HandMaintained: map[string]bool{
		"generate.go":      true,
		"generate_test.go": true,
	},
}

func TestOfficialCodegenConfig(t *testing.T) {
	entgen.CheckConfig(t, officialSpec)
}

func TestOfficialGenerateConsistency(t *testing.T) {
	entgen.CheckConsistency(t, officialSpec)
}
