package version

import (
	"os"
	"regexp"
	"testing"
)

// TestMatchesVersionModule keeps this package's declarations identical to
// version/version.go, the file that release tooling reads and edits.
func TestMatchesVersionModule(t *testing.T) {
	data, err := os.ReadFile("../../version/version.go")
	if err != nil {
		t.Skipf("version module not found next to core: %v", err)
	}
	src := string(data)

	m := regexp.MustCompile(`var\s+Version\s*=\s*(?:version\.)?MustParseVersion\("([^"]+)"\)`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("no Version declaration in version/version.go")
	}
	if m[1] != Version.String() {
		t.Errorf("core/version Version = %s, version/version.go = %s", Version, m[1])
	}

	declared := map[string]string{}
	for _, r := range regexp.MustCompile(`"([a-zA-Z0-9_-]+)"\s*:\s*(?:version\.)?MustParseVersion\("([^"]+)"\)`).FindAllStringSubmatch(src, -1) {
		declared[r[1]] = r[2]
	}
	if len(declared) != len(EcosystemRequires) {
		t.Errorf("EcosystemRequires differ: core/version %v, version/version.go %v", EcosystemRequires, declared)
	}
	for mod, req := range EcosystemRequires {
		if declared[mod] != req.String() {
			t.Errorf("EcosystemRequires[%q]: core/version %s, version/version.go %q", mod, req, declared[mod])
		}
	}
}
