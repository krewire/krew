package commands

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/krewire/krew/core/config"
	"github.com/krewire/ui/js"
)

// optimizeKrewireJS scans root and outDir and generates a scoped, tree-shaken
// assets/krewire.js runtime while preserving bundled component scripts.
func optimizeKrewireJS(root, outDir string) error {
	prefix := js.DefaultPrefix
	if cfg, err := config.Load(root); err == nil && cfg != nil && cfg.Styles.Prefix != "" {
		prefix = cfg.Styles.Prefix
	}
	compiler := js.NewCompiler(js.WithPrefix(prefix))
	tokensRoot, _ := js.ScanDir(root)
	tokensOut, _ := js.ScanDir(outDir)

	seen := make(map[string]bool)
	for _, t := range tokensRoot {
		seen[t] = true
	}
	for _, t := range tokensOut {
		seen[t] = true
	}
	if st, err := os.Stat(filepath.Join(root, "content")); err == nil && st.IsDir() {
		seen["learning-progress"] = true
		seen["progress-toggle"] = true
		seen["reading-progress"] = true
	}

	merged := make([]string, 0, len(seen))
	for t := range seen {
		merged = append(merged, t)
	}

	runtimeJS := compiler.GenerateJS(merged)
	target := filepath.Join(outDir, "assets", "krewire.js")
	if existingJS, err := os.ReadFile(target); err == nil && len(existingJS) > 0 {
		runtimeJS += "\n/* --- Component & Layout Scripts --- */\n" + string(existingJS)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	slog.Info("krewirejs: tree-shaken runtime generated", "target", target, "prefix", prefix, "used_tokens", len(merged))
	return os.WriteFile(target, []byte(runtimeJS), 0o644)
}
