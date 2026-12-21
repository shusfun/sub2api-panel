package ent_test

import (
	"testing"

	"sub2api-panel/internal/entgen"
)

var entSpec = entgen.Spec{
	Dir:       "ent",
	Package:   "sub2api-panel/ent",
	Generator: "../internal/entgen/cmd/entc.go",
	HandMaintained: map[string]bool{
		"generate.go":      true,
		"generate_test.go": true,
	},
}

func TestEntCodegenConfig(t *testing.T) {
	entgen.CheckConfig(t, entSpec)
}

func TestEntGenerateConsistency(t *testing.T) {
	entgen.CheckConsistency(t, entSpec)
}
