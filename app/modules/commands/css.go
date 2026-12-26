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

	"github.com/krewire/krew/app/config"
	"github.com/krewire/ui/css"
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
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	slog.Info("krewirecss: tree-shaken stylesheet generated", "target", target, "used_classes", len(merged))
	return os.WriteFile(target, []byte(css), 0o644)
}

var (
	reAssetAttrURL = regexp.MustCompile(`((?:href|src)=["'])(/[^"'?#\s>]+\.(?:css|js|mjs|svg|png|ico|jpe?g|webp|gif|woff2?|ttf|eot|webmanifest))(\?[^"'\s>]*)?(["'])`)
	reVersionParam = regexp.MustCompile(`(^|&)v=[^&]*`)
)

// applyAssetContentHashes stamps an 8-char SHA-256 content hash (?v=<hash>) onto
// every local root-relative static asset URL referenced in HTML files under outDir,
// eliminating manual cache-busting query bumps across CSS, JS, images, and icons.
// extraRoots are searched as fallbacks when assets live outside outDir (for example,
// hybrid book builds whose static assets are emitted into prod/ or public/).
func applyAssetContentHashes(outDir string, extraRoots ...string) {
	roots := make([]string, 0, 1+len(extraRoots))
	if outDir != "" {
		roots = append(roots, outDir)
	}
	for _, r := range extraRoots {
		if r != "" && r != outDir {
			roots = append(roots, r)
		}
	}
	if len(roots) == 0 {
		return
	}

	hashCache := make(map[string]string)
	shortHash := func(urlPath string) string {
		if h, ok := hashCache[urlPath]; ok {
			return h
		}
		rel := filepath.FromSlash(strings.TrimPrefix(urlPath, "/"))
		for _, root := range roots {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err == nil && len(data) > 0 {
				sum := sha256.Sum256(data)
				h := hex.EncodeToString(sum[:])[:8]
				hashCache[urlPath] = h
				return h
			}
		}
		hashCache[urlPath] = ""
		return ""
	}

	_ = filepath.WalkDir(outDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".html") {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		updated := reAssetAttrURL.ReplaceAllStringFunc(string(raw), func(match string) string {
			m := reAssetAttrURL.FindStringSubmatch(match)
			if len(m) != 5 {
				return match
			}
			prefix, urlPath, query, quote := m[1], m[2], m[3], m[4]
			h := shortHash(urlPath)
			if h == "" {
				return match
			}
			// Drop any existing v= param while preserving unrelated query parameters.
			var kept []string
			if strings.HasPrefix(query, "?") {
				for _, part := range strings.Split(query[1:], "&") {
					if part == "" || reVersionParam.MatchString(part) {
						continue
					}
					kept = append(kept, part)
				}
			}
			kept = append(kept, "v="+h)
			return prefix + urlPath + "?" + strings.Join(kept, "&") + quote
		})
		if updated != string(raw) {
			_ = os.WriteFile(path, []byte(updated), 0o644)
		}
		return nil
	})
}
