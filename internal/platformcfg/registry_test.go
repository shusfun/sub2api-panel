package platformcfg

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRegistryDefaultsAndOverlay(t *testing.T) {
	dir := t.TempDir()
	reg := New(dir)

	if !reg.ValidAccountPlatform("openai") {
		t.Fatal("expected openai to be valid account platform")
	}
	if reg.ValidAccountPlatform("composite") {
		t.Fatal("expected composite to be disallowed for account platform")
	}
	if !reg.ValidGroupPlatform("composite") {
		t.Fatal("expected composite to be valid group platform")
	}
	if reg.ValidAccountPlatform("mistral") {
		t.Fatal("expected mistral to be absent before managed toml")
	}

	managed := filepath.Join(dir, "managed")
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(managed, "platforms.toml")
	content := `schema = 1

[[platforms]]
id = "openai"
label = "OpenAI Custom"
short = "O"
color_light = "#112233"
color_dark = "#445566"
account_types = ["apikey", "oauth"]
allow_account = true
allow_group = true

[[platforms]]
id = "mistral"
label = "Mistral AI"
short = "M"
color_light = "#d97706"
color_dark = "#f59e0b"
account_types = ["apikey"]
allow_account = true
allow_group = true
`
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if !reg.ValidAccountPlatform("mistral") {
		t.Fatal("expected mistral to be hot-loaded from managed/platforms.toml")
	}
	foundOpenAI := false
	for _, spec := range reg.List() {
		if spec.ID == "openai" {
			foundOpenAI = true
			if spec.Label != "OpenAI Custom" || spec.ColorLight != "#112233" {
				t.Fatalf("expected openai override, got %+v", spec)
			}
		}
	}
	if !foundOpenAI {
		t.Fatal("missing openai after merge")
	}

	// Write invalid TOML (unknown field) — should keep previous valid snapshot.
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(file, []byte("schema = 1\nunknown_field = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(file, future, future)
	if !reg.ValidAccountPlatform("mistral") {
		t.Fatal("expected invalid toml to preserve last valid snapshot")
	}
}

func TestParseDocRejectsBadHexAndSchema(t *testing.T) {
	if _, err := parseDoc([]byte("schema = 2\n")); err == nil {
		t.Fatal("expected error for schema = 2")
	}
	badColor := `schema = 1
[[platforms]]
id = "demo"
label = "Demo"
short = "D"
color_light = "red"
color_dark = "#112233"
allow_account = true
allow_group = true
`
	if _, err := parseDoc([]byte(badColor)); err == nil {
		t.Fatal("expected error for non-hex color")
	}
}
