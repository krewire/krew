package commands

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestFormatCompactGoTest_Pass(t *testing.T) {
	out := "ok  \texample.com/a\t0.012s\nok  \texample.com/b\t(cached)\n"
	got := formatCompactGoTest(out, 0)
	if got != "PASS: 2 ok, 1 cached\n" {
		t.Fatalf("got %q, want %q", got, "PASS: 2 ok, 1 cached\n")
	}
}

func TestFormatCompactGoTest_Fail(t *testing.T) {
	out := "--- FAIL: TestFoo (0.00s)\n    foo_test.go:10: boom\nFAIL\t\texample.com/a\t0.012s\n"
	got := formatCompactGoTest(out, 1)
	if !strings.Contains(got, "FAIL (exit 1):") || !strings.Contains(got, "--- FAIL: TestFoo") {
		t.Fatalf("unexpected compact fail output: %q", got)
	}
}

func TestEvaluateCompactGuard(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{`{"tool_input":{"CommandLine":"go test -v ./..."}}`, "krew compact go-test"},
		{`{"tool_input":{"CommandLine":"git diff"}}`, "krew compact git-diff"},
		{`{"tool_input":{"CommandLine":"find . -name '*.go'"}}`, "krew compact map"},
		{`{"tool_input":{"CommandLine":"cat README.md"}}`, "krew compact slice"},
		{`{"tool_input":{"CommandLine":"git log"}}`, "-n <limit> --oneline"},
		{`{"tool_input":{"CommandLine":"docker build ."}}`, "--quiet"},
	}
	for _, tc := range cases {
		tips := evaluateCompactGuard([]byte(tc.cmd))
		joined := strings.Join(tips, "\n")
		if !strings.Contains(joined, tc.want) {
			t.Errorf("guard(%s) = %q, want substring %q", tc.cmd, joined, tc.want)
		}
	}
}

func TestFormatCompactSlice(t *testing.T) {
	got := formatCompactSlice("a\nb\nc\nd\n", 2, 3)
	want := "   2: b\n   3: c\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatCompactMap(t *testing.T) {
	dir := t.TempDir()
	cmdDir := filepath.Join(dir, "cmd", "app")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := formatCompactMap(dir)
	if !strings.Contains(got, "cmd  cmd/app (1 go)") {
		t.Fatalf("got %q, want cmd/app entry", got)
	}
}

func TestRunCompact_NoArgs(t *testing.T) {
	fs := flag.NewFlagSet("compact", flag.ContinueOnError)
	RegisterCompact(fs)
	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if code := RunCompact(fs); code != errs.ExitCodeFailure {
		t.Fatalf("got exit code %v, want failure", code)
	}
}
