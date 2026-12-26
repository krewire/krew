package commands

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/web/docs"
	"pkg.krewire.com/go/web/server/ssg"
)

func TestVersionedAssetURLs(t *testing.T) {
	cases := []struct {
		name    string
		urls    []string
		version string
		want    []string
	}{
		{"stamps version", []string{"/assets/a.css"}, "0.1.0", []string{"/assets/a.css?v=0.1.0"}},
		{"strips v prefix", []string{"/assets/a.css"}, "v1.2.3", []string{"/assets/a.css?v=1.2.3"}},
		{"no version leaves urls untouched", []string{"/assets/a.css"}, "", []string{"/assets/a.css"}},
		{"empty urls", nil, "1.0.0", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := versionedAssetURLs(c.urls, c.version)
			if len(got) != len(c.want) {
				t.Fatalf("got %d urls %v, want %d %v", len(got), got, len(c.want), c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("url[%d] = %q, want %q", i, got[i], c.want[i])
				}
			}
		})
	}
}

func TestWithoutAssetDropsMatchingEntry(t *testing.T) {
	plan := []string{"/assets/style.css", "/assets/tailwind.css", "/assets/krewire.css"}
	got := withoutAsset(plan, book.StylesheetName)
	if len(got) != 2 {
		t.Fatalf("got %v, want 2 entries", got)
	}
	for _, u := range got {
		if strings.Contains(u, "krewire.css") {
			t.Errorf("krewire.css must be dropped, got %q", u)
		}
	}
}

// TestBookStylesheetIsPartOfTheSitePlan pins the coupling between pkg/book and
// pkg/web/ssg: the site's asset plan lists the book's stylesheet, and the
// devtool filters it out because the book links it itself. If either side renames
// it, this test fails instead of the page loading the stylesheet twice.
func TestBookStylesheetIsPartOfTheSitePlan(t *testing.T) {
	s := ssg.New().
		Asset("assets/style.css", "").
		Asset(book.StylesheetName, "")
	css, _ := s.InjectedAssets()
	found := false
	for _, u := range css {
		if strings.HasSuffix(u, book.StylesheetName) {
			found = true
		}
	}
	if !found {
		t.Fatalf("site plan %v does not contain %q", css, book.StylesheetName)
	}
	if got := withoutAsset(css, book.StylesheetName); len(got) != len(css)-1 {
		t.Errorf("filtering removed %d entries, want 1", len(css)-len(got))
	}
}

func TestWithoutAssetKeepsUnrelatedEntries(t *testing.T) {
	plan := []string{"/assets/style.css", "/assets/app.js"}
	got := withoutAsset(plan, "assets/not-present.css")
	if len(got) != len(plan) {
		t.Errorf("got %v, want the plan unchanged", got)
	}
}

func TestProgressiveBuild_BothManuscriptAndSSG(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, ".krewire", "build")

	configContent := `
name: test-progressive
`
	if err := os.WriteFile(filepath.Join(dir, "krewire.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatal(err)
	}

	layoutsDir := filepath.Join(dir, "layouts")
	if err := os.MkdirAll(layoutsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layoutsDir, "Base.kiw"), []byte("<html><head><title>{{.Title}}</title></head><body>{{.Content}}</body></html>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pagesDir := filepath.Join(dir, "pages")
	if err := os.MkdirAll(pagesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pageContent := "---\ntitle: Home\nlayout: Base\n---\n<h1>Landing Page</h1>\n"
	if err := os.WriteFile(filepath.Join(pagesDir, "index.kiw"), []byte(pageContent), 0o644); err != nil {
		t.Fatal(err)
	}

	bookDir := filepath.Join(dir, "content")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "intro.md"), []byte("# Intro\nBook content here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	code := RunBuild(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild failed with exit code %v", code)
	}

	if _, err := os.Stat(filepath.Join(outDir, "local", "index.html")); err != nil {
		t.Errorf("expected ssg index.html in output: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "docs", "intro.html")); err != nil {
		t.Errorf("expected book docs/intro.html in output: %v", err)
	}
}

func TestRunBuild_AppBinary(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, ".krewire", "build")

	for name, content := range map[string]string{
		"go.mod":  "module testapp\n\ngo 1.22\n",
		"main.go": "package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"ok\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	chdir(t, dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)

	code := RunBuild(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild failed with exit code %v", code)
	}

	binPath := filepath.Join(outDir, "bin", "testapp")
	if _, err := os.Stat(binPath); err != nil {
		t.Errorf("expected binary %s to be created: %v", binPath, err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "local", ".krw-build-manifest")); err != nil {
		t.Errorf("expected .krw-build-manifest: %v", err)
	}
}

func TestRunBuild_InfraPlan(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, ".krewire", "build")

	for name, content := range map[string]string{
		"go.mod":             "module my-cloud\n\ngo 1.26\n",
		"infra/blueprint.go": "package infra\n",
	} {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	chdir(t, dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)
	_ = fs.Set("plan", "true")

	code := RunBuild(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild failed with exit code %v", code)
	}

	planFile := filepath.Join(outDir, "infra", "plan.json")
	data, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatalf("expected plan.json to be created: %v", err)
	}
	if !strings.Contains(string(data), "my-cloud") {
		t.Errorf("plan.json missing my-cloud resource: %s", string(data))
	}
}

