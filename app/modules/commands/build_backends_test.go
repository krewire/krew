package commands

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestBuildBackendsNormalizationAndCommands(t *testing.T) {
	cases := map[string]string{
		"":       "go",
		"GO":     "go",
		"static": "static",
		"debug":  "debug",
		"race":   "race",
		"gccgo":  "gccgo",
		"tinygo": "tinygo",
		"cargo":  "rust",
		"rust":   "rust",
		"cc":     "c",
		"c":      "c",
		"zig":    "zig",
	}
	for in, want := range cases {
		got, err := normalizeBuildBackend(in)
		if err != nil {
			t.Fatalf("normalizeBuildBackend(%q): %v", in, err)
		}
		if got != want {
			t.Fatalf("normalizeBuildBackend(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := normalizeBuildBackend("unknown-xyz"); err == nil {
		t.Fatal("expected error for unsupported backend")
	}

	cmd, err := buildBinaryCommand("debug", ".", "/tmp/app", "./cmd/app")
	if err != nil {
		t.Fatalf("buildBinaryCommand(debug): %v", err)
	}
	if !slices.Contains(cmd.Args, "-gcflags=all=-N -l") {
		t.Fatalf("expected debug gcflags in %v", cmd.Args)
	}

	cmdRace, err := buildBinaryCommand("race", ".", "/tmp/app", "./cmd/app")
	if err != nil {
		t.Fatalf("buildBinaryCommand(race): %v", err)
	}
	if !slices.Contains(cmdRace.Args, "-race") {
		t.Fatalf("expected -race in %v", cmdRace.Args)
	}
	if !slices.Contains(cmdRace.Env, "CGO_ENABLED=1") {
		t.Fatalf("expected CGO_ENABLED=1 for race backend")
	}
}

func TestRunBuild_BinFlagAndBackend(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module binbackend\n\ngo 1.27\n",
		"main.go": "package main\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)

	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)
	if err := fs.Parse([]string{"--bin", "--backend=debug"}); err != nil {
		t.Fatal(err)
	}
	if code := RunBuild(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild(--bin --backend=debug) failed: %v", code)
	}
	binPath := filepath.Join(dir, ".krewire", "build", "bin", "binbackend")
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("expected built binary at %s: %v", binPath, err)
	}

	fsBad := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fsBad)
	if err := fsBad.Parse([]string{"--bin", "--backend=doesnotexist"}); err != nil {
		t.Fatal(err)
	}
	if code := RunBuild(fsBad); code == errs.ExitCodeSuccess {
		t.Fatal("expected failure for unsupported --backend")
	}
}
