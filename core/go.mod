module github.com/krewire/krew/core

go 1.27.3

require (
	pkg.krewire.com/go/app v0.1.0
	pkg.krewire.com/go/ui v0.1.0
)

replace (
	pkg.krewire.com/go/app => ../../go/app
	pkg.krewire.com/go/ui => ../../go/ui
)
