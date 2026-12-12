// Command pa is the Plot Armor binary.
package main

import (
	"os"

	"github.com/pratikgh0se/lossless-handoff/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
