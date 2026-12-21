module github.com/krewire/krew/core

go 1.27.3

require (
	github.com/krewire/krewire v0.1.0
	pkg.krewire.com/go/ui v0.1.0
)

replace (
	github.com/krewire/krewire => ../../krewire
	pkg.krewire.com/go/ui => ../../go/ui
)
