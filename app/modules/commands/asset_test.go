package commands

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	errs "pkg.krewire.com/go/core/errors"
)

func setupAssetTestProject(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module assettest\n\ngo 1.27\n")
	mustWrite("public/assets/app.css", "body{margin:0;}")
	mustWrite("public/assets/app.js", "console.log('ok');")
	mustWrite("public/icons/logo.svg", "<svg xmlns='http://www.w3.org/2000/svg'></svg>")
	mustWrite("public/images/hero.webp", "RIFFWEBP")
	mustWrite("public/media/demo.mp4", "ftypmp42")
	mustWrite("public/media/clip.mp3", "ID3audio")
	mustWrite("public/fonts/sans.woff2", "wOF2font")
	mustWrite("public/docs/guide.pdf", "%PDF-1.7")
	mustWrite("resources/models/scene.glb", "glTFbin")
	mustWrite("resources/models/scene.gltf", `{"asset":{"version":"2.0"}}`)
	mustWrite("public/wasm/engine.wasm", "\x00asm\x01\x00\x00\x00")
	// Files that must be ignored
	mustWrite("public/.DS_Store", "ignored")
	mustWrite("public/assets/app.ts", "export const x = 1;")
	mustWrite("node_modules/pkg/index.js", "ignored")
	return tmp
}

func runAssetCmd(t *testing.T, args ...string) errs.ExitCode {
	t.Helper()
	fs := flag.NewFlagSet("asset", flag.ContinueOnError)
	RegisterAsset(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return RunAsset(fs)
}

func TestRunAsset_DefaultOutputAndManifest(t *testing.T) {
	tmp := setupAssetTestProject(t)
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}

	if code := runAssetCmd(t); code != errs.ExitCodeSuccess {
		t.Fatalf("expected success, got %v", code)
	}

	outDir := filepath.Join(tmp, ".krewire", "dist", "assets")
	expectedFiles := []string{
		"app.css",
		"app.js",
		"icons/logo.svg",
		"images/hero.webp",
		"media/demo.mp4",
		"media/clip.mp3",
		"fonts/sans.woff2",
		"docs/guide.pdf",
		"models/scene.glb",
		"models/scene.gltf",
		"wasm/engine.wasm",
		"manifest.json",
	}
	for _, rel := range expectedFiles {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("expected output %s: %v", rel, err)
		}
	}
	for _, ignored := range []string{".DS_Store", "app.ts", "pkg/index.js"} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(ignored))); err == nil {
			t.Errorf("expected %s to be excluded from output", ignored)
		}
	}

	raw, err := os.ReadFile(filepath.Join(outDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m AssetManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.TotalFiles != 11 {
		t.Errorf("expected 11 assets in manifest, got %d", m.TotalFiles)
	}
	if m.ByCategory["3d"] == 0 || m.ByCategory["video"] == 0 || m.ByCategory["document"] == 0 || m.ByCategory["svg"] == 0 {
		t.Errorf("missing expected categories in manifest: %+v", m.ByCategory)
	}

	// Verify passes
	if code := runAssetCmd(t, "verify"); code != errs.ExitCodeSuccess {
		t.Fatalf("expected verify success, got %v", code)
	}

	// Tamper with a built asset -> verify must fail
	if err := os.WriteFile(filepath.Join(outDir, "models", "scene.glb"), []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runAssetCmd(t, "verify"); code == errs.ExitCodeSuccess {
		t.Fatalf("expected verify failure after tampering")
	}

	// Clean removes output directory
	if code := runAssetCmd(t, "clean"); code != errs.ExitCodeSuccess {
		t.Fatalf("expected clean success, got %v", code)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Errorf("expected %s to be removed by clean", outDir)
	}
}

func TestRunAsset_HashGroupAndFilter(t *testing.T) {
	tmp := setupAssetTestProject(t)
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}

	if code := runAssetCmd(t, "build", "--type", "3d", "--hash", "--group"); code != errs.ExitCodeSuccess {
		t.Fatalf("expected success, got %v", code)
	}

	outDir := filepath.Join(tmp, ".krewire", "dist", "assets")
	manifest, err := readAssetManifest(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.TotalFiles != 2 {
		t.Fatalf("expected 2 3d assets, got %d", manifest.TotalFiles)
	}
	for _, e := range manifest.Assets {
		if e.Category != "3d" {
			t.Errorf("unexpected category %q", e.Category)
		}
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(e.Output))); err != nil {
			t.Errorf("missing hashed/grouped file %s: %v", e.Output, err)
		}
		if filepath.Dir(filepath.FromSlash(e.Output)) != filepath.Join("3d", "models") {
			t.Errorf("expected output under 3d/models/, got %s", e.Output)
		}
	}
}

func TestRunAsset_ListInfoAndDryRun(t *testing.T) {
	tmp := setupAssetTestProject(t)
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}

	if code := runAssetCmd(t, "build", "--dry-run"); code != errs.ExitCodeSuccess {
		t.Fatalf("dry-run failed: %v", code)
	}
	if _, err := os.Stat(filepath.Join(tmp, ".krewire", "dist", "assets")); !os.IsNotExist(err) {
		t.Errorf("dry-run should not create output directory")
	}

	if code := runAssetCmd(t, "list", "--type", "video"); code != errs.ExitCodeSuccess {
		t.Fatalf("list failed: %v", code)
	}
	if code := runAssetCmd(t, "info", "models/scene.glb"); code != errs.ExitCodeSuccess {
		t.Fatalf("info failed: %v", code)
	}
	if code := runAssetCmd(t, "info", "does/not/exist.png"); code == errs.ExitCodeSuccess {
		t.Fatalf("expected info failure for missing asset")
	}
}

func TestClassifyAssetAndMIME(t *testing.T) {
	cases := []struct {
		file string
		cat  string
		mime string
	}{
		{"a.css", "css", "text/css; charset=utf-8"},
		{"a.js", "js", "text/javascript; charset=utf-8"},
		{"a.svg", "svg", "image/svg+xml"},
		{"a.webp", "image", "image/webp"},
		{"a.mp4", "video", "video/mp4"},
		{"a.mp3", "audio", "audio/mpeg"},
		{"a.pdf", "document", "application/pdf"},
		{"a.glb", "3d", "model/gltf-binary"},
		{"a.gltf", "3d", "model/gltf+json"},
		{"a.usdz", "3d", "model/vnd.usdz+zip"},
		{"a.woff2", "font", "font/woff2"},
		{"a.wasm", "wasm", "application/wasm"},
		{"a.bin", "3d", "application/octet-stream"},
		{"a.custom", "other", "application/octet-stream"},
	}
	for _, tc := range cases {
		if got := classifyAsset(tc.file); got != tc.cat {
			t.Errorf("classifyAsset(%s) = %q, want %q", tc.file, got, tc.cat)
		}
		if got := detectAssetMIME(tc.file); got != tc.mime {
			t.Errorf("detectAssetMIME(%s) = %q, want %q", tc.file, got, tc.mime)
		}
	}
}
