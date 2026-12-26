package commands

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/krewire/krew/app/modules/resolver"
	kiwdsl "github.com/krewire/ui/kiw"
	"github.com/krewire/ui/web/components"
	"pkg.krewire.com/go/core/errors"
)

func RegisterAdd(fs *flag.FlagSet) {
	// Package versions are encoded in package@version syntax.
	fs.Bool("force", false, "ui/<name>: overwrite locally modified components")
	fs.Bool("dry-run", false, "ui/<name>: show what would change without writing")
}

// starterPacks renders the canonical starter pack registry so CLI help cannot
// drift from the component catalog.
func starterPacks() string {
	packs := components.Packs()
	names := make([]string, 0, len(packs))
	for _, pack := range packs {
		names = append(names, "ui:"+pack.Name)
	}
	return strings.Join(names, ", ")
}

func RunAdd(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 {
		ui.err.Error("usage: krew add <package[@version]|ui/<component>|ui:<pack>> ...")
		ui.err.Info("package@latest  latest version (e.g. github.com/krewire/ui, twcss)")
		ui.err.Info("package@1.2.3   specific version")
		ui.err.Info("ui/<component>  copy a kui component into ./components (e.g. ui/button)")
		ui.err.Info(fmt.Sprintf("ui:<pack>       copy a starter pack (%s)", starterPacks()))
		ui.err.Info("examples: krew add github.com/krewire/ui, krew add twcss, krew add ui/card")
		ui.err.Info("hint: browse components with 'krew ui list'")
		return errs.ExitCodeUsage
	}
	root, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	var uiRefs, pkgs []string
	for _, a := range args {
		if strings.HasSuffix(a, kiwdsl.PackageExtension) || strings.HasPrefix(a, "pkg:") {
			if code := pkgAdd(root, strings.TrimPrefix(a, "pkg:")); code != errs.ExitCodeSuccess {
				return code
			}
			continue
		}
		if isUIRef(a) {
			uiRefs = append(uiRefs, a)
		} else {
			pkgs = append(pkgs, a)
		}
	}
	if len(uiRefs) > 0 {
		uiRoot := root
		if r, err := findRoot(); err == nil {
			uiRoot = r
		}
		if code := uiAdd(uiRoot, uiRefs, flagBool(fs, "force"), flagBool(fs, "dry-run")); code != errs.ExitCodeSuccess || len(pkgs) == 0 {
			return code
		}
	}
	args = pkgs
	chain := resolver.DefaultChain()
	for _, raw := range args {
		spec, err := resolver.ParseSpec(raw)
		if err != nil {
			ui.err.Error(fmt.Sprintf("invalid package %q: %v", raw, err))
			return errs.ExitCodeUsage
		}
		resolved, err := chain.Resolve(spec)
		if err != nil {
			ui.err.Error(fmt.Sprintf("cannot resolve %q: %v", raw, err))
			return errs.ExitCodeFailure
		}
		version := spec.EffectiveVersion()
		slog.Info("adding package", "package", spec.Name, "version", version, "kind", resolved.Kind, "resolver", resolved.Installer.Describe())
		ui.out.Info(fmt.Sprintf("Adding %s (%s)...", spec.Name+"@"+version, resolved.Kind))
		if err := resolved.Installer.Add(root, version); err != nil {
			ui.err.Error(fmt.Sprintf("failed to add %q: %v", raw, err))
			return errs.ExitCodeFailure
		}
		ui.out.Success("Added " + spec.Name + "@" + version)
	}
	return errs.ExitCodeSuccess
}
