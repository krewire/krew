// Command krew is the Krewire developer CLI and toolchain: project
// scaffolding, live development server, builds, tests and audits, database
// migrations, release planning and a local Model Context Protocol server.
// kiw is a compatibility alias for the same binary.
//
// Build it from a checkout with github.com/krewire/go and
// github.com/krewire/ui next to krew (see the repository README):
//
//	GOWORK=off CGO_ENABLED=0 go build -o bin/krew ./cmd/krew
package main

import (
	"context"
	"os"

	"github.com/krewire/krew/app/providers"
)

func main() {
	rt := providers.NewKrew("krew", os.Args[1:])
	os.Exit(int(rt.Run(context.Background())))
}
