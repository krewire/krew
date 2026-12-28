// Package krew documents Krew, the developer CLI and toolchain of the Krewire
// ecosystem. It contains no code; the executable lives in
// [github.com/krewire/krew/cmd/krew].
//
// Krew scaffolds projects (krew new, krew init), runs the live development
// server (krew dev), compiles hermetic CGO-free binaries and static sites
// (krew build), runs tests, verification and audits (krew test, krew verify,
// krew audit), applies database migrations (krew migrate), plans releases
// (krew release) and serves a local Model Context Protocol server for IDEs
// (krew mcp). The canonical executable is krew; kiw is a compatibility alias.
//
// Krew is built on the pkg.krewire.com/go/... modules from
// https://github.com/krewire/go (for example pkg.krewire.com/go/app) and the
// github.com/krewire/ui/... modules from https://github.com/krewire/ui. Its
// go.mod resolves them through local replace directives, so build it from a
// checkout with krewire/go and krewire/ui next to krew:
//
//	git clone https://github.com/krewire/go.git
//	git clone https://github.com/krewire/ui.git
//	git clone https://github.com/krewire/krew.git
//	cd krew && GOWORK=off CGO_ENABLED=0 go build -o bin/krew ./cmd/krew
//
// Prebuilt binaries are published as GitHub releases of
// https://github.com/krewire/krew and installed with
//
//	curl -fsSL https://krewire.com/scripts/install.sh | sh
//
// Krew is a developer tool, not an AI agent runtime. The Agent assistant is a
// separate product and is not part of this module. Releases up to v0.2.2 were
// cut from an earlier agent-engine codebase and do not describe the current
// CLI; see docs/releases.md in the repository for the release history.
package krew
