package commands_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krewire/krew/app/modules/commands"
	"pkg.krewire.com/go/core/errors"
)

func TestRunKeyGenerate(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")

	// 1. Fresh generate writes APP_KEY to .env
	fs := flag.NewFlagSet("key", flag.ContinueOnError)
	commands.RegisterKey(fs)
	_ = fs.Parse([]string{"generate", "--env", envFile})
	if code := commands.RunKey(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunKey(generate) = %v, want 0", code)
	}
	data, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if !strings.Contains(string(data), "APP_KEY=base64:") {
		t.Fatalf("expected APP_KEY=base64: in .env, got %q", string(data))
	}

	// 2. Second generate without --force refuses to overwrite existing APP_KEY
	fs2 := flag.NewFlagSet("key", flag.ContinueOnError)
	commands.RegisterKey(fs2)
	_ = fs2.Parse([]string{"generate", "--env", envFile})
	if code := commands.RunKey(fs2); code != errs.ExitCodeFailure {
		t.Fatalf("RunKey(generate without --force) = %v, want ExitCodeFailure", code)
	}

	// 3. With --force overwrites APP_KEY
	fs3 := flag.NewFlagSet("key", flag.ContinueOnError)
	commands.RegisterKey(fs3)
	_ = fs3.Parse([]string{"generate", "--force", "--env", envFile})
	if code := commands.RunKey(fs3); code != errs.ExitCodeSuccess {
		t.Fatalf("RunKey(generate --force) = %v, want 0", code)
	}
}
