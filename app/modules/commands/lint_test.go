package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	errs "pkg.krewire.com/go/core/errors"
)

func TestRunLint_DetectsDeprecatedAndCleanFiles(t *testing.T) {
	dir := t.TempDir()
	cleanFile := filepath.Join(dir, "clean.kiw")
	if err := os.WriteFile(cleanFile, []byte("<if={ok}><for x in={items}><span>{x}</span></for></if>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyFile := filepath.Join(dir, "legacy.kiw")
	if err := os.WriteFile(legacyFile, []byte("{{if .Ok}}<p>hi</p>{{end}}\n{#each xs as x}<span>{x}</span>{/each}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := lintKiwRoots([]string{cleanFile}, true)
	if err != nil {
		t.Fatalf("lintKiwRoots(clean): %v", err)
	}
	if len(res.Errors) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("expected 0 issues for clean.kiw, got errors=%v warnings=%v", res.Errors, res.Warnings)
	}

	tdDir := filepath.Join(dir, "testdata")
	if err := os.MkdirAll(tdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tdDir, "bad.kiw"), []byte("{#if unclosed}"), 0o644); err != nil {
		t.Fatal(err)
	}
	resDir, err := lintKiwRoots([]string{dir}, true)
	if err != nil {
		t.Fatalf("lintKiwRoots(dir): %v", err)
	}
	if resDir.FilesChecked != 2 {
		t.Fatalf("expected testdata/bad.kiw to be skipped (FilesChecked=2), got %d", resDir.FilesChecked)
	}

	resLegacy, err := lintKiwRoots([]string{legacyFile}, true)
	if err != nil {
		t.Fatalf("lintKiwRoots(legacy): %v", err)
	}
	if len(resLegacy.Warnings) == 0 {
		t.Fatalf("expected deprecation warnings for legacy.kiw")
	}

	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	RegisterLint(fs)
	if err := fs.Parse([]string{"--strict", legacyFile}); err != nil {
		t.Fatal(err)
	}
	if code := RunLint(fs); code != errs.ExitCodeFailure {
		t.Fatalf("expected ExitCodeFailure under --strict, got %v", code)
	}
}

func TestLintGoRoots_DetectsFormatAndAuthoringIssues(t *testing.T) {
	dir := t.TempDir()
	badGo := filepath.Join(dir, "bad.go")
	src := `package demo
import (
"context"
"errors"
"fmt"
)
func DoWork(id string, ctx context.Context) error {
	_ = context.Background()
	for i := 0; i < 2; i++ {
		defer fmt.Println(i)
	}
	err := errors.New(fmt.Sprintf("plain"))
	if err != nil {
	}
	return err
}
`
	if err := os.WriteFile(badGo, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	checked, goErrs, goWarns, err := lintGoRoots([]string{dir})
	if err != nil {
		t.Fatalf("lintGoRoots: %v", err)
	}
	if checked != 1 || len(goErrs) != 0 {
		t.Fatalf("checked=%d errs=%v", checked, goErrs)
	}
	want := []string{"GO-FMT-001", "GO-CTX-001", "GO-CTX-002", "GO-LOOP-001", "GO-STR-001", "GO-STR-002", "GO-ERR-001"}
	for _, code := range want {
		found := false
		for _, w := range goWarns {
			if contains(w.Message, code) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected %s in Go lint warnings, got %+v", code, goWarns)
		}
	}
}

func TestLintKiwNaming_EnforcesPascalAndKebabCase(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel string) string {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("<div>ok</div>\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return full
	}

	okFiles := []string{
		mustWrite("components/Button.kiw"),
		mustWrite("layouts/App.kiw"),
		mustWrite("templates/Console.kiw"),
		mustWrite("pages/index.kiw"),
		mustWrite("pages/404.kiw"),
		mustWrite("pages/device-login.kiw"),
	}
	for _, f := range okFiles {
		if diags := lintKiwNaming(f); len(diags) != 0 {
			t.Errorf("expected no naming warning for %s, got %+v", f, diags)
		}
	}

	badComp := mustWrite("components/my-card.kiw")
	if diags := lintKiwNaming(badComp); len(diags) != 1 || !contains(diags[0].Message, "KIW-NAME-001") {
		t.Errorf("expected KIW-NAME-001 for %s, got %+v", badComp, diags)
	}
	badLayout := mustWrite("layouts/app.kiw")
	if diags := lintKiwNaming(badLayout); len(diags) != 1 || !contains(diags[0].Message, "KIW-NAME-001") {
		t.Errorf("expected KIW-NAME-001 for %s, got %+v", badLayout, diags)
	}
	badPagePascal := mustWrite("pages/DeviceLogin.kiw")
	if diags := lintKiwNaming(badPagePascal); len(diags) != 1 || !contains(diags[0].Message, "KIW-NAME-002") {
		t.Errorf("expected KIW-NAME-002 for %s, got %+v", badPagePascal, diags)
	}
	badPageSnake := mustWrite("pages/admin_dashboard.kiw")
	if diags := lintKiwNaming(badPageSnake); len(diags) != 1 || !contains(diags[0].Message, "KIW-NAME-002") {
		t.Errorf("expected KIW-NAME-002 for %s, got %+v", badPageSnake, diags)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
