package main

import (
	"os"

	"github.com/vibed-coded/agent-template/internal/cli"
)

func main() {
	app := cli.DefaultApp()
	os.Exit(app.Run(os.Args[1:]))
}
