package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileProjectTS(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(root, ".krewire", "build")
	pubDir := filepath.Join(root, "public", "static")
	assetsDir := filepath.Join(root, "assets")
	if err := os.MkdirAll(pubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tsSrc := `interface Opts { title: string; }
export function initWidget(opts: Opts): string {
  return opts.title;
}
`
	if err := os.WriteFile(filepath.Join(pubDir, "widget.ts"), []byte(tsSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pubDir, "types.d.ts"), []byte("declare const X: number;"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "effect.ts"), []byte("const ratio: number = 1;"), 0o644); err != nil {
		t.Fatal(err)
	}

	created, err := compileProjectTS(root, outDir)
	if err != nil {
		t.Fatalf("compileProjectTS failed: %v", err)
	}
	if len(created) != 2 {
		t.Fatalf("expected 2 compiled JS files, got %d: %v", len(created), created)
	}

	widgetJS, err := os.ReadFile(filepath.Join(outDir, "static", "widget.js"))
	if err != nil {
		t.Fatalf("missing compiled static/widget.js: %v", err)
	}
	if strings.Contains(string(widgetJS), "interface Opts") || !strings.Contains(string(widgetJS), "export function initWidget(opts)") {
		t.Fatalf("unexpected compiled widget.js:\n%s", string(widgetJS))
	}

	if _, err := os.Stat(filepath.Join(outDir, "assets", "effect.js")); err != nil {
		t.Fatalf("missing compiled assets/effect.js: %v", err)
	}
}
