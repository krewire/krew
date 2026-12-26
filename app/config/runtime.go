package config

import (
	"os"
	"strings"
)

// CLIRuntimeConfig holds CLI runtime environment and logging settings for krew.
type CLIRuntimeConfig struct {
	Environment string
	LogLevel    string
}

// DefaultCLIRuntime returns baseline CLI runtime settings.
func DefaultCLIRuntime() CLIRuntimeConfig {
	return CLIRuntimeConfig{
		Environment: "",
		LogLevel:    "error",
	}
}

// LoadCLIRuntime reads CLI runtime settings from environment overrides over defaults.
func LoadCLIRuntime() CLIRuntimeConfig {
	cfg := DefaultCLIRuntime()
	if v := strings.TrimSpace(os.Getenv("APP_ENV")); v != "" {
		cfg.Environment = v
	}
	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		cfg.LogLevel = v
	}
	return cfg
}
