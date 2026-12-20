package commands

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/krewire/krew/core/config"
	"pkg.krewire.com/go/ui/ts"
)

// compileProjectTS finds project TypeScript browser sources (.ts / .mts)
// under root (public/, assets/, static/, ts/, scripts/) and compiles them
// into executable JavaScript (.js / .mjs) files under outDir.
func compileProjectTS(root, outDir string) ([]string, error) {
	type srcSpec struct {
		dir    string
		outSub string
	}
	candidates := []srcSpec{
		{dir: filepath.Join(root, "public"), outSub: ""},
		{dir: filepath.Join(root, "assets"), outSub: "assets"},
		{dir: filepath.Join(root, "static"), outSub: "static"},
		{dir: filepath.Join(root, "ts"), outSub: "assets"},
		{dir: filepath.Join(root, "scripts"), outSub: "assets"},
	}

	var created []string
	seenOut := make(map[string]bool)

	for _, spec := range candidates {
		info, err := os.Stat(spec.dir)
		if err != nil || !info.IsDir() {
			continue
		}
		var files []string
		_ = filepath.WalkDir(spec.dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == "node_modules" || name == ".krewire" || name == "dist" {
					return filepath.SkipDir
				}
				return nil
			}
			if !isCompilableTSFile(d.Name()) {
				return nil
			}
			files = append(files, path)
			return nil
		})
		sort.Strings(files)

		for _, srcPath := range files {
			raw, readErr := os.ReadFile(srcPath)
			if readErr != nil {
				return created, readErr
			}
			rel, relErr := filepath.Rel(spec.dir, srcPath)
			if relErr != nil {
				continue
			}
			relJS := tsOutputRelPath(rel)
			var dstRel string
			if spec.outSub == "" {
				dstRel = relJS
			} else {
				dstRel = filepath.Join(spec.outSub, relJS)
			}
			dstPath := filepath.Join(outDir, dstRel)
			if seenOut[dstPath] {
				continue
			}
			seenOut[dstPath] = true

			jsOut := ts.Transpile(string(raw))
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return created, err
			}
			if err := os.WriteFile(dstPath, []byte(jsOut), 0o644); err != nil {
				return created, err
			}
			created = append(created, filepath.ToSlash(dstRel))
			slog.Info("krewirets: compiled TypeScript module", "src", filepath.ToSlash(srcPath), "dst", filepath.ToSlash(dstRel))
		}
	}

	return created, nil
}

func isCompilableTSFile(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".d.ts") ||
		strings.HasSuffix(lower, ".test.ts") ||
		strings.HasSuffix(lower, ".spec.ts") ||
		strings.HasSuffix(lower, ".test.mts") ||
		strings.HasSuffix(lower, ".spec.mts") {
		return false
	}
	return strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".mts")
}

func tsOutputRelPath(rel string) string {
	lower := strings.ToLower(rel)
	if strings.HasSuffix(lower, ".mts") {
		return rel[:len(rel)-4] + ".mjs"
	}
	if strings.HasSuffix(lower, ".ts") {
		return rel[:len(rel)-3] + ".js"
	}
	return rel
}

// optimizeKrewireTS scans root and outDir and generates a scoped, tree-shaken
// assets/krewire.js runtime while compiling .ts scripts and preserving bundled scripts.
func optimizeKrewireTS(root, outDir string) error {
	_, _ = compileProjectTS(root, outDir)

	prefix := ts.DefaultPrefix
	if cfg, err := config.Load(root); err == nil && cfg != nil && cfg.Styles.Prefix != "" {
		prefix = cfg.Styles.Prefix
	}
	compiler := ts.NewCompiler(ts.WithPrefix(prefix))
	tokensRoot, _ := ts.ScanDir(root)
	tokensOut, _ := ts.ScanDir(outDir)

	seen := make(map[string]bool)
	for _, t := range tokensRoot {
		seen[t] = true
	}
	for _, t := range tokensOut {
		seen[t] = true
	}
	if st, err := os.Stat(filepath.Join(root, "content")); err == nil && st.IsDir() {
		seen["reader"] = true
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
	slog.Info("krewirets: tree-shaken runtime generated", "target", target, "prefix", prefix, "used_tokens", len(merged))
	return os.WriteFile(target, []byte(runtimeJS), 0o644)
}
