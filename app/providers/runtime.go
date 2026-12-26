// Package providers composes the Krew CLI runtime on top of
// pkg.krewire.com/go/app using TargetCLI, AppProvider, Plugin, Container,
// AppPhase, and Runner.
package providers

import (
	"context"
	"os"

	"github.com/krewire/krew/app/modules/cli"
	kiwver "github.com/krewire/krew/app/modules/version"
	kapp "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/service"
	tcore "pkg.krewire.com/go/tui/core"
)

// KrewRuntime wraps the platform-agnostic kapp.App configured for TargetCLI
// together with the resolved *tui/core.App and POSIX exit code.
type KrewRuntime struct {
	App      *kapp.App
	TUI      *tcore.App
	exitCode errs.ExitCode
}

// NewKrew assembles the krew CLI runtime using kapp.New(TargetCLI), two-phase
// AppProvider registration, external plugin lifecycle, and a CLI Runner.
func NewKrew(name string, args []string) *KrewRuntime {
	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "error"
	}
	app := kapp.New(kapp.Config{
		Name:              name,
		Target:            string(kapp.TargetCLI),
		Environment:       os.Getenv("APP_ENV"),
		LogLevel:          logLevel,
		DisableCSRF:       true,
		DisableErrorFiles: true,
	})

	rt := &KrewRuntime{App: app}

	app.Use(kapp.AppProvider{
		ProviderName: "krew-cli",
		OnRegister: func(app *kapp.Application) error {
			rt.TUI = cli.BuildApp(name)
			app.Bind("cli_app", rt.TUI)
			app.Bind("version", kiwver.VersionString())
			return nil
		},
		Plugins: []kapp.Plugin{
			cli.NewExternalPlugin(kiwver.VersionString()),
		},
	})

	app.UseRunner(kapp.RunnerFor(kapp.TargetCLI, "krew-cli", func(_ context.Context, reg service.Registry) error {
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
