package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/krewire/krewire/errs"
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
