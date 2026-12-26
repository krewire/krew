package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/krewire/krew/app/modules/buildinfo"
	tui "github.com/krewire/ui/tui/core"
	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/version"
)

func RunVersion(fs *flag.FlagSet) errs.ExitCode {
	mode := resolveCmdOutputMode(fs)
	ver := qualifiedVersion(buildinfo.ModKrewire)
	sig := version.BuildSignature()
	goVer := runtime.Version() + " (" + runtime.GOOS + "/" + runtime.GOARCH + ")"
	commit := ""
	if prov, ok := buildinfo.ReadProvenance(); ok && prov.Revision != "" {
		commit = prov.Revision
		if len(commit) > 8 {
			commit = commit[:8]
		}
		if prov.Modified {
			commit += "-dirty"
		}
	}

	switch mode {
	case tui.ModeJSON:
		payload := map[string]string{
			"krewire":   ver,
			"signature": sig,
			"go":        goVer,
		}
		if commit != "" {
			payload["commit"] = commit
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return errs.ExitCodeSuccess
	case tui.ModeAgent:
		line := fmt.Sprintf("version krewire=%q signature=%q go=%q", ver, sig, goVer)
		if commit != "" {
			line += fmt.Sprintf(" commit=%q", commit)
		}
		fmt.Fprintln(os.Stdout, line)
		return errs.ExitCodeSuccess
	case tui.ModeCompact:
		line := fmt.Sprintf("krew %s · %s", ver, goVer)
		if commit != "" {
			line += " · " + commit
		}
		fmt.Fprintln(os.Stdout, line)
		return errs.ExitCodeSuccess
	}

	ui := newCmdTUI()
	ui.out.Intro("krew — Unified Developer Toolchain")
	rows := [][]string{
		{"Krewire Ecosystem", ver},
		{"Signature", sig},
		{"Go", goVer},
	}
	if commit != "" {
		rows = append(rows, []string{"Commit", commit})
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
