package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/krewire/krew/core/config"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/plugin"
	"pkg.krewire.com/go/ui/styles"
	"pkg.krewire.com/go/web/assets"
	"pkg.krewire.com/go/web/server/ssg"
)

// RegisterBundle registers flags for the `krew bundle` command.
func RegisterBundle(fs *flag.FlagSet) {
	fs.String("output", "", "target output directory (default: derived from krewire.yaml or .krewire/build)")
	fs.String("o", "", "alias for --output")
	fs.Bool("minify", false, "enable CSS and JS minification")
	fs.Bool("m", false, "alias for --minify")
}

// RunBundle bundles static CSS and JS assets into krewire.css and krewire.js.
func RunBundle(fs *flag.FlagSet) errs.ExitCode {
	root, err := findRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "krew: "+err.Error())
		return errs.ExitCodeUsage
	}
	cfg, err := config.Load(root)
	if err != nil {
		return fail(err)
	}

	outFlag := firstNonEmpty(flagValue(fs, "output"), flagValue(fs, "o"), cfg.Output, config.DefaultOutput)
	outDir := joinRoot(root, outFlag, config.DefaultOutput)

	minify := flagValue(fs, "minify") == "true" || flagValue(fs, "m") == "true"
	slog.Info("bundling assets into krewire.css and krewire.js", "root", root, "output", outDir, "minify", minify)

	// 1. Detect if this is an SSG or file-based site layout
	if hasSiteLayout(root) {
		site, err := ssg.LoadFromDir(root)
		if err == nil {
			if cfg, cerr := config.Load(root); cerr == nil && cfg != nil && cfg.Styles.Prefix != "" {
				site.WithPrefix(cfg.Styles.Prefix)
			}
			// Run detected plugins (e.g. Tailwind) first
			for _, p := range plugin.Registry {
				if p.Detect(root) {
					if berr := p.Build(root, outDir); berr == nil {
						if ap, ok := p.(plugin.AssetProvider); ok {
							site.DeclareAsset(ap.Assets(root)...)
						}
					}
				}
			}
			site.WithBundle(true)
			site.WithMinify(minify)
			if _, berr := site.Build(outDir); berr != nil {
				return fail(berr)
			}
			// Merge tree-shaken KrewireCSS from both source files (root) and rendered HTML
			// (outDir, which includes expanded UI components like Navbar/Footer/Drawer).
			seen := make(map[string]struct{})
			var allClasses []string
			for _, scanTarget := range []string{root, outDir} {
				if classes, serr := styles.ScanDir(scanTarget); serr == nil {
					for _, c := range classes {
						if _, ok := seen[c]; !ok {
							seen[c] = struct{}{}
							allClasses = append(allClasses, c)
						}
					}
				}
			}
			if compiledCSS := styles.CompileClasses(allClasses, styles.WithPrefix(cfg.Styles.Prefix)); compiledCSS != "" {
				cssPath := filepath.Join(outDir, "assets", "krewire.css")
				existing, _ := os.ReadFile(cssPath)
				merged := compiledCSS + "\n" + string(existing)
				_ = os.WriteFile(cssPath, []byte(merged), 0o644)
				if missing := styles.DetectMissingClasses(allClasses, merged); len(missing) > 0 {
					slog.Warn("unresolved CSS classes detected", "count", len(missing), "classes", strings.Join(missing, ", "))
				}
			}
			_ = optimizeKrewireTS(root, outDir)
			stampBundleAssets(outDir)
			printBundleSuccess(outDir)
			return errs.ExitCodeSuccess
		}
	}

	// 2. Direct asset store bundling (scans public/assets and custom assets)
	store := assets.NewStore()
	publicDir := filepath.Join(root, "public")
	if info, err := os.Stat(publicDir); err == nil && info.IsDir() {
		store.MountDir(publicDir)
	}
	assetsDir := filepath.Join(root, "assets")
	if info, err := os.Stat(assetsDir); err == nil && info.IsDir() {
		store.MountDir(assetsDir)
	}

	names, err := store.Names()
	if err != nil || len(names) == 0 {
		// Also check outDir if assets were previously written there
		if info, err := os.Stat(filepath.Join(outDir, "assets")); err == nil && info.IsDir() {
			store.MountDir(outDir)
			names, _ = store.Names()
		}
	}

	var cssFiles []string
	var jsFiles []string
	for _, n := range names {
		lower := strings.ToLower(n)
		if strings.HasSuffix(lower, "krewire.css") || strings.HasSuffix(lower, "krewire.js") {
			continue // skip self
		}
		if strings.HasSuffix(lower, ".css") {
			cssFiles = append(cssFiles, n)
		} else if strings.HasSuffix(lower, ".js") || isCompilableTSFile(lower) {
			jsFiles = append(jsFiles, n)
		}
	}

	if len(cssFiles) == 0 && len(jsFiles) == 0 {
		fmt.Println("krew bundle: no CSS or JS assets found to bundle")
		return errs.ExitCodeSuccess
	}

	bundler := assets.NewBundler(assets.WithMinify(minify))
	res, err := bundler.Bundle(store, cssFiles, jsFiles)
	if err != nil {
		return fail(err)
	}

	created, err := bundler.WriteToDir(res, outDir)
	if err != nil {
		return fail(err)
	}
	_ = optimizeKrewireCSS(root, outDir)
	_ = optimizeKrewireTS(root, outDir)

	for _, c := range created {
		fullPath := filepath.Join(outDir, filepath.FromSlash(c))
		size := int64(0)
		if fi, err := os.Stat(fullPath); err == nil {
			size = fi.Size()
		}
		fmt.Printf("bundled %s (%d bytes)\n", c, size)
	}

	return errs.ExitCodeSuccess
}

func stampBundleAssets(outDir string) {
	hashOf := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(rel)))
		if err != nil || len(data) == 0 {
			return ""
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])[:8]
	}

	cssHash := hashOf(assets.DefaultCSSBundlePath)
	jsHash := hashOf(assets.DefaultJSBundlePath)
	if cssHash == "" && jsHash == "" {
		return
	}

	_ = filepath.WalkDir(outDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".html") {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		html := string(raw)
		updated := html
		if cssHash != "" {
			updated = strings.ReplaceAll(updated, `href="/assets/krewire.css"`, `href="/assets/krewire.css?v=`+cssHash+`"`)
		}
		if jsHash != "" {
			updated = strings.ReplaceAll(updated, `src="/assets/krewire.js"`, `src="/assets/krewire.js?v=`+jsHash+`"`)
		}
		if updated != html {
			_ = os.WriteFile(path, []byte(updated), 0o644)
		}
		return nil
	})
}

func printBundleSuccess(outDir string) {
	for _, rel := range []string{assets.DefaultCSSBundlePath, assets.DefaultJSBundlePath} {
		p := filepath.Join(outDir, filepath.FromSlash(rel))
		if fi, err := os.Stat(p); err == nil {
			fmt.Printf("bundled %s (%d bytes)\n", rel, fi.Size())
		}
	}
}

func hasSiteLayout(root string) bool {
	for _, sub := range []string{"pages", "layouts", "components", "public"} {
		if fi, err := os.Stat(filepath.Join(root, sub)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}
