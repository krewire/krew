module github.com/krewire/krew/core

go 1.27.3

require (
	github.com/krewire/krewire v0.0.0
	go.krewire.com/ui/styles v0.0.0
	go.krewire.com/ui/ts v0.0.0
)

replace (
	github.com/krewire/krewire => ../../krewire
	go.krewire.com/ui/styles => ../../go/ui/styles
	go.krewire.com/ui/ts => ../../go/ui/ts
)
