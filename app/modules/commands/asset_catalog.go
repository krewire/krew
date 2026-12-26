package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// defaultAssetOutput is the default destination directory for `krew asset`.
	defaultAssetOutput = ".krewire/dist/assets"
	// assetManifestFile is the manifest filename written inside the output directory.
	assetManifestFile = "manifest.json"
)

// AssetEntry describes a single discovered or built asset file.
type AssetEntry struct {
	Path     string `json:"path"`
	Output   string `json:"output,omitempty"`
	Source   string `json:"source"`
	Category string `json:"category"`
	MIME     string `json:"mime"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

// AssetManifest records the complete set of assets produced by `krew asset build`.
type AssetManifest struct {
	Version    int              `json:"version"`
	OutputDir  string           `json:"output_dir"`
	Hashed     bool             `json:"hashed,omitempty"`
	Grouped    bool             `json:"grouped,omitempty"`
	TotalFiles int              `json:"total_files"`
	TotalBytes int64            `json:"total_bytes"`
	ByCategory map[string]int64 `json:"by_category"`
	Assets     []AssetEntry     `json:"assets"`
}

// AssetVerifyIssue reports a single discrepancy between manifest.json and files on disk.
type AssetVerifyIssue struct {
	Output  string `json:"output"`
	Issue   string `json:"issue"`
	Details string `json:"details"`
}

var assetExtCategories = map[string]string{
	// Stylesheets
	".css": "css",
	// Scripts & source maps
	".js":  "js",
	".mjs": "js",
	".cjs": "js",
	".map": "js",
	// Vector graphics
	".svg": "svg",
	// Raster images
	".png":  "image",
	".jpg":  "image",
	".jpeg": "image",
	".webp": "image",
	".avif": "image",
	".gif":  "image",
	".ico":  "image",
	".bmp":  "image",
	".tif":  "image",
	".tiff": "image",
	".heic": "image",
	".heif": "image",
	".jxl":  "image",
	// Video
	".mp4":  "video",
	".webm": "video",
	".mov":  "video",
	".ogv":  "video",
	".m4v":  "video",
	".mkv":  "video",
	".avi":  "video",
	// Audio
	".mp3":  "audio",
	".wav":  "audio",
	".ogg":  "audio",
	".oga":  "audio",
	".flac": "audio",
	".aac":  "audio",
	".m4a":  "audio",
	".opus": "audio",
	// 3D models, textures, and scenes
	".glb":   "3d",
	".gltf":  "3d",
	".obj":   "3d",
	".fbx":   "3d",
	".stl":   "3d",
	".usdz":  "3d",
	".usd":   "3d",
	".dae":   "3d",
	".3ds":   "3d",
	".ply":   "3d",
	".blend": "3d",
	".hdr":   "3d",
	".exr":   "3d",
	".bin":   "3d",
	".ktx2":  "3d",
	".basis": "3d",
	// Fonts
	".woff":  "font",
	".woff2": "font",
	".ttf":   "font",
	".otf":   "font",
	".eot":   "font",
	// Documents
	".pdf":  "document",
	".txt":  "document",
	".md":   "document",
	".csv":  "document",
	".doc":  "document",
	".docx": "document",
	".xls":  "document",
	".xlsx": "document",
	".ppt":  "document",
	".pptx": "document",
	".odt":  "document",
	".ods":  "document",
	".odp":  "document",
	".epub": "document",
	// Structured data
	".json":        "data",
	".xml":         "data",
	".yaml":        "data",
	".yml":         "data",
	".toml":        "data",
	".webmanifest": "data",
	".geojson":     "data",
	// WebAssembly
	".wasm": "wasm",
}

var assetCustomMIME = map[string]string{
	".svg":         "image/svg+xml",
	".webp":        "image/webp",
	".avif":        "image/avif",
	".jxl":         "image/jxl",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".eot":         "application/vnd.ms-fontobject",
	".glb":         "model/gltf-binary",
	".gltf":        "model/gltf+json",
	".usdz":        "model/vnd.usdz+zip",
	".usd":         "model/vnd.usd",
	".obj":         "model/obj",
	".stl":         "model/stl",
	".dae":         "model/vnd.collada+xml",
	".fbx":         "application/octet-stream",
	".hdr":         "image/vnd.radiance",
	".exr":         "image/aces",
	".ktx2":        "image/ktx2",
	".mp4":         "video/mp4",
	".webm":        "video/webm",
	".mov":         "video/quicktime",
	".ogv":         "video/ogg",
	".m4v":         "video/x-m4v",
	".mp3":         "audio/mpeg",
	".wav":         "audio/wav",
	".oga":         "audio/ogg",
	".ogg":         "audio/ogg",
	".flac":        "audio/flac",
	".opus":        "audio/opus",
	".pdf":         "application/pdf",
	".wasm":        "application/wasm",
	".webmanifest": "application/manifest+json",
	".geojson":     "application/geo+json",
}

var assetIgnoredDirs = map[string]bool{
	".git":         true,
	".krewire":     true,
	"node_modules": true,
	"vendor":       true,
}

var defaultAssetSourceDirs = []string{"resources", "public", "assets"}

// classifyAsset returns the normalized category name for a filename or path.
func classifyAsset(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if cat, ok := assetExtCategories[ext]; ok {
		return cat
	}
	return "other"
}

// detectAssetMIME returns the MIME type for an asset path.
func detectAssetMIME(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if m, ok := assetCustomMIME[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

// normalizeAssetCategory validates and normalizes a user-supplied category filter.
func normalizeAssetCategory(raw string) (string, error) {
	cat := strings.ToLower(strings.TrimSpace(raw))
	switch cat {
	case "":
		return "", nil
	case "css", "js", "svg", "image", "video", "audio", "3d", "font", "document", "data", "wasm", "other":
		return cat, nil
	case "images", "img":
		return "image", nil
	case "videos":
		return "video", nil
	case "fonts":
		return "font", nil
	case "docs", "doc", "documents", "pdf":
		return "document", nil
	case "model", "models":
		return "3d", nil
	case "script", "scripts", "javascript":
		return "js", nil
	case "style", "styles", "stylesheet":
		return "css", nil
	default:
		return "", fmt.Errorf("unknown asset category %q (valid: css, js, svg, image, video, audio, 3d, font, document, data, wasm, other)", raw)
	}
}

func resolveAssetSources(root, raw string) []string {
	var dirs []string
	seen := make(map[string]bool)
	addDir := func(d string) {
		abs := joinRoot(root, d, d)
		if abs == "" {
			return
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			return
		}
		if !seen[abs] {
			seen[abs] = true
			dirs = append(dirs, abs)
		}
	}
	if strings.TrimSpace(raw) != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				addDir(trimmed)
			}
		}
		return dirs
	}
	for _, d := range defaultAssetSourceDirs {
		addDir(d)
	}
	return dirs
}

func isWithinRoot(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func hashFileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// scanAssets walks source directories and returns classified, sorted AssetEntry records.
func scanAssets(root string, sources []string, outDir, categoryFilter string) ([]AssetEntry, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return nil, err
	}

	var entries []AssetEntry
	seenPath := make(map[string]bool)

	for _, src := range sources {
		absSrc, err := filepath.Abs(src)
		if err != nil {
			continue
		}
		srcRel, err := filepath.Rel(absRoot, absSrc)
		if err != nil || strings.HasPrefix(srcRel, "..") {
			srcRel = filepath.Base(absSrc)
		}
		srcRel = filepath.ToSlash(srcRel)

		err = filepath.WalkDir(absSrc, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if p != absSrc && (strings.HasPrefix(name, ".") || assetIgnoredDirs[name]) {
					return filepath.SkipDir
				}
				if p == absOut {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				resolved, rerr := filepath.EvalSymlinks(p)
				if rerr != nil || !isWithinRoot(absRoot, resolved) {
					return nil
				}
			}

			relToSrc, err := filepath.Rel(absSrc, p)
			if err != nil {
				return nil
			}
			relToSrc = filepath.ToSlash(relToSrc)

			// Avoid duplicating `assets/` prefix when source is `public/` and file lives under `public/assets/`.
			logicalPath := relToSrc
			if filepath.Base(absSrc) == "public" && strings.HasPrefix(relToSrc, "assets/") {
				logicalPath = strings.TrimPrefix(relToSrc, "assets/")
			}

			// Skip TypeScript source files handled by `krew bundle` unless explicitly placed as other?
			// Keep every recognized asset (plus unknown non-dot files as "other") except .go and .kiw templates.
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".go" || ext == ".kiw" || ext == ".ts" || ext == ".tsx" {
				return nil
			}

			cat := classifyAsset(p)
			if categoryFilter != "" && cat != categoryFilter {
				return nil
			}

			if seenPath[logicalPath] {
				return nil
			}
			seenPath[logicalPath] = true

			sum, size, err := hashFileSHA256(p)
			if err != nil {
				return err
			}
			entries = append(entries, AssetEntry{
				Path:     logicalPath,
				Source:   filepath.ToSlash(filepath.Join(srcRel, relToSrc)),
				Category: cat,
				MIME:     detectAssetMIME(p),
				Size:     size,
				SHA256:   sum,
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Path < entries[j].Path
	})
	return entries, nil
}

func computeAssetOutputPath(entry AssetEntry, hashNames, groupByCategory bool) string {
	rel := entry.Path
	if groupByCategory {
		base := filepath.Base(rel)
		rel = entry.Category + "/" + base
		if dir := filepath.ToSlash(filepath.Dir(entry.Path)); dir != "." && dir != entry.Category {
			rel = entry.Category + "/" + dir + "/" + base
		}
	}
	if hashNames {
		ext := filepath.Ext(rel)
		stem := strings.TrimSuffix(rel, ext)
		short := entry.SHA256
		if len(short) > 8 {
			short = short[:8]
		}
		rel = stem + "." + short + ext
	}
	return filepath.ToSlash(filepath.Clean(rel))
}

func copyAssetFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func buildAssetManifest(outRel string, entries []AssetEntry, hashed, grouped bool) AssetManifest {
	byCat := make(map[string]int64)
	var totalBytes int64
	for _, e := range entries {
		byCat[e.Category] += e.Size
		totalBytes += e.Size
	}
	return AssetManifest{
		Version:    1,
		OutputDir:  filepath.ToSlash(outRel),
		Hashed:     hashed,
		Grouped:    grouped,
		TotalFiles: len(entries),
		TotalBytes: totalBytes,
		ByCategory: byCat,
		Assets:     entries,
	}
}

func writeAssetManifest(outDir string, m AssetManifest) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, assetManifestFile), append(data, '\n'), 0o644)
}

func readAssetManifest(outDir string) (AssetManifest, error) {
	var m AssetManifest
	data, err := os.ReadFile(filepath.Join(outDir, assetManifestFile))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("parse %s: %w", assetManifestFile, err)
	}
	return m, nil
}

func verifyAssetOutput(outDir string, m AssetManifest) []AssetVerifyIssue {
	var issues []AssetVerifyIssue
	for _, e := range m.Assets {
		target := filepath.Join(outDir, filepath.FromSlash(e.Output))
		if !isWithinRoot(outDir, target) {
			issues = append(issues, AssetVerifyIssue{Output: e.Output, Issue: "invalid_path", Details: "escapes output directory"})
			continue
		}
		sum, size, err := hashFileSHA256(target)
		if err != nil {
			issues = append(issues, AssetVerifyIssue{Output: e.Output, Issue: "missing", Details: err.Error()})
			continue
		}
		if size != e.Size {
			issues = append(issues, AssetVerifyIssue{Output: e.Output, Issue: "size_mismatch", Details: fmt.Sprintf("expected %d bytes, got %d", e.Size, size)})
			continue
		}
		if sum != e.SHA256 {
			issues = append(issues, AssetVerifyIssue{Output: e.Output, Issue: "hash_mismatch", Details: fmt.Sprintf("expected %s, got %s", e.SHA256[:12], sum[:12])})
		}
	}
	return issues
}

func formatAssetBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
