//go:build ignore

package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"entgo.io/ent/entc"
	"entgo.io/ent/entc/gen"
)

const (
	reexecEnv  = "PANEL_ENT_GEN_REEXEC"
	entPackage = "sub2api-panel/ent"
)

func main() {
	var targetFlag string
	flag.StringVar(&targetFlag, "target", "", "optional target directory for generated code (defaults to ent/)")
	flag.Parse()

	if flag.NArg() != 0 {
		fatalf("unexpected arguments: %v", flag.Args())
	}

	targetSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "target" {
			targetSet = true
		}
	})
	if targetSet && strings.TrimSpace(targetFlag) == "" {
		fatalf("--target must not be blank")
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		fatalf("unable to resolve ent/entc.go path")
	}
	entDir := filepath.Dir(thisFile)
	goModPath := filepath.Join(filepath.Dir(entDir), "go.mod")

	toolchain, wantMinor, err := readRequiredToolchain(goModPath)
	if err != nil {
		fatalf("read %s: %v", goModPath, err)
	}

	gotVersion := runtime.Version()
	gotMinor, ok := parseGoMinor(gotVersion)
	if !ok || gotMinor != wantMinor {
		if os.Getenv(reexecEnv) == "1" || strings.EqualFold(strings.TrimSpace(os.Getenv("GOTOOLCHAIN")), "local") {
			fatalf("ent generate requires Go %s (go.mod pins %s), got %s; run with GOTOOLCHAIN=%s go generate ./ent", wantMinor, toolchain, gotVersion, toolchain)
		}
		fmt.Fprintf(os.Stderr, "ent generate requires Go %s (go.mod pins %s), got %s; re-running with GOTOOLCHAIN=%s\n", wantMinor, toolchain, gotVersion, toolchain)
		args := []string{"run", "-mod=readonly", thisFile}
		if targetSet {
			args = append(args, "--target", targetFlag)
		}
		cmd := exec.Command("go", args...)
		cmd.Dir = entDir
		cmd.Env = withEnv(os.Environ(), "GOTOOLCHAIN", toolchain)
		cmd.Env = withEnv(cmd.Env, reexecEnv, "1")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fatalf("ent generate with GOTOOLCHAIN=%s failed: %v", toolchain, err)
		}
		return
	}

	targetDir := entDir
	if targetSet {
		absTarget, err := filepath.Abs(strings.TrimSpace(targetFlag))
		if err != nil {
			fatalf("resolve --target %q: %v", targetFlag, err)
		}
		if err := os.MkdirAll(absTarget, 0o755); err != nil {
			fatalf("create --target %q: %v", absTarget, err)
		}
		targetDir = absTarget
	}

	schemaDir := filepath.Join(entDir, "schema")
	cfg := &gen.Config{
		Target:  targetDir,
		Package: entPackage,
	}
	if err := entc.Generate(schemaDir, cfg); err != nil {
		fatalf("entc generate failed: %v", err)
	}
}

func readRequiredToolchain(goModPath string) (toolchain string, minor string, err error) {
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		return "", "", err
	}
	return parseRequiredToolchain(string(raw))
}

func parseRequiredToolchain(goMod string) (toolchain string, minor string, err error) {
	var goDirective string
	var tcDirective string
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
			goDirective = "go" + strings.TrimPrefix(fields[1], "go")
		case "toolchain":
			if fields[1] != "default" {
				tcDirective = fields[1]
			}
		}
	}
	chosen := tcDirective
	if chosen == "" {
		chosen = goDirective
	}
	if chosen == "" {
		return "", "", fmt.Errorf("missing go/toolchain directive")
	}
	wantMinor, ok := parseGoMinor(chosen)
	if !ok {
		return "", "", fmt.Errorf("invalid go/toolchain version %q", chosen)
	}
	return chosen, wantMinor, nil
}

func parseGoMinor(version string) (string, bool) {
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

func withEnv(env []string, key, value string) []string {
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

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
