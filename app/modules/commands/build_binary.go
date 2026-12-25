package commands

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/krewire/krew/app/config"
	"pkg.krewire.com/go/core/errors"
)

// buildAppBinary compiles the project binary into .krewire/build/bin/<name>
// using the requested --backend (default: go).
func buildAppBinary(root string, cfg *config.Config, fs *flag.FlagSet) errs.ExitCode {
	name := firstNonEmpty(cfg.Name, moduleName(root), DefaultBinaryName)
	outDir := joinRoot(root, firstNonEmpty(flagValue(fs, "output"), flagValue(fs, "o"), cfg.Output), config.DefaultOutput)
	binDir := filepath.Join(outDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return fail(err)
	}
	binPath := filepath.Join(binDir, name)

	backendRaw := firstNonEmpty(flagValue(fs, "backend"), DefaultBuildBackend)
	backend, err := normalizeBuildBackend(backendRaw)
	if err != nil {
		return fail(fmt.Errorf("build binary: %w", err))
	}

	entry := resolveEntry(root)
	if (backend == "go" || backend == "static" || backend == "debug" || backend == "race" || backend == "gccgo" || backend == "tinygo") &&
		entry == "." && !hasFile(root, "main.go") && !hasGoFiles(root) {
		return fail(fmt.Errorf("build binary: no main package found in root or cmd/"))
	}

	slog.Info("building binary", "backend", backend, "entry", entry, "output", binPath)
	cmd, err := buildBinaryCommand(backend, root, binPath, entry)
	if err != nil {
		return fail(fmt.Errorf("build binary: %w", err))
	}
	if err := cmd.Run(); err != nil {
		return fail(fmt.Errorf("build binary (%s): %w", backend, err))
	}
	fmt.Println("created " + binPath)
	return errs.ExitCodeSuccess
}

// hasGoFiles reports whether dir contains non-test Go source files.
func hasGoFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			return true
		}
	}
	return false
}
