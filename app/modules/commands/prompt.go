package commands

import (
	"bufio"
	"flag"
	"io"
	"os"

	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
)

// Prompt I/O and terminal detection, replaceable in tests.
var (
	promptIn    io.Reader = os.Stdin
	promptOut   io.Writer
	interactive = func() bool {
		if !term.IsTerminal(os.Stdin) || !term.IsTerminal(os.Stdout) {
			return false
		}
		// /dev/null is a character device too; it never answers.
		in, err := os.Stdin.Stat()
		if err != nil {
			return false
		}
		null, err := os.Stat(os.DevNull)
		return err != nil || !os.SameFile(in, null)
	}
)

// shouldPrompt reports whether a command may ask questions: stdin is a
// terminal and --no-input was not given.
func shouldPrompt(fs *flag.FlagSet) bool {
	return !flagBool(fs, "no-input") && interactive()
}

// newPromptIO constructs a Krewire TUI prompt.IO bound to promptIn/promptOut.
func newPromptIO() *prompt.IO {
	out := promptOut
	if out == nil {
		out = os.Stdout
	}
	return &prompt.IO{In: promptIn, Out: out}
}

// ask prints question and returns the trimmed answer, or def when empty.
func ask(r *bufio.Reader, question, def string) string {
	p := &prompt.IO{In: r, Out: promptOut}
	ans, err := p.Text(prompt.TextOptions{
		Label:   question,
		Default: def,
	})
	if err != nil {
		return def
	}
	return ans
}
