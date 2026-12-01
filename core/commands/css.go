package commands

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/krewire/krew/core/config"
	"github.com/krewire/krewire/book"
	"github.com/krewire/ui/styles"
)

// optimizeKrewireCSS scans root and outDir and generates an optimized, tree-shaken
// assets/krewire.css containing only used utility and semantic classes.
func optimizeKrewireCSS(root, outDir string) error {
	prefix := styles.DefaultPrefix
	if cfg, err := config.Load(root); err == nil && cfg != nil && cfg.Styles.Prefix != "" {
		prefix = cfg.Styles.Prefix
	}
	compiler := styles.NewCompiler(styles.WithAllSemantic(true), styles.WithPrefix(prefix))
	classesRoot, _ := styles.ScanDir(root)
	classesOut, _ := styles.ScanDir(outDir)

	seen := make(map[string]bool)
	for _, c := range classesRoot {
		seen[c] = true
	}
	for _, c := range classesOut {
		seen[c] = true
	}

	merged := make([]string, 0, len(seen))
	for c := range seen {
		merged = append(merged, c)
	}

	css := compiler.GenerateCSS(merged)
	target := filepath.Join(outDir, "assets", "krewire.css")
	if existingCSS, err := os.ReadFile(target); err == nil && len(existingCSS) > 0 {
		css += "\n/* --- Component & Layout Styles --- */\n" + string(existingCSS)
	}
	if cfg, err := config.Load(root); err == nil && cfg != nil && (cfg.Book.Mount != "" || cfg.Input != "") {
		css += "\n/* --- Book / Documentation Reader Styles --- */\n" + book.BookCSS()
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	slog.Info("krewirecss: tree-shaken stylesheet generated", "target", target, "used_classes", len(merged))
	return os.WriteFile(target, []byte(css), 0o644)
}
