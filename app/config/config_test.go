package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadZeroConfig_Conventions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "portal")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load zero-config: %v", err)
	}
	if c.Name != "portal" || c.Project.Name != "portal" || c.Title != "portal" {
		t.Errorf("expected inferred name/title 'portal', got name=%q project=%q title=%q", c.Name, c.Project.Name, c.Title)
	}
	if c.Output != DefaultOutput || c.Build.Output != DefaultOutput {
		t.Errorf("expected default output %q, got %q / %q", DefaultOutput, c.Output, c.Build.Output)
	}
	if c.Base != "/" || c.Build.Base != "/" {
		t.Errorf("expected default base '/', got %q / %q", c.Base, c.Build.Base)
	}
	if c.Styles.Prefix != "" {
		t.Errorf("expected default prefix-free styles prefix '', got %q", c.Styles.Prefix)
	}
	if c.Styles.Tailwind != "auto" {
		t.Errorf("expected default styles tailwind 'auto', got %q", c.Styles.Tailwind)
	}
}

func TestLoadZeroConfig_FromGoMod(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/acme/billing-api\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Name != "billing-api" {
		t.Errorf("Name = %q, want billing-api", c.Name)
	}
}

func TestLoadZeroConfig_HybridDocsAndI18n(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"pages", "content/en/docs", "content/id/docs"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Book.Mount != "/docs" {
		t.Errorf("Book.Mount = %q, want /docs", c.Book.Mount)
	}
	if c.Book.TOC == nil || !*c.Book.TOC {
		t.Errorf("Book.TOC = %v, want true", c.Book.TOC)
	}
	if c.I18n == nil || c.I18n.DefaultLocale != "en" || len(c.I18n.Locales) != 2 {
		t.Errorf("unexpected I18n: %+v", c.I18n)
	}
	if c.Input != "content/en/docs" {
		t.Errorf("Input = %q, want content/en/docs", c.Input)
	}
}

func TestLoadBookModeDocs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "krewire.yaml"), []byte("title: Ref\nbook:\n  mode: docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Book.Mode != "docs" {
		t.Fatalf("Book.Mode = %q, want docs", c.Book.Mode)
	}
}

func TestValidateRejectsTraversal(t *testing.T) {
	c := Config{Runtime: RuntimeConfig{EnvFile: "../outside"}}
	if err := c.Validate(); err == nil {
		t.Error("expected error for traversal envFile")
	}
}
