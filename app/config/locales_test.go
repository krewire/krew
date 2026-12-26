package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiscoverContentLocales_DirectAndDocsSubdirs(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"en/web", "id/web", "fr/docs", "ui", "go", "ai"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := discoverContentLocales(dir)
	want := []string{"en", "fr", "id"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("discoverContentLocales = %v, want %v", got, want)
	}
}
