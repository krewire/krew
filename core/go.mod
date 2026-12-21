module github.com/krewire/krew/core

go 1.27.3

require (
	github.com/krewire/krewire v0.1.0
	pkg.krewire.com/go/ui/components v0.1.0
	pkg.krewire.com/go/ui/styles v0.1.0
	pkg.krewire.com/go/ui/ts v0.1.0
)

replace (
	github.com/krewire/krewire => ../../krewire
	pkg.krewire.com/go/ui/components => ../../go/ui/components
	pkg.krewire.com/go/ui/styles => ../../go/ui/styles
	pkg.krewire.com/go/ui/ts => ../../go/ui/ts
)
