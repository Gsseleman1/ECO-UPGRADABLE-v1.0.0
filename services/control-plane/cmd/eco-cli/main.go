package main

import (
	"os"

	"github.com/eco-upgradable/control-plane/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.DefaultEnv()))
}
