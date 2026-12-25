package main

import (
	"os"

	"github.com/krewire/krew/app/modules/cli"
)

func main() {
	app := cli.BuildApp("krew")
	os.Exit(int(cli.RunWithPlugins(app, os.Args[1:])))
}
