package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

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

var (
	reCSSVersionQuery = regexp.MustCompile(`(/assets/krewire\.css)(?:\?v=[^"'\s>]*)?`)
	reJSVersionQuery  = regexp.MustCompile(`(/assets/krewire\.js)(?:\?v=[^"'\s>]*)?`)
)

// applyAssetContentHashes replaces ?v=<version> on krewire.css and krewire.js
// links across all HTML files in outDir with an 8-char SHA-256 content hash so
// browsers and CDNs bust cache automatically without manual version bumps.
func applyAssetContentHashes(outDir string) {
	shortHash := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(rel)))
		if err != nil || len(data) == 0 {
			return ""
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])[:8]
	}
	cssHash := shortHash("assets/krewire.css")
	jsHash := shortHash("assets/krewire.js")
	if cssHash == "" && jsHash == "" {
		return
	}

	_ = filepath.WalkDir(outDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".html") {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		updated := string(raw)
		if cssHash != "" {
			updated = reCSSVersionQuery.ReplaceAllString(updated, "$1?v="+cssHash)
		}
		if jsHash != "" {
			updated = reJSVersionQuery.ReplaceAllString(updated, "$1?v="+jsHash)
		}
		if updated != string(raw) {
			_ = os.WriteFile(path, []byte(updated), 0o644)
		}
		return nil
	})
}
