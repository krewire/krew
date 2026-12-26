package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnvForAndCoreYAMLFields(t *testing.T) {
	dir := t.TempDir()
	yamlSrc := `name: sample
app_url: https://note.example.com
base_domain: example.com
asset_url: /assets
`
	if err := os.WriteFile(filepath.Join(dir, "krewire.yaml"), []byte(yamlSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("BASE_KEY=from_env\nSHARED=from_base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.production"), []byte("SHARED=from_prod\nPROD_ONLY=yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AppURL != "https://note.example.com" || cfg.BaseDomain != "example.com" || cfg.AssetURL != "/assets" {
		t.Fatalf("unexpected yaml fields: url=%q domain=%q asset=%q", cfg.AppURL, cfg.BaseDomain, cfg.AssetURL)
	}

	t.Setenv("BASE_KEY", "")
	t.Setenv("SHARED", "")
	t.Setenv("PROD_ONLY", "")
	_ = os.Unsetenv("BASE_KEY")
	_ = os.Unsetenv("SHARED")
	_ = os.Unsetenv("PROD_ONLY")

	if err := cfg.LoadDotEnvFor(dir, "production"); err != nil {
		t.Fatalf("LoadDotEnvFor: %v", err)
	}
	if os.Getenv("SHARED") != "from_prod" || os.Getenv("PROD_ONLY") != "yes" || os.Getenv("BASE_KEY") != "from_env" {
		t.Fatalf("unexpected env values: SHARED=%q PROD_ONLY=%q BASE_KEY=%q", os.Getenv("SHARED"), os.Getenv("PROD_ONLY"), os.Getenv("BASE_KEY"))
	}
}
