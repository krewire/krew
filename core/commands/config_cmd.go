package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/krewire/krew/core/config"
	"github.com/krewire/krewire/errs"
)

// RegisterConfig registers flags for the config command.
func RegisterConfig(fs *flag.FlagSet) {
	fs.Bool("json", false, "print resolved zero-configuration as JSON")
}

// RunConfig prints the resolved zero-configuration inferred for the current project.
func RunConfig(fs *flag.FlagSet) errs.ExitCode {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew config: %v\n", err)
		return errs.ExitCodeFailure
	}
	cfg, err := config.Load(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew config: %v\n", err)
		return errs.ExitCodeFailure
	}
	if flagBool(fs, "json") {
		out, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(out))
		return errs.ExitCodeSuccess
	}
	fmt.Printf("name: %s\ntitle: %s\noutput: %s\nbase: %s\nprefix: %s\n", cfg.Name, cfg.Title, cfg.Output, cfg.Base, cfg.Styles.Prefix)
	return errs.ExitCodeSuccess
}
