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
