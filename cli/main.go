package main

import (
	"os"

	"github.com/krewire/krew/core/cli"
)

func main() {
	app := cli.BuildApp("krew")
	os.Exit(int(cli.RunWithPlugins(app, os.Args[1:])))
}
