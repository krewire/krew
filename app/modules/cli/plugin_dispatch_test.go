package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	fwapp "pkg.krewire.com/go/app"
	errs "pkg.krewire.com/go/core/errors"
)

func TestIsValidExternalPluginName(t *testing.T) {
	valid := []string{"hello", "deploy-aws", "db_seed", "v2"}
	for _, name := range valid {
		if !isValidExternalPluginName(name) {
			t.Errorf("expected %q to be valid", name)
		}
	}
	invalid := []string{"", "../evil", "a/b", `a\b`, "-flag", "a b", "foo;bar"}
	for _, name := range invalid {
		if isValidExternalPluginName(name) {
			t.Errorf("expected %q to be rejected", name)
		}
	}
}

func TestRunWithPlugins_DispatchesExternalBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test requires POSIX")
	}

	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "out.txt")
	pluginPath := filepath.Join(binDir, "krew-sample")
	script := "#!/bin/sh\necho \"$@\" > \"" + marker + "\"\nexit 0\n"
	if err := os.WriteFile(pluginPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	app := BuildApp("krew")
	code := RunWithPlugins(app, []string{"sample", "--flag", "arg1"})
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunWithPlugins returned %d, want 0", code)
	}

	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("plugin did not run: %v", err)
	}
	if string(got) != "--flag arg1\n" {
		t.Errorf("forwarded args = %q, want %q", string(got), "--flag arg1\n")
	}
}

func TestRunWithPlugins_PropagatesNonZeroExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test requires POSIX")
	}

	binDir := t.TempDir()
	pluginPath := filepath.Join(binDir, "krew-fail")
	if err := os.WriteFile(pluginPath, []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	app := BuildApp("krew")
	code := RunWithPlugins(app, []string{"fail"})
	if code != errs.ExitCode(7) {
		t.Fatalf("RunWithPlugins returned %d, want 7", code)
	}
}

func TestRunWithPlugins_BuiltInCommandTakesPrecedence(t *testing.T) {
	app := BuildApp("krew")
	code := RunWithPlugins(app, []string{"version"})
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunWithPlugins(version) = %d, want 0", code)
	}
}

func TestRunWithPlugins_DispatchesFromPluginDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test requires POSIX")
	}

	pDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "managed.txt")
	pluginPath := filepath.Join(pDir, "krew-managed")
	if err := os.WriteFile(pluginPath, []byte("#!/bin/sh\necho ok > \""+marker+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("KREW_PLUGIN_DIR", pDir)

	app := BuildApp("krew")
	code := RunWithPlugins(app, []string{"managed"})
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunWithPlugins(managed) = %d, want 0", code)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("managed plugin did not run: %v", err)
	}
}

func TestDiscoverPluginsAndExternalPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bit test requires POSIX")
	}

	dir := t.TempDir()
	// Valid executable plugins.
	for _, name := range []string{"krew-zeta", "krew-alpha"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Ignored entries: non-executable, wrong prefix, invalid name, directory.
	if err := os.WriteFile(filepath.Join(dir, "krew-noexec"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other-tool"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "krew--bad"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "krew-adir"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := DiscoverPlugins(dir)
	want := []string{"alpha", "zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DiscoverPlugins = %v, want %v", got, want)
	}

	if gotMissing := DiscoverPlugins(filepath.Join(dir, "missing")); len(gotMissing) != 0 {
		t.Fatalf("DiscoverPlugins(missing) = %v, want empty", gotMissing)
	}

	plugin := NewExternalPluginWithDir(dir, "1.2.3")
	if plugin.Name() != "krew-external-plugins" || plugin.Version() != "1.2.3" {
		t.Fatalf("unexpected plugin metadata: name=%q version=%q", plugin.Name(), plugin.Version())
	}

	a := fwapp.New(fwapp.Config{
		Name:              "krew-test",
		Target:            string(fwapp.TargetCLI),
		DisableCSRF:       true,
		DisableErrorFiles: true,
		LogLevel:          "error",
	})
	if err := plugin.Register(a); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := plugin.Boot(context.Background(), a); err != nil {
		t.Fatalf("Boot: %v", err)
	}
	if gotDir, ok := a.Resolve("plugin_dir"); !ok || gotDir != dir {
		t.Fatalf("plugin_dir = (%v, %v), want (%q, true)", gotDir, ok, dir)
	}
	if gotList, ok := a.Resolve("external_plugins"); !ok || !reflect.DeepEqual(gotList, want) {
		t.Fatalf("external_plugins = (%v, %v), want (%v, true)", gotList, ok, want)
	}
	if !reflect.DeepEqual(plugin.Discovered(), want) {
		t.Fatalf("Discovered() = %v, want %v", plugin.Discovered(), want)
	}
}

func TestRunWithPlugins_HelpShowsExternalPluginsFooter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bit test requires POSIX")
	}

	pDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pDir, "krew-deploy"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KREW_PLUGIN_DIR", pDir)

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	app := BuildApp("krew")
	code := RunWithPlugins(app, []string{"help"})

	_ = w.Close()
	os.Stdout = origStdout
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()

	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunWithPlugins(help) = %d, want 0", code)
	}
	if !strings.Contains(buf.String(), "External plugins") || !strings.Contains(buf.String(), "krew-deploy") {
		t.Fatalf("expected external plugins footer in help output:\n%s", buf.String())
	}
}
