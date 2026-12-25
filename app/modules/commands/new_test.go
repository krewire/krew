package commands

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestRegisterNew(t *testing.T) {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)

	expectedFlags := []string{
		"module", "dir", "site", "book", "cli",
		"app", "worker", "service", "gateway", "infra",
		"monorepo", "apps",
		"template", "title", "no-input",
	}
	for _, name := range expectedFlags {
		if fs.Lookup(name) == nil {
			t.Errorf("flag %q was not registered by RegisterNew", name)
		}
	}
}

func TestRunNew_DefaultAndExplicitApp(t *testing.T) {
	for _, tc := range []struct {
		name        string
		flag        string
		projectName string
	}{
		{"default app", "", "default-app-proj"},
		{"explicit app", "app", "explicit-app-proj"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)

			fs := flag.NewFlagSet("new", flag.ContinueOnError)
			RegisterNew(fs)
			if tc.flag != "" {
				_ = fs.Set(tc.flag, "true")
			}
			_ = fs.Parse([]string{tc.projectName})

			code := RunNew(fs)
			if code != errs.ExitCodeSuccess {
				t.Fatalf("RunNew failed with code %v", code)
			}

			projectDir := filepath.Join(dir, tc.projectName)
			for _, file := range []string{"go.mod", "krewire.yaml", filepath.Join("cmd", tc.projectName, "main.go"), "app/config/config.go", "app/modules/home/module.go"} {
				if _, err := os.Stat(filepath.Join(projectDir, file)); err != nil {
					t.Errorf("expected %s to exist: %v", file, err)
				}
			}
		})
	}
}

func TestRunNew_SiteAndBook(t *testing.T) {
	for _, tc := range []struct {
		variant   string
		flag      string
		title     string
		expect    string
		checkFile string
	}{
		{"site default title", "site", "", "my-site", "views/pages/index.kiw"},
		{"site custom title", "site", "My Beautiful Site", "My Beautiful Site", "views/pages/index.kiw"},
		{"book default title", "book", "", "Introduction", "content/docs/01-introduction.md"},
		{"book custom title", "book", "My Great Book", "Introduction", "content/docs/01-introduction.md"},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)

			projectName := "my-" + tc.flag
			if tc.title != "" {
				projectName += "-custom"
			}
			fs := flag.NewFlagSet("new", flag.ContinueOnError)
			RegisterNew(fs)
			_ = fs.Set(tc.flag, "true")
			if tc.title != "" {
				_ = fs.Set("title", tc.title)
			}
			_ = fs.Parse([]string{projectName})

			code := RunNew(fs)
			if code != errs.ExitCodeSuccess {
				t.Fatalf("RunNew with --%s failed: %v", tc.flag, code)
			}

			projectDir := filepath.Join(dir, projectName)
			targetFile := filepath.Join(projectDir, tc.checkFile)
			data, err := os.ReadFile(targetFile)
			if err != nil {
				t.Fatalf("failed to read %s: %v", tc.checkFile, err)
			}
			if !stringContains(string(data), tc.expect) {
				t.Errorf("%s expected to contain %q, got: %s", tc.checkFile, tc.expect, string(data))
			}
		})
	}
}

func TestRunNew_CLIAndGateway(t *testing.T) {
	for _, tc := range []struct {
		variant string
		flag    string
	}{
		{"cli", "cli"},
		{"gateway", "gateway"},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)

			projectName := "my-" + tc.flag
			fs := flag.NewFlagSet("new", flag.ContinueOnError)
			RegisterNew(fs)
			_ = fs.Set(tc.flag, "true")
			_ = fs.Parse([]string{projectName})

			code := RunNew(fs)
			if code != errs.ExitCodeSuccess {
				t.Fatalf("RunNew with --%s failed: %v", tc.flag, code)
			}

			projectDir := filepath.Join(dir, projectName)
			if _, err := os.Stat(filepath.Join(projectDir, "go.mod")); err != nil {
				t.Fatalf("go.mod missing: %v", err)
			}
			if _, err := os.Stat(filepath.Join(projectDir, "cmd", projectName, "main.go")); err != nil {
				t.Fatalf("cmd/%s/main.go missing: %v", projectName, err)
			}
		})
	}
}

func TestRunNew_ComposableCapabilities(t *testing.T) {
	combos := []struct {
		flags []string
		want  []string
	}{
		{
			flags: []string{"--site", "--book"},
			want:  []string{"views/pages/index.kiw", "content/docs/01-introduction.md"},
		},
		{
			flags: []string{"--cli", "--book"},
			want:  []string{"cmd/combo-proj/main.go", "content/docs/01-introduction.md"},
		},
	}
	for _, tc := range combos {
		t.Run(strings.Join(tc.flags, "_"), func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)

			fs := flag.NewFlagSet("new", flag.ContinueOnError)
			RegisterNew(fs)
			args := append(tc.flags, "combo-proj")
			_ = fs.Parse(args)

			if code := RunNew(fs); code != errs.ExitCodeSuccess {
				t.Fatalf("expected ExitCodeSuccess, got %v", code)
			}
			for _, rel := range tc.want {
				if _, err := os.Stat(filepath.Join(dir, "combo-proj", rel)); err != nil {
					t.Errorf("expected %s to exist: %v", rel, err)
				}
			}
		})
	}
}

