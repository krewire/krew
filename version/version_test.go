package version_test

import (
	"testing"

	"github.com/krewire/krew/version"
	corever "pkg.krewire.com/go/core/version"
)

func TestVersion(t *testing.T) {
	if version.VersionString() != "0.2.0" {
		t.Errorf("expected version 0.2.0, got %s", version.VersionString())
	}
}

// TestEcosystemRequires_SatisfiedByCore checks krew's declared requirement on
// the core against the core version krew is built with (the ../go checkout in
// go.work). A core minor bump fails this test until the requirement is raised,
// which is the propagation `krew release` plans.
func TestEcosystemRequires_SatisfiedByCore(t *testing.T) {
	req, ok := version.EcosystemRequires["krewire"]
	if !ok {
		t.Fatal(`EcosystemRequires has no "krewire" entry`)
	}
	if !corever.CurrentVersion.IsCompatible(req) {
		t.Fatalf("krew requires krewire %s, but it is built with krewire %s; raise EcosystemRequires", req, corever.CurrentVersion)
	}
}

// TestCompatibilityRule_PreOneZero documents the pre-1.0.0 rule that
// EcosystemRequires entries are checked with: same minor, patch >= required.
func TestCompatibilityRule_PreOneZero(t *testing.T) {
	v := corever.MustParseVersion
	cases := []struct {
		actual, required string
		want             bool
	}{
		{"0.4.3", "0.4.3", true},
		{"0.4.9", "0.4.3", true},
		{"0.4.2", "0.4.3", false},
		{"0.5.0", "0.4.3", false},
		{"0.4.3", "0.2.0", false},
		{"1.0.0", "0.4.3", false},
		{"1.4.0", "1.2.0", true},
		{"2.0.0", "1.2.0", false},
	}
	for _, c := range cases {
		if got := v(c.actual).IsCompatible(v(c.required)); got != c.want {
			t.Errorf("%s satisfies %s = %v, want %v", c.actual, c.required, got, c.want)
		}
	}
}
