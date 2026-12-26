package providers_test

import (
	"context"
	"testing"

	"github.com/krewire/krew/app/providers"
	fwapp "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/core/errors"
)

func TestNewKrewRuntime_LifecycleAndContainer(t *testing.T) {
	t.Setenv("APP_KEY", "")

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
	if _, ok := rt.App.Resolve("plugin_dir"); !ok {
		t.Fatal("expected plugin_dir bound in container")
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
