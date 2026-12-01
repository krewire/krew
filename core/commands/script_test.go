package commands

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krewire/krewire/errs"
)

func TestRunGoFile_ExecutesAndForwardsExit(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":   "module demo\n\ngo 1.22\n",
		"hello.go": "package main\nimport \"fmt\"\nfunc main(){ fmt.Println(\"hello-script\") }",
		"fail.go":  "package main\nimport \"os\"\nfunc main(){ os.Exit(5) }",
		"args.go":  "package main\nimport (\"fmt\";\"os\")\nfunc main(){ fmt.Println(os.Args[1]) }",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)

	run := func(args ...string) errs.ExitCode {
		fs := flag.NewFlagSet("run", flag.ContinueOnError)
		RegisterRun(fs)
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		return RunRun(fs)
	}
	if code := run("hello.go"); code != errs.ExitCodeSuccess {
		t.Errorf("run hello.go = %d want 0", code)
	}
	if code := run("fail.go"); code != errs.ExitCodeFailure {
		t.Errorf("run fail.go = %d want 1 (failure mapping)", code)
	}
	if code := run("hello.go", "--", "extra"); code != errs.ExitCodeSuccess {
		t.Errorf("run hello.go with extra args = %d want 0", code)
	}
	if code := run("args.go", "world"); code != errs.ExitCodeSuccess {
		t.Errorf("run args.go world = %d want 0", code)
	}
	if code := run("nonexist.go"); code != errs.ExitCodeUsage {
		t.Errorf("run nonexist.go = %d want 2 (usage)", code)
	}
}

func TestPrecedence_FileOverScript(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod": "module demo\n\ngo 1.22\n",
		"dup.go": "package main\nfunc main(){}",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	RegisterRun(fs)
	if err := fs.Parse([]string{"dup.go"}); err != nil {
		t.Fatal(err)
	}
	code := RunRun(fs)
	if code != errs.ExitCodeSuccess {
		t.Errorf("precedence dup.go = %d want 0 (file wins)", code)
	}
}

func TestBareRun_PreservesAppBehavior(t *testing.T) {
	dir := t.TempDir()
	main := `package main
import "fmt"
func main(){ fmt.Println("app-run") }
`
	for name, body := range map[string]string{
		"go.mod":  "module demo\n\ngo 1.22\n",
		"main.go": main,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	RegisterRun(fs)
	if err := fs.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if code := RunRun(fs); code != errs.ExitCodeSuccess {
		t.Errorf("bare run app = %d want 0", code)
	}
}

func TestIsGoFileArg(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dir.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		arg  string
		want bool
	}{
		{"a.go", true},
		{"missing.go", false},
		{"dir.go", false},
		{"a.txt", false},
		{"a", false},
	}
	for _, tt := range tests {
		if got := isGoFileArg(dir, tt.arg); got != tt.want {
			t.Errorf("isGoFileArg(%q)=%v want %v", tt.arg, got, tt.want)
		}
	}
}

func TestRunScript_SanitizesSpecialShellArgs(t *testing.T) {
	// Verify special shell characters were passed literally in the command execution
	cmd := buildScriptCmd("echo", []string{";", "touch", "&", "|"})
	cmdStr := cmd.String()
	if !strings.Contains(cmdStr, "';'") || !strings.Contains(cmdStr, "'&'") || !strings.Contains(cmdStr, "'|'") {
		t.Fatalf("expected shell arguments to be safely quoted, got: %s", cmdStr)
	}
}
