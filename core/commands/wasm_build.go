package commands

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/krewire/krew/core/config"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/runtime/wasm/build"
)

// buildWASM compiles the project's WASM entry point (KWF-T4X9P FRK-WASM-002).
func buildWASM(root string, cfg *config.Config, fs *flag.FlagSet) errs.ExitCode {
	entry := firstNonEmpty(cfg.Wasm.Entry, DefaultWASMEntry)
	outDir := joinRoot(root, firstNonEmpty(flagValue(fs, "output"), flagValue(fs, "o"), cfg.Output), config.DefaultOutput)
	name := firstNonEmpty(cfg.Wasm.Name, DefaultWASMName)

	slog.Info("building WASM module", "entry", entry, "output", outDir)
	artifacts, err := build.BuildWASM(build.Config{
		Entry:   entry,
		WorkDir: root,
		OutDir:  outDir,
		Name:    name,
		Gzip:    true,
	})
	if err != nil {
		return fail(err)
	}

	// Mirror artifacts into assets/ subdirectory for web client availability
	assetsDir := filepath.Join(outDir, "assets")
	_ = os.MkdirAll(assetsDir, 0o755)
	for _, p := range []string{artifacts.WASM, artifacts.JS, artifacts.Gzip} {
		if p == "" {
			continue
		}
		if data, err := os.ReadFile(p); err == nil {
			_ = os.WriteFile(filepath.Join(assetsDir, filepath.Base(p)), data, 0o644)
		}
	}

	fp := build.Fingerprint(artifacts.Digest)
	slog.Info("WASM build complete",
		"target", artifacts.Target,
		"compiler", artifacts.Compiler,
		"wasm", filepath.Base(artifacts.WASM),
		"bytes", artifacts.SizeBytes,
		"gzip_bytes", artifacts.GzipSizeBytes,
		"fingerprint", fp,
	)
	fmt.Printf("created %s (%d bytes, gzip %d bytes, fingerprint: %s)\n", artifacts.WASM, artifacts.SizeBytes, artifacts.GzipSizeBytes, fp)
	return errs.ExitCodeSuccess
}