func TestRefreshBundleHashes(t *testing.T) {
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets", "images")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "krewire.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "krewire.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "logo.svg"), []byte("<svg></svg>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "favicon.ico"), []byte("ico-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Extra fallback root simulating hybrid prod/ directory for book builds.
	fallback := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fallback, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fallback, "assets", "extra.js"), []byte("console.log(2)"), 0o644); err != nil {
		t.Fatal(err)
	}

	htmlPath := filepath.Join(dir, "index.html")
	input := strings.Join([]string{
		`<link rel="stylesheet" href="/assets/krewire.css?v=00000000"/>`,
		`<script src="/assets/krewire.js?v=11111111"></script>`,
		`<img src="/assets/images/logo.svg" alt="">`,
		`<link rel="icon" href="/favicon.ico?v=2">`,
		`<script src="/assets/extra.js?foo=1&v=old"></script>`,
		`<img src="/assets/missing.png" alt="">`,
		`<a href="https://example.com/app.js">ext</a>`,
	}, "")
	if err := os.WriteFile(htmlPath, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}
	applyAssetContentHashes(dir, fallback)
	gotBytes, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(gotBytes)
	for _, stale := range []string{"00000000", "11111111", "v=2", "v=old"} {
		if strings.Contains(got, stale) {
			t.Fatalf("expected stale token %q to be replaced, got: %s", stale, got)
		}
	}
	for _, want := range []string{
		"/assets/krewire.css?v=",
		"/assets/krewire.js?v=",
		"/assets/images/logo.svg?v=",
		"/favicon.ico?v=",
		"/assets/extra.js?foo=1&v=",
		`src="/assets/missing.png"`,
		`href="https://example.com/app.js"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in output, got: %s", want, got)
		}
	}
}

func TestRunBuild_PreInitRequiresInit(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":       "module starter\n\ngo 1.22\n",
		"main.go":      "package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"hello, krewire\") }\n",
		"krewire.yaml": "title: Starter\n",
		".gitignore":   ".krewire/\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	chdir(t, dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)

	code := RunBuild(fs)
	if code != errs.ExitCodeUsage {
		t.Fatalf("RunBuild on pre-init = %v, want ExitCodeUsage (2)", code)
	}
}

func TestRunBuild_WorkerAndService(t *testing.T) {
	for _, targetName := range []string{"worker", "service"} {
		t.Run(targetName, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range map[string]string{
				"go.mod":  "module " + targetName + "-app\n\ngo 1.22\n",
				"main.go": "package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"ok\") }\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			chdir(t, dir)
			fs := flag.NewFlagSet("build", flag.ContinueOnError)
			RegisterBuild(fs)

			code := RunBuild(fs)
			if code != errs.ExitCodeSuccess {
				t.Fatalf("RunBuild on %s failed: %v", targetName, code)
			}
			binPath := filepath.Join(dir, ".krewire", "build", "bin", targetName+"-app")
			if _, err := os.Stat(binPath); err != nil {
				t.Fatalf("expected binary at %s: %v", binPath, err)
			}
		})
	}
}

func TestRunBuild_WasmAutomaticSideBySide(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, ".krewire", "build")

	for name, content := range map[string]string{
		"go.mod":           "module testwasm\n\ngo 1.22\n",
		"pages/index.html": "<!DOCTYPE html><html><body><h1>Hello</h1></body></html>",
		"wasm/main.go":     "package main\nfunc main() {}\n",
	} {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	chdir(t, dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)

	code := RunBuild(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild failed: %v", code)
	}

	wasmFile := filepath.Join(outDir, "runtime.wasm")
	if _, err := os.Stat(wasmFile); err != nil {
		t.Fatalf("expected runtime.wasm at %s: %v", wasmFile, err)
	}
	wasmAsset := filepath.Join(outDir, "assets", "runtime.wasm")
	if _, err := os.Stat(wasmAsset); err != nil {
		t.Fatalf("expected assets/runtime.wasm at %s: %v", wasmAsset, err)
	}
}

func TestRunBuild_FluidHybridProject(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/hybrid-app\n\ngo 1.24\n")
	writeFile(t, filepath.Join(dir, "main.go"), `package main

import "fmt"

func main() {
	fmt.Println("hybrid server running")
}
`)
	writeFile(t, filepath.Join(dir, "layouts", "Base.kiw"), `<html><head><title>{{.Title}}</title></head><body>{{.Content}}</body></html>`)
	writeFile(t, filepath.Join(dir, "pages", "index.kiw"), `---
title: Welcome
---
<h1>Welcome to Hybrid App</h1>
`)

	chdir(t, dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)

	code := RunBuild(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild failed on fluid hybrid project: %v", code)
	}

	binPath := filepath.Join(dir, ".krewire", "build", "bin", "hybrid-app")
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("expected binary at %s: %v", binPath, err)
	}

	htmlPath := filepath.Join(dir, ".krewire", "build", "local", "index.html")
	if _, err := os.Stat(htmlPath); err != nil {
		t.Fatalf("expected SSG page at %s: %v", htmlPath, err)
	}
}

func TestBuild_SeparatesOutputByEnv(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/site\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "layouts", "Base.kiw"), []byte("<!doctype html><html><body>{content}</body></html>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "index.kiw"), []byte("---\nlayout: Base\n---\n<h1>Home</h1>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	chdir(t, dir)
	// Default (no --env flag) writes to .krewire/build/local
	fsDef := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fsDef)
	if code := RunBuild(fsDef); code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild(default) failed: %v", code)
	}
	if _, err := os.Stat(filepath.Join(dir, ".krewire", "build", "local", "index.html")); err != nil {
		t.Fatalf("expected default local env output: %v", err)
	}

	for _, env := range []string{"staging", "testing", "production", "prod", "qa"} {
		fs := flag.NewFlagSet("build", flag.ContinueOnError)
		RegisterBuild(fs)
		if err := fs.Parse([]string{"--env", env}); err != nil {
			t.Fatal(err)
		}
		if code := RunBuild(fs); code != errs.ExitCodeSuccess {
			t.Fatalf("RunBuild(--env %s) failed: %v", env, code)
		}
	}

	for _, envDir := range []string{"local", "staging", "testing", "prod", "qa"} {
		p := filepath.Join(dir, ".krewire", "build", envDir, "index.html")
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected isolated env output at %s: %v", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".krewire", "build", "production")); err == nil {
		t.Fatalf("expected production build output to use .krewire/build/prod, not .krewire/build/production")
	}
}

func TestBuild_ViewsPagesWithoutGoMod(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "views", "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "views", "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "views", "layouts", "Base.kiw"), []byte("<!doctype html><html><body>{content}</body></html>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "views", "pages", "index.kiw"), []byte("---\nlayout: Base\n---\n<h1>ViewsHome</h1>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	chdir(t, dir)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	RegisterBuild(fs)
	if err := fs.Parse([]string{"--env", "production"}); err != nil {
		t.Fatal(err)
	}
	if code := RunBuild(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunBuild(views/pages without go.mod) failed: %v", code)
	}
	out := filepath.Join(dir, ".krewire", "build", "prod", "index.html")
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("expected built output at %s: %v", out, err)
	}
	if !strings.Contains(string(data), "ViewsHome") {
		t.Fatalf("unexpected output: %s", data)
	}
}
