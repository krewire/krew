package commands

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/krewire/krew/app/modules/resolver"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/version"
)

func RegisterRemove(fs *flag.FlagSet) {}

func RunRemove(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 {
		ui.err.Error("usage: krew remove <package> [package ...]")
		ui.err.Info("examples: krew remove twcss, krew remove tailwindcss, krew remove github.com/foo/bar")
		return errs.ExitCodeUsage
	}
	root, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	ui.out.Intro("krew remove — Package Removal")
	chain := resolver.DefaultChain()
	for _, raw := range args {
		spec, err := resolver.ParseSpec(raw)
		if err != nil {
			// For remove, allow bare names without version parsing strictness
			spec = resolver.Spec{Name: raw, Raw: raw}
		}
		// Strip version for remove; only name matters
		spec.RawVer = ""
		spec.Version = version.Version{}
		resolved, err := chain.Resolve(spec)
		if err != nil {
			ui.err.Error(fmt.Sprintf("cannot resolve %q: %v", raw, err))
			return errs.ExitCodeFailure
		}
		slog.Info("removing package", "package", spec.Name, "kind", resolved.Kind)
		ui.out.Info(fmt.Sprintf("Removing %s (%s)...", spec.Name, resolved.Kind))
		if err := resolved.Installer.Remove(root); err != nil {
			ui.err.Error(fmt.Sprintf("failed to remove %q: %v", raw, err))
			return errs.ExitCodeFailure
		}
		ui.out.Success("Removed " + spec.Name)
	}
	return errs.ExitCodeSuccess
}
