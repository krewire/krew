package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/krewire/krew/core/guard"
	errs "pkg.krewire.com/go/core/errors"
)

// RegisterGuard registers flags for `krew guard`.
func RegisterGuard(fs *flag.FlagSet) {
	fs.Bool("json", false, "emit guard report or rules as JSON")
	fs.Bool("strict", false, "treat warnings as failures")
	fs.String("disable", "", "comma-separated built-in or custom rule IDs to disable")
}

// RunGuard executes `krew guard [check|list|init]`.
func RunGuard(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()

	sub := "check"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "check", "list", "init", "help":
			sub = args[0]
			rest = args[1:]
		}
	}
	if sub == "help" || flagBool(fs, "help") {
		ui.out.Intro("krew guard — Configurable Built-in & Custom Project Rules")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"check", "Scan project using built-in + .krewire/guard.yaml rules (default)"},
			{"list", "List all built-in and custom rules with enabled/disabled status"},
			{"init", "Create starter .krewire/guard.yaml configuration"},
		})
		return errs.ExitCodeSuccess
	}

	subFs := flag.NewFlagSet("guard "+sub, flag.ContinueOnError)
	RegisterGuard(subFs)
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	asJSON := flagBool(subFs, "json") || flagBool(fs, "json")
	strict := flagBool(subFs, "strict") || flagBool(fs, "strict")
	rawDisable := firstNonEmpty(flagValue(subFs, "disable"), flagValue(fs, "disable"))
	var extraDisable []string
	for _, part := range strings.Split(rawDisable, ",") {
		if t := strings.TrimSpace(part); t != "" {
			extraDisable = append(extraDisable, t)
		}
	}

	root, err := os.Getwd()
	if err != nil {
		return fail(err)
	}

	switch sub {
	case "init":
		path, err := guard.InitConfig(root)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		if asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"config_path": path})
			return errs.ExitCodeSuccess
		}
		ui.out.Success("Created " + path)
		return errs.ExitCodeSuccess

	case "list":
		rules, cfgPath, err := guard.LoadRules(root, extraDisable)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		if asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{"config_path": cfgPath, "rules": rules})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew guard — Active & Disabled Rules")
		rows := make([][]string, 0, len(rules))
		for _, r := range rules {
			origin := "custom"
			if r.BuiltIn {
				origin = "built-in"
			}
			state := "enabled"
			if !r.Enabled {
				state = "disabled"
			}
			rows = append(rows, []string{r.ID, origin, string(r.Severity), state, r.Description})
		}
		ui.out.Table([]string{"ID", "Origin", "Severity", "Status", "Description"}, rows)
		return errs.ExitCodeSuccess

	default:
		rep, err := guard.Run(root, guard.RunOptions{Disable: extraDisable, Strict: strict})
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		if asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
			if !rep.Passed {
				return errs.ExitCodeFailure
			}
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew guard — Static Guard Report")
		if len(rep.Findings) == 0 {
			ui.out.Success(fmt.Sprintf("Passed (%d rules checked, %d disabled, 0 findings).", rep.RulesCount, rep.DisabledCount))
			return errs.ExitCodeSuccess
		}
		rows := make([][]string, 0, len(rep.Findings))
		for _, f := range rep.Findings {
			rows = append(rows, []string{f.RuleID, string(f.Severity), fmt.Sprintf("%s:%d", f.File, f.Line), f.Message})
		}
		ui.out.Table([]string{"Rule", "Severity", "Location", "Message"}, rows)
		if !rep.Passed {
			ui.err.Error(fmt.Sprintf("Guard failed: %d error(s), %d warning(s).", rep.Errors, rep.Warnings))
			return errs.ExitCodeFailure
		}
		ui.out.Warn(fmt.Sprintf("Guard passed with %d warning(s).", rep.Warnings))
		return errs.ExitCodeSuccess
	}
}
