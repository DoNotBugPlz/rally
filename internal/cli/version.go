package cli

import (
	"fmt"
	"io"
)

// Version is injected at build time via -ldflags -X from the root VERSION file.
var Version = "dev"

func init() {
	command(&Command{Name: "version", Summary: "Print the rally version", Order: 95, Run: runVersion})
}

func runVersion(args []string, out io.Writer) error {
	if err := parse(flags("version", out), args); err != nil {
		return err
	}
	fmt.Fprintf(out, "rally %s\n", Version)
	return nil
}
