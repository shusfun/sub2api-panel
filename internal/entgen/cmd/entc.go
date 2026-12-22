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

	"sub2api-panel/internal/entgen"
)

const reexecEnv = "PANEL_ENT_GEN_REEXEC"

func main() {
	var dirFlag string
	var pkgFlag string
	var targetFlag string
	flag.StringVar(&dirFlag, "dir", "", "source Ent package directory containing schema/ (required)")
	flag.StringVar(&pkgFlag, "pkg", "", "Go import path for generated package (required)")
	flag.StringVar(&targetFlag, "target", "", "optional target directory for generated code (defaults to --dir)")
	flag.Parse()

	if flag.NArg() != 0 {
		fatalf("unexpected arguments: %v", flag.Args())
	}

	dirFlag = strings.TrimSpace(dirFlag)
	if dirFlag == "" {
		fatalf("--dir must not be blank")
	}
	pkgFlag = strings.TrimSpace(pkgFlag)
	if pkgFlag == "" {
		fatalf("--pkg must not be blank")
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

	absDir, err := filepath.Abs(dirFlag)
	if err != nil {
		fatalf("resolve --dir %q: %v", dirFlag, err)
	}
	schemaDir := filepath.Join(absDir, "schema")
	info, err := os.Stat(schemaDir)
	if err != nil || !info.IsDir() {
		fatalf("schema directory %s not found", schemaDir)
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		fatalf("unable to resolve internal/entgen/cmd/entc.go path")
	}
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(thisFile))))
	goModPath := filepath.Join(repoRoot, "go.mod")

	toolchain, wantMinor, err := entgen.ReadRequiredToolchain(goModPath)
	if err != nil {
		fatalf("read %s: %v", goModPath, err)
	}

	gotVersion := runtime.Version()
	gotMinor, ok := entgen.ParseGoMinor(gotVersion)
	if !ok || gotMinor != wantMinor {
		if os.Getenv(reexecEnv) == "1" || strings.EqualFold(strings.TrimSpace(os.Getenv("GOTOOLCHAIN")), "local") {
			fatalf("ent generate requires Go %s (go.mod pins %s), got %s; run with GOTOOLCHAIN=%s", wantMinor, toolchain, gotVersion, toolchain)
		}
		fmt.Fprintf(os.Stderr, "ent generate requires Go %s (go.mod pins %s), got %s; re-running with GOTOOLCHAIN=%s\n", wantMinor, toolchain, gotVersion, toolchain)
		args := []string{"run", "-mod=readonly", thisFile, "--dir", absDir, "--pkg", pkgFlag}
		if targetSet {
			absTarget, err := filepath.Abs(strings.TrimSpace(targetFlag))
			if err != nil {
				fatalf("resolve --target %q: %v", targetFlag, err)
			}
			args = append(args, "--target", absTarget)
		}
		cmd := exec.Command("go", args...)
		cmd.Dir = repoRoot
		cmd.Env = entgen.ReplaceEnv(os.Environ(), "GOTOOLCHAIN", toolchain)
		cmd.Env = entgen.ReplaceEnv(cmd.Env, reexecEnv, "1")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fatalf("ent generate with GOTOOLCHAIN=%s failed: %v", toolchain, err)
		}
		return
	}

	targetDir := absDir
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

	// Snapshot runtime.go before calling entc.Generate. ent v0.14.6 entc.Generate
	// has an unnamed error return, so its deferred undo() never runs when
	// generate() fails, leaving PrepareEnv's "// +build tools\n" header behind.
	runtimePath := filepath.Join(targetDir, "runtime.go")
	origRuntime, readErr := os.ReadFile(runtimePath)
	hadRuntime := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		fatalf("read %s: %v", runtimePath, readErr)
	}

	cfg := &gen.Config{
		Target:  targetDir,
		Package: pkgFlag,
	}
	if err := entc.Generate(schemaDir, cfg); err != nil {
		if hadRuntime {
			if restoreErr := os.WriteFile(runtimePath, origRuntime, 0o644); restoreErr != nil {
				fatalf("entc generate failed: %v (also failed to restore %s: %v)", err, runtimePath, restoreErr)
			}
		}
		fatalf("entc generate failed: %v", err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
