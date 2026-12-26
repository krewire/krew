// Package providers composes the Krew CLI runtime on top of
// pkg.krewire.com/go/app using TargetCLI, AppProvider, Plugin, Container,
// AppPhase, and Runner.
package providers

import (
	"context"

	"github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/cli"
	kiwver "github.com/krewire/krew/app/modules/version"
	tcore "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/app"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/service"
)

// KrewRuntime wraps the platform-agnostic app.App configured for TargetCLI
// together with the resolved *tui/core.App and POSIX exit code.
type KrewRuntime struct {
	App      *app.App
	TUI      *tcore.App
	exitCode errs.ExitCode
}

// NewKrew assembles the krew CLI runtime using app.New(TargetCLI), two-phase
// AppProvider registration, external plugin lifecycle, and a CLI Runner.
func NewKrew(name string, args []string) *KrewRuntime {
	rtCfg := config.LoadCLIRuntime()
	a := app.New(app.Config{
		Name:              name,
		Target:            string(app.TargetCLI),
		Environment:       rtCfg.Environment,
		LogLevel:          rtCfg.LogLevel,
		DisableCSRF:       true,
		DisableErrorFiles: true,
	})

	rt := &KrewRuntime{App: a}

	a.Use(app.AppProvider{
		ProviderName: "krew-cli",
		OnRegister: func(a *app.Application) error {
			rt.TUI = cli.BuildApp(name)
			a.Bind("cli_app", rt.TUI)
			a.Bind("version", kiwver.VersionString())
			return nil
		},
		Plugins: []app.Plugin{
			cli.NewExternalPlugin(kiwver.VersionString()),
		},
	})

	a.UseRunner(app.RunnerFor(app.TargetCLI, "krew-cli", func(_ context.Context, reg service.Registry) error {
		v, ok := reg.Get("cli_app")
		if !ok {
			rt.exitCode = errs.ExitCodeFailure
			return nil
		}
		tuiApp, ok := v.(*tcore.App)
		if !ok || tuiApp == nil {
			rt.exitCode = errs.ExitCodeFailure
			return nil
		}
		rt.exitCode = cli.RunWithPlugins(tuiApp, args)
		return nil
	}))

	return rt
}

// Run boots the application runtime, executes the CLI runner, performs
// graceful shutdown, and returns the POSIX exit code.
func (rt *KrewRuntime) Run(ctx context.Context) errs.ExitCode {
	if rt == nil || rt.App == nil {
		return errs.ExitCodeFailure
	}
	if err := rt.App.Run(ctx); err != nil {
		return errs.ExitCodeFailure
	}
	return rt.exitCode
}

// ExitCode returns the last executed command exit code.
func (rt *KrewRuntime) ExitCode() errs.ExitCode {
	if rt == nil {
		return errs.ExitCodeFailure
	}
	return rt.exitCode
}
