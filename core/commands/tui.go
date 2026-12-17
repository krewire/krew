package commands

import (
	"flag"
	"fmt"
	"os"

	"go.krewire.com/core/errors"
	"go.krewire.com/tui/core/prompt"
	"go.krewire.com/tui/term"
)

// RegisterTUI registers flags for the tui command.
func RegisterTUI(fs *flag.FlagSet) {}

const tuiUsage = `usage:
  krew tui demo    run an interactive-style Krewire TUI prompt showcase
  krew tui info    show Krewire TUI runtime and terminal capabilities`

// RunTUI dispatches the Krewire TUI showcase and inspection subcommands.
func RunTUI(fs *flag.FlagSet) errs.ExitCode {
	args := fs.Args()
	sub := "demo"
	if len(args) > 0 {
		sub = args[0]
	}

	p := &prompt.IO{
		In:   os.Stdin,
		Out:  os.Stdout,
		Term: term.NewTerminalFor(os.Stdout),
	}

	switch sub {
	case "demo":
		p.Intro("Krewire TUI")
		p.Note("Unified terminal UI primitives from go.krewire.com/tui/core/prompt.", "Krewire TUI")
		p.Table(
			[]string{"Package", "Language", "Role"},
			[][]string{
				{"go.krewire.com/tui/core", "Go", "CLI app router, flags, and command runner"},
				{"go.krewire.com/tui/core/prompt", "Go", "Interactive prompts, tables, spinners, and bars"},
				{"@krewire/tui", "TypeScript", "Zero-dependency polyglot TUI runtime"},
			},
		)
		p.Progress("Showcase", 3, 3, 24)
		p.Outro("Krewire TUI ready via krew tui")
		return errs.ExitCodeSuccess
	case "info":
		p.Intro("Krewire TUI Runtime Info")
		p.Note(fmt.Sprintf("ColorSupported: %v", p.Term.ColorSupported), "Terminal")
		p.Outro("Done")
		return errs.ExitCodeSuccess
	case "help", "-h", "--help":
		fmt.Fprintln(os.Stdout, tuiUsage)
		return errs.ExitCodeSuccess
	default:
		fmt.Fprintf(os.Stderr, "unknown tui subcommand %q\n%s\n", sub, tuiUsage)
		return errs.ExitCodeUsage
	}
}
