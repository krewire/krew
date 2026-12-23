package version

import (
	"pkg.krewire.com/go/core/version"
)

var rawVersion = ""

// Version is the semantic release version of the Krew AI Agent engine.
var Version = version.MustParseVersion("0.2.3")

// EcosystemRequires declares the minimum version of each ecosystem module this one
// was built against. krew builds against the core checked out next to it
// (go.work uses ../go), so "krewire" tracks pkg.krewire.com/go/core/version.CurrentVersion.
//
// Compatibility rule: while a required version is pre-1.0.0 (0.y.z), the actual
// version must have the same minor and a patch >= the required patch; from 1.0.0
// on it must have the same major and be >= the required version. A core minor
// bump therefore needs this entry raised in the same release (`krew release`
// plans that edit); `krew compat` and `krew release --qualify` reject the pair
// until it is.
var EcosystemRequires = map[string]version.Version{
	"krewire": version.MustParseVersion("0.4.3"),
}

// VersionString returns the formatted version identifier.
func VersionString() string {
	if rawVersion != "" {
		return rawVersion
	}
	return Version.String()
}
