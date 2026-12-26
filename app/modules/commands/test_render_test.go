package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/errors"
)

func TestParseGoTestJSONAndRenderModes(t *testing.T) {
	raw := []byte(`{"Action":"output","Package":"example.com/app/foo","Test":"TestPass","Output":"=== RUN   TestPass\n"}
{"Action":"pass","Package":"example.com/app/foo","Test":"TestPass","Elapsed":0.02}
{"Action":"output","Package":"example.com/app/foo","Test":"TestFail/sub","Output":"expected 1 got 2\n"}
{"Action":"fail","Package":"example.com/app/foo","Test":"TestFail/sub","Elapsed":0.01}
{"Action":"fail","Package":"example.com/app/foo","Test":"TestFail","Elapsed":0.03}
{"Action":"skip","Package":"example.com/app/foo","Test":"TestSkip","Elapsed":0.00}
{"Action":"output","Package":"example.com/app/foo","Output":"ok  \texample.com/app/foo\t0.05s\tcoverage: 72.5% of statements\n"}
{"Action":"fail","Package":"example.com/app/foo","Elapsed":0.05}
`)

	sum := parseGoTestJSON(raw, 55, false)
	if sum.Passed {
		t.Fatal("expected Passed=false")
	}
	if sum.Packages != 1 || sum.TotalPassed != 1 || sum.TotalFailed != 1 || sum.TotalSkip != 1 {
		t.Fatalf("unexpected counts: %+v", sum)
	}
	if sum.PkgResults[0].Coverage != "72.5%" {
		t.Fatalf("expected coverage 72.5%%, got %q", sum.PkgResults[0].Coverage)
	}
	if sum.Tests[0].Status != "fail" || sum.Tests[0].Output == "" {
		t.Fatalf("expected failing test sorted first with captured subtest output: %+v", sum.Tests[0])
	}

	// Ensure all non-interactive render modes execute cleanly without panics.
	renderTestSummary(sum, tui.ModeColored)
	renderTestSummary(sum, tui.ModePlain)
	renderTestSummary(sum, tui.ModeAgent)
	renderTestSummary(sum, tui.ModeJSON)
}

func TestRunTest_AgentAndPlainModes(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":      "module sampletest\n\ngo 1.27\n",
		"add.go":      "package sampletest\nfunc Add(a, b int) int { return a + b }\n",
		"add_test.go": "package sampletest\nimport \"testing\"\nfunc TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal(\"bad\") } }\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	RegisterTest(fs)
	if err := fs.Parse([]string{"--agent"}); err != nil {
		t.Fatal(err)
	}
	if code := RunTest(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunTest(--agent) failed: %v", code)
	}
}
