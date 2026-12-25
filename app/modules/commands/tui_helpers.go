package commands

import (
	"os"

	"pkg.krewire.com/go/tui/core/prompt"
	"pkg.krewire.com/go/tui/term"
)

// cmdTUI bundles Krewire TUI prompt.IO writers bound to stdout and stderr.
type cmdTUI struct {
	out *prompt.IO
	err *prompt.IO
}

func newCmdTUI() cmdTUI {
	outW := promptOut
	if outW == nil {
		outW = os.Stdout
	}
	var outTerm *term.Terminal
	if f, ok := outW.(*os.File); ok {
		outTerm = term.NewTerminalFor(f)
	}
	return cmdTUI{
		out: &prompt.IO{
			In:   promptIn,
			Out:  outW,
			Term: outTerm,
		},
		err: &prompt.IO{
			In:   promptIn,
			Out:  os.Stderr,
			Term: term.NewTerminalFor(os.Stderr),
		},
	}
}
