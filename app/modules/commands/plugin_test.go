package commands

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestPluginList_FindsExecutableOnPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable bit test")
	}

	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "krew-demo"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "krew-notexec"), []byte("text"), 0o644); err != nil {
		t.Fatal(err)
	}

	plugins := discoverInstalledPlugins(binDir)
	if len(plugins) != 1 || plugins[0].Name != "demo" {
		t.Fatalf("discoverInstalledPlugins = %+v, want [demo]", plugins)
	}
}

func TestPluginSearch_FiltersLocalRegistry(t *testing.T) {
	dir := t.TempDir()
	regPath := filepath.Join(dir, "ecosystem.json")
	regJSON := `{
  "schema_version": 1,
  "packages": [
    {"name": "postgres", "kind": "adapter", "module": "pkg.krewire.com/go/data/db/postgres", "description": "PostgreSQL driver", "tier": "official", "conformance": true},
    {"name": "redis", "kind": "adapter", "module": "pkg.krewire.com/go/data/db/redis", "description": "Redis cache", "tier": "official", "conformance": true}
  ]
}`
	if err := os.WriteFile(regPath, []byte(regJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fs)
	_ = fs.Parse([]string{"--registry", regPath, "search", "postgres"})

	out, code := captureStdout(t, func() errs.ExitCode { return RunPlugin(fs) })
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunPlugin(search) = %d, want 0", code)
	}
	if !strings.Contains(out, "data/db/postgres") || strings.Contains(out, "data/db/redis") {
		t.Errorf("unexpected search output:\n%s", out)
	}
}

func TestPluginNew_ScaffoldsStarter(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	fs := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fs)
	_ = fs.Parse([]string{"new", "metrics"})

	if code := RunPlugin(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunPlugin(new) = %d, want 0", code)
	}

	for _, rel := range []string{"go.mod", "main.go", "main_test.go", "README.md", "LICENSE"} {
		if _, err := os.Stat(filepath.Join(dir, "krew-metrics", rel)); err != nil {
			t.Errorf("missing %s: %v", rel, err)
		}
	}
}

func TestPluginNew_RejectsInvalidName(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	fs := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fs)
	_ = fs.Parse([]string{"new", "../escape"})

	if code := RunPlugin(fs); code != errs.ExitCodeUsage {
		t.Fatalf("RunPlugin(new ../escape) = %d, want ExitCodeUsage", code)
	}
}

func TestPluginLifecycle_NewVerifyInstallListRemove(t *testing.T) {
	dir := t.TempDir()
	pluginDir := filepath.Join(dir, "plugins")
	t.Setenv("KREW_PLUGIN_DIR", pluginDir)
	chdir(t, dir)

	// 1. Scaffold starter
	fsNew := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fsNew)
	_ = fsNew.Parse([]string{"new", "metrics"})
	if code := RunPlugin(fsNew); code != errs.ExitCodeSuccess {
		t.Fatalf("new = %d, want 0", code)
	}

	starterDir := filepath.Join(dir, "krew-metrics")

	// 2. Verify passes all conformance checks
	fsVerify := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fsVerify)
	_ = fsVerify.Parse([]string{"verify", starterDir})
	if code := RunPlugin(fsVerify); code != errs.ExitCodeSuccess {
		t.Fatalf("verify = %d, want 0", code)
	}

	// 3. Install into KREW_PLUGIN_DIR
	fsInstall := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fsInstall)
	_ = fsInstall.Parse([]string{"install", starterDir})
	if code := RunPlugin(fsInstall); code != errs.ExitCodeSuccess {
		t.Fatalf("install = %d, want 0", code)
	}

	// 4. List discovers it
	fsList := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fsList)
	_ = fsList.Parse([]string{"list"})
	out, code := captureStdout(t, func() errs.ExitCode { return RunPlugin(fsList) })
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "metrics") {
		t.Fatalf("list = %d, out=%q", code, out)
	}

	// 5. Remove deletes it
	fsRemove := flag.NewFlagSet("plugin", flag.ContinueOnError)
	RegisterPlugin(fsRemove)
	_ = fsRemove.Parse([]string{"remove", "metrics"})
	if code := RunPlugin(fsRemove); code != errs.ExitCodeSuccess {
		t.Fatalf("remove = %d, want 0", code)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "krew-metrics")); !os.IsNotExist(err) {
		t.Fatalf("expected krew-metrics binary to be removed")
	}
}

func TestPluginVerify_DetectsForbiddenImport(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/krew-bad\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badCode := `package main

import _ "github.com/krewire/services/cloud/controlplane"

func main() {}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(badCode), 0o644); err != nil {
		t.Fatal(err)
	}
	chk := checkPluginBoundariesAndSecrets(dir)
	if chk.Passed {
		t.Fatalf("expected boundary check to fail on restricted cloud import")
	}
}
