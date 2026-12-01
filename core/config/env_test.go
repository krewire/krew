package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/krewire/krewire/env"
)

func TestZeroConfigResolvesEnvAndDebugDefaults(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	envVal, err := c.ResolveEnv("")
	if err != nil || envVal != env.DefaultEnv {
		t.Errorf("ResolveEnv = (%q, %v), want (%q, nil)", envVal, err, env.DefaultEnv)
	}
	if c.ResolveDebug("", false) {
		t.Error("ResolveDebug = true, want default false")
	}
}

func TestResolveEnv_Precedence(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	t.Setenv("KIW_ENV", "production")
	if envVal, _ := c.ResolveEnv(""); envVal != env.EnvProduction {
		t.Errorf("KIW_ENV should resolve production, got %q", envVal)
	}
	if envVal, _ := c.ResolveEnv("local"); envVal != env.EnvLocal {
		t.Errorf("flag should beat KIW_ENV, got %q", envVal)
	}

	t.Setenv("KIW_ENV", "")
	if envVal, _ := c.ResolveEnv(""); envVal != env.DefaultEnv {
		t.Errorf("default env should win when no overrides, got %q", envVal)
	}
}

func TestResolveDebug_Precedence(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if c.ResolveDebug("", false) {
		t.Error("default should resolve false")
	}

	t.Setenv("KIW_DEBUG", "1")
	if !c.ResolveDebug("", false) {
		t.Error("KIW_DEBUG=1 should resolve true")
	}
	if c.ResolveDebug("false", true) {
		t.Error("explicit --debug=false should beat KIW_DEBUG")
	}
}

func TestLoadDotEnv_CustomFileAndNamespace(t *testing.T) {
	dir := t.TempDir()
	envContent := "PORT=9090\nAPP_NAME=test-app\n"
	if err := os.WriteFile(filepath.Join(dir, ".env.custom"), []byte(envContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{
		Runtime: RuntimeConfig{
			Namespace: "krewire",
			EnvFile:   ".env.custom",
		},
	}
	if err := cfg.LoadDotEnv(dir); err != nil {
		t.Fatalf("LoadDotEnv: %v", err)
	}
	if got := os.Getenv("PORT"); got != "9090" {
		t.Errorf("PORT = %q, want 9090", got)
	}
}
