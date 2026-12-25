package commands

import (
	"flag"
	"runtime"
	"strings"

	"github.com/krewire/krew/app/modules/buildinfo"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/version"
)

func RunVersion(_ *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	ui.out.Intro("krew — Unified Developer Toolchain")

	ver := qualifiedVersion(buildinfo.ModKrewire)
	rows := [][]string{
		{"Krewire Ecosystem", ver},
		{"Signature", version.BuildSignature()},
		{"Go", runtime.Version() + " (" + runtime.GOOS + "/" + runtime.GOARCH + ")"},
	}
	if prov, ok := buildinfo.ReadProvenance(); ok && prov.Revision != "" {
		rev := prov.Revision
		if len(rev) > 8 {
			rev = rev[:8]
		}
		if prov.Modified {
			rev += "-dirty"
		}
		rows = append(rows, []string{"Commit", rev})
	}
	ui.out.Table([]string{"Component", "Value"}, rows)
	return errs.ExitCodeSuccess
}

func humanVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if v == "" || v == "devel" || v == buildinfo.DevelVersion {
		return "dev"
	}
	return "v" + v
}

// qualifiedVersion renders the module version for display: "v0.1.0" for a
// released tag, "v0.1.0 (dev)" when resolved from workspace sources, or "dev"
// when unknown.
func qualifiedVersion(path string) string {
	v, fromSource := buildinfo.ResolveVersion(path)
	human := humanVersion(v)
	if fromSource && human != "dev" {
		return human + " (dev)"
	}
	return human
}

func resolveVersion() string {
	v, _ := buildinfo.ResolveVersion(buildinfo.ModKrewire)
	return v
}
