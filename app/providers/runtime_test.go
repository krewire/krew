package providers_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/krewire/krew/app/providers"
	fwapp "pkg.krewire.com/go/app"
	errs "pkg.krewire.com/go/core/errors"
)

func TestNewKrewRuntime_LifecycleAndContainer(t *testing.T) {
	t.Setenv("APP_KEY", "")
	pDir := t.TempDir()
	t.Setenv("KREW_PLUGIN_DIR", pDir)
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(pDir, "krew-demo"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	rt := providers.NewKrew("krew", []string{"version"})
	if rt.App.Target() != fwapp.TargetCLI {
		t.Fatalf("Target() = %q, want cli", rt.App.Target())
	}

	var phases []fwapp.AppPhase
	rt.App.OnPhaseChange(func(_, next fwapp.AppPhase) {
		phases = append(phases, next)
	})

	if code := rt.Run(context.Background()); code != errs.ExitCodeSuccess {
		t.Fatalf("rt.Run(version) = %d, want 0", code)
	}

	if _, ok := rt.App.Resolve("cli_app"); !ok {
		t.Fatal("expected cli_app bound in container")
	}
	if gotDir, ok := rt.App.Resolve("plugin_dir"); !ok || gotDir != pDir {
		t.Fatalf("plugin_dir = (%v, %v), want (%q, true)", gotDir, ok, pDir)
	}
	if runtime.GOOS != "windows" {
		gotPlugins, ok := rt.App.Resolve("external_plugins")
		if !ok {
			t.Fatal("expected external_plugins bound in container")
		}
		want := []string{"demo"}
		if !reflect.DeepEqual(gotPlugins, want) {
			t.Fatalf("external_plugins = %v, want %v", gotPlugins, want)
		}
	}
	if _, ok := rt.App.Resolve("version"); !ok {
		t.Fatal("expected version bound in container")
	}
	if rt.App.Phase() != fwapp.PhaseStopped {
		t.Fatalf("final Phase() = %q, want stopped", rt.App.Phase())
	}
	if len(phases) == 0 {
		t.Fatal("expected AppPhase transitions to fire")
	}
}
