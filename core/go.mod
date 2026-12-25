module github.com/krewire/krew/core

go 1.27.3

require (
	pkg.krewire.com/go/app v0.1.0
	pkg.krewire.com/go/async v0.1.0
	pkg.krewire.com/go/config v0.1.0
	pkg.krewire.com/go/infra v0.1.0
	pkg.krewire.com/go/mcp v0.1.0
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/ui v0.1.0
)

replace (
	pkg.krewire.com/go/app => ../../go/app
	pkg.krewire.com/go/async => ../../go/async
	pkg.krewire.com/go/config => ../../go/config
	pkg.krewire.com/go/infra => ../../go/infra
	pkg.krewire.com/go/mcp => ../../go/mcp
	pkg.krewire.com/go/security => ../../go/security
	pkg.krewire.com/go/ui => ../../go/ui
)
