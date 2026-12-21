package entgen

import (
	"fmt"
	"os"
	"runtime"
	"strings"
)

// ReadRequiredToolchain reads go.mod and returns the pinned toolchain (or go directive
// fallback) together with its major.minor string (for example "1.26").
func ReadRequiredToolchain(goModPath string) (toolchain string, minor string, err error) {
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		return "", "", err
	}
	goVer, tcVer, err := ParseGoModVersions(string(raw))
	if err != nil {
		return "", "", err
	}
	chosen := tcVer
	if chosen == "" {
		chosen = goVer
	}
	if chosen == "" {
		return "", "", fmt.Errorf("missing go/toolchain directive")
	}
	wantMinor, ok := ParseGoMinor(chosen)
	if !ok {
		return "", "", fmt.Errorf("invalid go/toolchain version %q", chosen)
	}
	return chosen, wantMinor, nil
}

// ParseGoModVersions extracts and validates the go and toolchain directives from go.mod content.
func ParseGoModVersions(goMod string) (goVer string, tcVer string, err error) {
	for _, rawLine := range strings.Split(goMod, "\n") {
		line := rawLine
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "go":
			v := "go" + strings.TrimPrefix(fields[1], "go")
			if _, ok := ParseGoMinor(v); !ok {
				return "", "", fmt.Errorf("invalid go version %q", fields[1])
			}
			goVer = v
		case "toolchain":
			if fields[1] == "default" {
				continue
			}
			if _, ok := ParseGoMinor(fields[1]); !ok {
				return "", "", fmt.Errorf("invalid toolchain version %q", fields[1])
			}
			tcVer = fields[1]
		}
	}
	return goVer, tcVer, nil
}

// ParseGoMinor extracts "major.minor" from a Go version string like "go1.26.11".
func ParseGoMinor(version string) (string, bool) {
	if !strings.HasPrefix(version, "go") {
		return "", false
	}
	rest := version[2:]
	dot := strings.IndexByte(rest, '.')
	if dot <= 0 || dot == len(rest)-1 {
		return "", false
	}
	major := rest[:dot]
	if !allDigits(major) {
		return "", false
	}
	tail := rest[dot+1:]
	end := 0
	for end < len(tail) && tail[end] >= '0' && tail[end] <= '9' {
		end++
	}
	if end == 0 {
		return "", false
	}
	return major + "." + tail[:end], true
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ReplaceEnv returns a copy of env with key replaced (case-insensitively on Windows).
func ReplaceEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		k, _, ok := strings.Cut(entry, "=")
		if ok && (k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key))) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, key+"="+value)
}
