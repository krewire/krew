package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectNativeManifest(t *testing.T) {
	cases := []struct {
		file, content, lang, name, ver string
	}{
		{"go.mod", "module pkg.krewire.com/go/core/errors\n\ngo 1.27.3\n", "go", "pkg.krewire.com/go/core/errors", "v0.1.0"},
		{"package.json", `{"name":"@krewire/core","version":"0.1.0"}`, "npm", "@krewire/core", "0.1.0"},
		{"Cargo.toml", "[package]\nname = \"krewire-core\"\nversion = \"0.1.0\"\n", "rs", "krewire-core", "0.1.0"},
		{"composer.json", `{"name":"krewire/core","version":"0.1.0"}`, "php", "krewire/core", "0.1.0"},
		{"pyproject.toml", "[project]\nname = \"krewire-core\"\nversion = \"0.1.0\"\n", "py", "krewire-core", "0.1.0"},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, tc.file), []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := DetectNativeManifest(dir)
		if err != nil {
			t.Fatalf("%s: unexpected err: %v", tc.file, err)
		}
		if m.Lang != tc.lang || m.Name != tc.name || m.Version != tc.ver {
			t.Errorf("%s: got %+v, want lang=%s name=%s ver=%s", tc.file, m, tc.lang, tc.name, tc.ver)
		}
	}
}

func TestValidatePublishVersion(t *testing.T) {
	if err := validatePublishVersion("v0.0.0"); err == nil {
		t.Error("expected v0.0.0 to be rejected")
	}
	if err := validatePublishVersion("0.0.0"); err == nil {
		t.Error("expected 0.0.0 to be rejected")
	}
	if err := validatePublishVersion("v0.1.0"); err != nil {
		t.Errorf("expected v0.1.0 to pass, got %v", err)
	}
}
