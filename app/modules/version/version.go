package version

import (
	ver "pkg.krewire.com/go/core/version"
)

var rawVersion = ""

var Version = ver.MustParseVersion("0.3.0")

func VersionString() string {
	if rawVersion != "" {
		return rawVersion
	}
	return Version.String()
}

// EcosystemRequires mirrors EcosystemRequires in github.com/krewire/krew/version
// (version/version.go), which is the file release tooling reads and edits; a
// test keeps the two declarations identical.
var EcosystemRequires = map[string]ver.Version{
	"krewire": ver.MustParseVersion("0.6.0"),
}
