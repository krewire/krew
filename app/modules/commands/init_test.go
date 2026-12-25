package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectPolyglotEcosystems(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"package.json", "pyproject.toml", "composer.json", "Cargo.toml", "go.mod"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got := DetectPolyglotEcosystems(dir)
	if len(got) != 5 {
		t.Fatalf("expected 5 detected ecosystems, got %d: %+v", len(got), got)
	}

	langs := make(map[string]bool)
	for _, b := range got {
		langs[b.Language] = true
		if b.Bridge == "" || b.Manifest == "" {
			t.Errorf("incomplete bridge entry: %+v", b)
		}
	}
	for _, want := range []string{"go", "ts", "py", "php", "rs"} {
		if !langs[want] {
			t.Errorf("missing expected language %q in %+v", want, got)
		}
	}
}
