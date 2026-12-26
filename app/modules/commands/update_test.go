package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestRegisterUpdate(t *testing.T) {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	RegisterUpdate(fs)

	if fs.Lookup("tidy") == nil {
		t.Error("expected --tidy flag to be registered")
	}
	if fs.Lookup("dry-run") == nil {
		t.Error("expected --dry-run flag to be registered")
	}
}

func TestExpandKrewireShortcut(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"krewire", "github.com/krewire/go"},
		{"KREWIRE", "github.com/krewire/go"},
		{"core", "github.com/krewire/go"},
		{"ui", "github.com/krewire/ui/web/core"},
		{"krew", "github.com/krewire/krew"},
		{"auth", "github.com/krewire/services"},
		{"cloud", "github.com/krewire/services"},
		{"services", "github.com/krewire/services"},
		{"dash", "github.com/krewire/dash"},
		{"github.com/foo/bar", "github.com/foo/bar"},
	}

	for _, tt := range tests {
		got := expandKrewireShortcut(tt.input)
		if got != tt.want {
			t.Errorf("expandKrewireShortcut(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestRunUpdateNoProject(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "krew-test-update-empty-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	origWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(origWd) }()

	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	RegisterUpdate(fs)

	code := RunUpdate(fs)
	if code != errs.ExitCodeUsage {
		t.Errorf("got exit code %d, want %d", code, errs.ExitCodeUsage)
	}
}

func TestRunUpdateDryRun(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "krew-test-update-dryrun-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	goModContent := "module testmod\n\ngo 1.21\n\nrequire github.com/krewire/go v0.1.0\n"
	if err := os.WriteFile(filepath.Join(tempDir, "go.mod"), []byte(goModContent), 0644); err != nil {
		t.Fatal(err)
	}

	origWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(origWd) }()

	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	RegisterUpdate(fs)
	_ = fs.Parse([]string{"--dry-run"})

	code := RunUpdate(fs)
	if code != errs.ExitCodeSuccess {
		t.Errorf("got exit code %d, want %d", code, errs.ExitCodeSuccess)
	}
}
