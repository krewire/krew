# `version` (`github.com/krewire/krew/version`)

## Purpose & Design Role

`version` is the standalone semantic version and ecosystem compatibility declaration module for `krew`. Separating version metadata into its own leaf module allows external tools, release automation, and compatibility checkers (`krew compat`, `core/release`) to inspect `krew`'s release version and minimum `krewire` foundation requirements without pulling in the entire `core` command tree.

## Architectural Position

- **Layer**: Layer 3 (Metadata Leaf Module within `github.com/krewire/krew`).
- **Module**: `github.com/krewire/krew/version` (`version/go.mod`).
- **Dependencies**: Imports `pkg.krewire.com/go/core/version` (Layer 1 kernel primitive from `krewire/go`).

## Core Concepts & APIs

Defined in `version/version.go`:

- `Version` (`version.Version`): Semantic release version of `krew`, currently `0.2.0` (`version.MustParseVersion("0.2.0")`).
- `EcosystemRequires` (`map[string]version.Version`): Declares the minimum compatible version of each ecosystem dependency (`"krewire": version.MustParseVersion("0.4.3")`, the core version in `krewire/go` that `krew` is built against). `core/version` carries the same values for the CLI; a test keeps the two identical.
- `VersionString() string`: Returns `Version.String()` (e.g., `"0.2.0"`).

## Ecosystem Compatibility Rule

The ecosystem modules (`krewire` core, `krew`, `auth`, `cloud`, `dash`) are versioned independently. A consumer's own version is never compared with its producer's version; the contract is the consumer's `EcosystemRequires` entry, checked against the version the producer declares in its own version file:

| Required version | Accepted actual versions | Example |
| --- | --- | --- |
| pre-1.0.0 (`0.y.z`) | same `0.y` minor and patch `>= z` | `0.4.3` satisfies `0.4.0`; `0.3.9`, `0.5.0` and `1.0.0` do not |
| `>= 1.0.0` (`x.y.z`) | same major `x` and version `>= x.y.z` | `1.4.0` satisfies `1.2.0`; `2.0.0` does not |

Every minor bump of a pre-1.0.0 module is therefore breaking for its dependents, and the release that makes it must raise each dependent's `EcosystemRequires` entry (`krew release --module <name> --bump minor` plans these edits). Until a dependent is updated, both gates reject the pair:

- `krew compat` checks every declared requirement of the modules checked out in the workspace.
- `krew release --qualify` applies the same rule to each Supported boundary of the compatibility matrix. A dependent that is checked out but has no version file, or that depends on a producer without declaring a requirement for it, fails as well. Boundaries without a dependency edge (such as `krewire -> ui` or `krew -> dash`) require both versions to be on the same release line: the same `0.y` before 1.0.0, the same major after it.

Modules that are not checked out (for example private repositories that CI does not clone) are reported as not checked and are never given default versions.

## Realistic Usage Examples

```go
package main

import (
	"fmt"

	krewver "github.com/krewire/krew/version"
)

func main() {
	fmt.Println("krew version:", krewver.VersionString())
	for mod, minVer := range krewver.EcosystemRequires {
		fmt.Printf("requires %s >= %s\n", mod, minVer.String())
	}
}
```

## Verification

Run from `https://github.com/krewire/krew/tree/main/version`:

```bash
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
