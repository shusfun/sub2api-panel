package entgen

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestParseGoModVersions(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantGo  string
		wantTC  string
		wantErr bool
	}{
		{
			name:   "go and toolchain",
			input:  "module m\n\ngo 1.26.0\n\ntoolchain go1.26.11 // pin\n",
			wantGo: "go1.26.0",
			wantTC: "go1.26.11",
		},
		{
			name:   "toolchain default ignored",
			input:  "module m\ngo 1.26.0\ntoolchain default\n",
			wantGo: "go1.26.0",
			wantTC: "",
		},
		{
			name:   "crlf input",
			input:  "module m\r\ngo 1.26.0\r\ntoolchain go1.26.11\r\n",
			wantGo: "go1.26.0",
			wantTC: "go1.26.11",
		},
		{
			name:   "empty input",
			input:  "",
			wantGo: "",
			wantTC: "",
		},
		{
			name:    "invalid go version",
			input:   "go devel\n",
			wantErr: true,
		},
		{
			name:    "invalid toolchain",
			input:   "go 1.26.0\ntoolchain devel\n",
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotGo, gotTC, err := ParseGoModVersions(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got go=%q tc=%q", gotGo, gotTC)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotGo != tc.wantGo || gotTC != tc.wantTC {
				t.Fatalf("got (%q, %q), want (%q, %q)", gotGo, gotTC, tc.wantGo, tc.wantTC)
			}
		})
	}
}

func TestParseGoMinor(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"go1.26.11", "1.26", true},
		{"go1.26.0", "1.26", true},
		{"go1.26rc1", "1.26", true},
		{"1.26.0", "", false},
		{"go1.", "", false},
		{"go.26", "", false},
		{"go1.rc1", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := ParseGoMinor(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseGoMinor(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestReplaceEnv(t *testing.T) {
	env := []string{"FOO=1", "GOTOOLCHAIN=auto", "BAR=2"}
	got := ReplaceEnv(env, "GOTOOLCHAIN", "go1.26.11")
	want := []string{"FOO=1", "BAR=2", "GOTOOLCHAIN=go1.26.11"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if runtime.GOOS == "windows" {
		gotWin := ReplaceEnv([]string{"gotoolchain=local", "BAR=2"}, "GOTOOLCHAIN", "go1.26.11")
		if !reflect.DeepEqual(gotWin, []string{"BAR=2", "GOTOOLCHAIN=go1.26.11"}) {
			t.Fatalf("windows case-insensitive replace failed: got %v", gotWin)
		}
	}
}

func TestCollectFilesAndFirstDiffLine(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "schema"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "schema", "skip.go"), []byte("package schema\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "generate.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "gen.go"), []byte("line1\r\nline2\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := collectFiles(root, true, map[string]bool{"generate.go": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got["gen.go"]) != "line1\nline2\n" {
		t.Fatalf("unexpected collected files: %#v", got)
	}

	if line := firstDiffLine([]byte("a\nb\nc\n"), []byte("a\nx\nc\n")); line != 2 {
		t.Fatalf("firstDiffLine = %d, want 2", line)
	}
	if line := firstDiffLine([]byte("a\nb\n"), []byte("a\nb\nc\n")); line != 3 {
		t.Fatalf("firstDiffLine trailing diff = %d, want 3", line)
	}
}
