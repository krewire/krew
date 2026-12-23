package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/krewire/krew/core/config"
	"pkg.krewire.com/go/core/errors"
)

func TestZeroConfig_HybridSiteAndDocsBuildAndDoctor(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "content", "en", "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "layouts", "Base.kiw"), []byte(`<!doctype html><html><head></head><body>{content}</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "index.kiw"), []byte("---\nlayout: Base\n---\n<main class=\"kui-flex\"><button data-kui-toggle=\"#x\">Hi</button></main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "content", "en", "docs", "01-intro.md"), []byte("# Intro\n\nZero config docs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Doctor should pass in zero-config mode without krewire.yaml.
	var report DoctorReport
	checkProjectConfig(dir, &report)
	if len(report.Checks) != 1 || report.Checks[0].Status != StatusPass {
		t.Fatalf("expected StatusPass in zero-config doctor check, got %+v", report.Checks)
	}

	// Build should succeed with zero krewire.yaml.
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)
	if err := fs.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if code := RunBuild(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild in zero-config dir returned %v", code)
	}

	for _, rel := range []string{
		filepath.Join(cfg.Output, "local", "index.html"),
		filepath.Join(cfg.Output, "local", "assets", "krewire.css"),
		filepath.Join(cfg.Output, "local", "assets", "krewire.js"),
		filepath.Join(cfg.Output, "docs", "intro.html"),
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("expected zero-config output %s: %v", rel, err)
		}
	}
}
