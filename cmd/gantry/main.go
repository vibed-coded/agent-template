package main

import (
	"os"

	"github.com/vibed-coded/gantry/internal/cli"
)

func main() {
	app := cli.DefaultApp()
	os.Exit(app.Run(os.Args[1:]))
}
