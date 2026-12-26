package config

import "testing"

func TestLoadCLIRuntimeDefaultsAndEnv(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("LOG_LEVEL", "")
	def := LoadCLIRuntime()
	if def.LogLevel != "error" || def.Environment != "" {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	t.Setenv("APP_ENV", "production")
	t.Setenv("LOG_LEVEL", "debug")
	got := LoadCLIRuntime()
	if got.Environment != "production" || got.LogLevel != "debug" {
		t.Fatalf("unexpected overrides: %+v", got)
	}
}
