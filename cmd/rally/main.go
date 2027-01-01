// rally is a single binary: `rally serve` runs the HTTP server, and all other
// subcommands act as the CLI client.
package main

import (
	"os"

	"github.com/DoNotBugPlz/rally/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
