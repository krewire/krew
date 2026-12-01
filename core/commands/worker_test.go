package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/krewire/krewire/errs"
)

func TestWorkerCommand_DLQListEmpty(t *testing.T) {
	dir := t.TempDir()
	gomod := "module myworker\n\ngo 1.26\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatal(err)
	}

	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	_ = os.Chdir(dir)

	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	RegisterWorker(fs)
	_ = fs.Set("dlq", "list")
	_ = fs.Set("queue", "file")

	code := RunWorker(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected exit code success, got %v", code)
	}
}

func TestWorkerCommand_AppWithWorkerConfigAllowed(t *testing.T) {
	dir := t.TempDir()
	gomod := "module myapp\n\ngo 1.26\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatal(err)
	}

	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	_ = os.Chdir(dir)

	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	RegisterWorker(fs)
	_ = fs.Set("dlq", "list")

	code := RunWorker(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected exit code success, got %v", code)
	}
}

func TestWorkerCommand_DLQClear(t *testing.T) {
	dir := t.TempDir()
	gomod := "module myworker\n\ngo 1.26\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatal(err)
	}

	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	_ = os.Chdir(dir)

	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	RegisterWorker(fs)
	_ = fs.Set("dlq", "clear")
	_ = fs.Set("queue", "file")

	code := RunWorker(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected exit code success, got %v", code)
	}
}

func TestWorkerCommand_DLQUnknownSubcommand(t *testing.T) {
	dir := t.TempDir()
	gomod := "module myworker\n\ngo 1.26\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatal(err)
	}

	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	_ = os.Chdir(dir)

	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	RegisterWorker(fs)
	_ = fs.Set("dlq", "unknown-action")

	code := RunWorker(fs)
	if code != errs.ExitCodeUsage {
		t.Fatalf("expected exit code usage, got %v", code)
	}
}
