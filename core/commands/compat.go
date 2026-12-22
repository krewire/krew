package commands

import (
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/krewire/krew/core/release"
	kiwver "github.com/krewire/krew/core/version"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/version"
)

// RunCompat validates version compatibility across the whole Krewire ecosystem.
// It treats each module's `<module>/version.go` (`Version` + `EcosystemRequires`)
// as the authoritative compatibility contract and checks that every declared
// requirement is satisfied by the versions actually declared by the dependencies.
// This is the single entry point that turns the per-module version.go files into
// a repo-wide compatibility gate.
//
// Only modules that are checked out in the workspace are checked; a module that
// is not present is not given a made-up version. Outside a workspace, krew checks
// its own compiled-in requirements against the core version it was built with.
// The rule itself is version.Version.IsCompatible: while the required version is
// pre-1.0.0 the minor must match and the patch must be >= the required patch.
func RunCompat(_ *flag.FlagSet) errs.ExitCode {
	actual := make(map[string]version.Version)
	reqs := make(map[string]map[string]version.Version)

	if root, err := release.FindWorkspaceRoot(); err == nil {
		wsActual, aerr := release.ReadEcosystemActualVersions(root)
		wsReqs, rerr := release.ReadEcosystemRequirements(root)
		if aerr != nil || rerr != nil {
			fmt.Printf("  x cannot read ecosystem versions in %s: %v\n", root, errors.Join(aerr, rerr))
			return errs.ExitCodeFailure
		}
		for k, v := range wsActual {
			actual[k] = v
		}
		for k, v := range wsReqs {
			sub := make(map[string]version.Version, len(v))
			for sk, sv := range v {
				sub[sk] = sv
			}
			reqs[k] = sub
		}
	}

	// The core version compiled into krew and krew's own declaration are always
	// known; they stand in only when the workspace does not provide them.
	if _, ok := actual["krewire"]; !ok {
		actual["krewire"] = version.CurrentVersion
	}
	if _, ok := actual["krew"]; !ok {
		actual["krew"] = kiwver.Version
	}

	// Internal core packages track the master krewire version
	krewireVer := actual["krewire"]
	if krewireVer.String() == "" {
		krewireVer = version.CurrentVersion
	}
	for _, sub := range []string{"model", "version", "testing", "hub", "kiw", "boost"} {
		if _, exists := actual[sub]; !exists {
			actual[sub] = krewireVer
		}
	}

	// Include CLI requires if any
	if _, ok := reqs["krew"]; !ok {
		reqs["krew"] = make(map[string]version.Version)
	}
	for k, v := range kiwver.EcosystemRequires {
		reqs["krew"][k] = v
	}

	issues := version.CheckCompatibility(actual, reqs)
	if len(issues) > 0 {
		for _, err := range issues {
			fmt.Printf("  x %s\n", err.Error())
		}
		return errs.ExitCodeFailure
	}

	// Print mutual compatibility verification summary
	var modNames, absent []string
	for _, m := range release.Modules {
		if _, ok := actual[m.Name]; ok {
			modNames = append(modNames, m.Name)
		} else {
			absent = append(absent, m.Name)
		}
	}
	sort.Strings(modNames)
	sort.Strings(absent)
	fmt.Printf("Checked %d ecosystem modules (and %d core packages):\n", len(modNames), 6)
	for _, name := range modNames {
		actVer := actual[name]
		depReqs := reqs[name]
		if len(depReqs) == 0 {
			fmt.Printf("  • %s @ %s (no upstream dependencies)\n", name, actVer)
		} else {
			var parts []string
			var depKeys []string
			for k := range depReqs {
				depKeys = append(depKeys, k)
			}
			sort.Strings(depKeys)
			for _, k := range depKeys {
				parts = append(parts, fmt.Sprintf("%s@%s", k, depReqs[k]))
			}
			fmt.Printf("  • %s @ %s (requires: %s)\n", name, actVer, strings.Join(parts, ", "))
		}
	}

	for _, name := range absent {
		fmt.Printf("  - %s (no version file in this workspace; not checked)\n", name)
	}

	fmt.Println("ok: all module version declarations are mutually compatible")
	return errs.ExitCodeSuccess
}
