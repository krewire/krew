module github.com/krewire/krew/core

go 1.27.3

require (
	github.com/krewire/krewire v0.1.0
	go.krewire.com/ui/components v0.1.0
	go.krewire.com/ui/styles v0.1.0
	go.krewire.com/ui/ts v0.1.0
)

replace (
	github.com/krewire/krewire => ../../krewire
	go.krewire.com/ui/components => ../../go/ui/components
	go.krewire.com/ui/styles => ../../go/ui/styles
	go.krewire.com/ui/ts => ../../go/ui/ts
)
