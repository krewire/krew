package commands

import (
	"flag"
	"os"

	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
)

// cmdTUI bundles Krewire TUI prompt.IO writers bound to stdout and stderr,
// automatically adapting to the active global output mode (--colored default, --plain, --ui, --json, --agent, --compact).
type cmdTUI struct {
	out  *prompt.IO
	err  *prompt.IO
	mode tui.OutputMode
}

func isBoolSet(fs *flag.FlagSet, name string) bool {
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag() && flagProvided(fs, name) && f.Value.String() == "true"
}

func resolveCmdOutputMode(fs ...*flag.FlagSet) tui.OutputMode {
	for _, set := range fs {
		if set == nil {
			continue
		}
		if isBoolSet(set, "json") {
			return tui.ModeJSON
		}
		if isBoolSet(set, "compact") {
			return tui.ModeCompact
		}
		if isBoolSet(set, "agent") {
			return tui.ModeAgent
		}
		if isBoolSet(set, "ui") {
			return tui.ModeUI
		}
		if isBoolSet(set, "plain") {
			return tui.ModePlain
		}
		if isBoolSet(set, "colored") {
			return tui.ModeColored
		}
	}
	return tui.ActiveOutputMode()
}

func newCmdTUI() cmdTUI {
	mode := tui.ActiveOutputMode()
	plain := mode == tui.ModePlain || mode == tui.ModeAgent || mode == tui.ModeCompact || mode == tui.ModeJSON
	outW := promptOut
	if outW == nil {
		outW = os.Stdout
	}
	var outTerm *term.Terminal
	if plain {
		outTerm = &term.Terminal{Out: outW, ColorSupported: false}
	} else if f, ok := outW.(*os.File); ok {
		outTerm = term.NewTerminalFor(f)
	}
	var errTerm *term.Terminal
	if plain {
		errTerm = &term.Terminal{Out: os.Stderr, ColorSupported: false}
	} else {
		errTerm = term.NewTerminalFor(os.Stderr)
	}
	return cmdTUI{
		mode: mode,
		out: &prompt.IO{
			In:    promptIn,
			Out:   outW,
			Term:  outTerm,
			Plain: plain,
		},
		err: &prompt.IO{
			In:    promptIn,
			Out:   os.Stderr,
			Term:  errTerm,
			Plain: plain,
		},
	}
}