func TestRunNew_CustomDirAndModule(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	customParent := filepath.Join(dir, "sub", "parent")
	customModule := "github.com/example/custommod"
	projectName := "custom-proj"

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	_ = fs.Set("dir", customParent)
	_ = fs.Set("module", customModule)
	_ = fs.Parse([]string{projectName})

	code := RunNew(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunNew with custom dir and module failed: %v", code)
	}

	targetDir := filepath.Join(customParent, projectName)
	goModPath := filepath.Join(targetDir, "go.mod")
	data, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatalf("go.mod missing at %s: %v", goModPath, err)
	}
	if !stringContains(string(data), "module "+customModule) {
		t.Errorf("go.mod missing module declaration: %s", string(data))
	}
}

func TestRunNew_AbsolutePath(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	absPath := filepath.Join(dir, "abs-proj")

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	_ = fs.Parse([]string{absPath})

	code := RunNew(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunNew with absolute path failed: %v", code)
	}

	if _, err := os.Stat(filepath.Join(absPath, "go.mod")); err != nil {
		t.Fatalf("go.mod missing at absolute path: %v", err)
	}
}

func TestRunNew_DotName(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	_ = fs.Parse([]string{"."})

	code := RunNew(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunNew with '.' failed: %v", code)
	}

	modFile := filepath.Join(dir, "go.mod")
	data, err := os.ReadFile(modFile)
	if err != nil {
		t.Fatalf("go.mod missing: %v", err)
	}
	if !stringContains(string(data), "module ") {
		t.Errorf("expected module directive in go.mod, got %s", string(data))
	}
}

func TestRunNew_Monorepo(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	if err := fs.Parse([]string{"--monorepo", "--apps", "web,api", "my-suite"}); err != nil {
		t.Fatal(err)
	}
	if code := RunNew(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunNew(--monorepo) failed with code %v", code)
	}
	root := filepath.Join(dir, "my-suite")
	if _, err := os.Stat(filepath.Join(root, "go.mod")); !os.IsNotExist(err) {
		t.Error("monorepo root must not contain go.mod")
	}
	for _, rel := range []string{
		"go.work",
		"krewire.yaml",
		"apps/web/go.mod",
		"apps/web/cmd/web/main.go",
		"apps/api/go.mod",
		"apps/api/cmd/api/main.go",
		"packages/shared/go.mod",
		"deploy/docker/docker-compose.yml",
	} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("expected %s to exist: %v", rel, err)
		}
	}
}

func TestRunNew_EmptyNameNoPrompt(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	oldIn, oldOut, oldInteractive := promptIn, promptOut, interactive
	interactive = func() bool { return false }
	t.Cleanup(func() { promptIn, promptOut, interactive = oldIn, oldOut, oldInteractive })

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	_ = fs.Parse([]string{})

	code := RunNew(fs)
	if code != errs.ExitCodeUsage {
		t.Fatalf("expected ExitCodeUsage, got %v", code)
	}
}

func TestRunNew_DirectoryExistsError(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	projectName := "existing-proj"
	targetDir := filepath.Join(dir, projectName)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "existing.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	_ = fs.Parse([]string{projectName})

	code := RunNew(fs)
	if code == errs.ExitCodeSuccess {
		t.Fatalf("expected RunNew to fail when target directory exists and is not empty, got %v", code)
	}
}

func TestRunNew_WorkerServiceInfra(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		flagName string
	}{
		{"worker", "worker"},
		{"service", "service"},
		{"infra", "infra"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)

			projectName := "my-" + tc.kind
			fs := flag.NewFlagSet("new", flag.ContinueOnError)
			RegisterNew(fs)
			_ = fs.Set(tc.flagName, "true")
			_ = fs.Parse([]string{projectName})

			code := RunNew(fs)
			if code != errs.ExitCodeSuccess {
				t.Fatalf("RunNew with --%s failed: %v", tc.flagName, code)
			}

			projectDir := filepath.Join(dir, projectName)
			modFile := filepath.Join(projectDir, "go.mod")
			data, err := os.ReadFile(modFile)
			if err != nil {
				t.Fatalf("go.mod not created: %v", err)
			}
			if !stringContains(string(data), "module ") {
				t.Errorf("go.mod missing module directive, got: %s", string(data))
			}
		})
	}
}

func TestRunInit_WorkerServiceInfra(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		flagName string
	}{
		{"worker", "worker"},
		{"service", "service"},
		{"infra", "infra"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)

			fs := flag.NewFlagSet("init", flag.ContinueOnError)
			RegisterInit(fs)
			_ = fs.Set(tc.flagName, "true")
			_ = fs.Parse(nil)

			code := RunInit(fs)
			if code != errs.ExitCodeSuccess {
				t.Fatalf("RunInit with --%s failed: %v", tc.flagName, code)
			}

			checkPath := filepath.Join(dir, "go.mod")
			checkWant := "module "
			if tc.kind == "infra" {
				checkPath = filepath.Join(dir, "infra", "blueprint.go")
				checkWant = "DesiredResources"
			}
			data, err := os.ReadFile(checkPath)
			if err != nil {
				t.Fatalf("%s not created: %v", checkPath, err)
			}
			if !stringContains(string(data), checkWant) {
				t.Errorf("%s missing %q, got: %s", checkPath, checkWant, string(data))
			}
		})
	}
}

func TestRunNew_TemplateError(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	RegisterNew(fs)
	_ = fs.Set("template", "file:///nonexistent/repo.git")
	_ = fs.Parse([]string{"tpl-proj"})

	code := RunNew(fs)
	if code == errs.ExitCodeSuccess {
		t.Fatalf("expected RunNew with invalid template to fail, got %v", code)
	}
}

func stringContains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || stringIndex(s, sub) >= 0)
}

func stringIndex(s, substr string) int {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}
