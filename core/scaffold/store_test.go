package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/krewire/krewire/templates"
)

func TestNewStoreRendersCoreStarter(t *testing.T) {
	dir := t.TempDir()
	created, err := NewStore(Options{Name: "my-shop", Dir: dir, Module: "example.com/my-shop"})
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(dir, "my-shop")
	want := t.TempDir()
	files, err := templates.New(templates.Store, want, templates.Data{Name: "my-shop", Module: "example.com/my-shop"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(created, files) {
		t.Errorf("created = %v, want %v", created, files)
	}
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(project, f))
		if err != nil {
			t.Fatal(err)
		}
		expected, err := os.ReadFile(filepath.Join(want, f))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(expected) {
			t.Errorf("%s differs from the core starter", f)
		}
	}
	if _, err := os.Stat(filepath.Join(project, ".git")); err != nil {
		t.Errorf("git repository: %v", err)
	}
	assertFileContains(t, filepath.Join(project, goModFile), "module example.com/my-shop\n")
	assertFileContains(t, filepath.Join(project, mainGo), `"example.com/my-shop/internal/server"`)
}

func TestNewStoreDefaultsModuleToName(t *testing.T) {
	target := filepath.Join(t.TempDir(), "nested", "shop")
	if _, err := NewStore(Options{Name: target}); err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(target, goModFile), "module shop\n")
}

func TestNewStoreRejectsWithoutWriting(t *testing.T) {
	for _, tc := range []struct {
		name, module string
		want         error
	}{
		{"", "", nil},
		{"My_Shop", "", ErrInvalidStoreName},
		{"1shop", "", ErrInvalidStoreName},
		{"shop.id", "", ErrInvalidStoreName},
		{"shop", "bad module", nil},
	} {
		dir := t.TempDir()
		_, err := NewStore(Options{Name: tc.name, Dir: dir, Module: tc.module})
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Errorf("%q: err = %v, want %v", tc.name, err, tc.want)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%q: left %v behind", tc.name, entries)
		}
	}
}

func TestNewStoreRefusesNonEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "shop", "note.txt")
	if err := writeFile(note, []byte("keep")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(Options{Name: "shop", Dir: dir}); !errors.Is(err, ErrProjectExists) {
		t.Fatalf("err = %v, want ErrProjectExists", err)
	}
	assertFileContains(t, note, "keep")
}
