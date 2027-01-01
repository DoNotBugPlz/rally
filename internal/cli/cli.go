// Package cli implements the rally command-line client.
// Each subcommand registers itself in init() via command().
// Commands are designed to run as plain invocations starting with `rally`,
// without shell variables, command substitution, or redirections.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Command defines a CLI subcommand.
type Command struct {
	Name    string
	Summary string
	Order   int
	Run     func(args []string, out io.Writer) error
}

var commands = map[string]*Command{}

func command(c *Command) {
	if _, dup := commands[c.Name]; dup {
		panic("duplicate command: " + c.Name)
	}
	commands[c.Name] = c
}

// usageError marks invalid CLI arguments (exit code 2).
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// Main executes a rally command and returns an exit code:
// 0 success, 1 rejected or runtime error, 2 invalid usage.
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, usage())
		return 0
	}
	c, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "rally: unknown command %q\n\n%s", args[0], usage())
		return 2
	}
	err := c.Run(args[1:], stdout)
	var ue usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "rally %s: %s\nRun `rally %s -h` for usage.\n", c.Name, ue.msg, c.Name)
		return 2
	default:
		fmt.Fprintf(stderr, "rally %s: %s\n", c.Name, err)
		return 1
	}
}

func usage() string {
	var cs []*Command
	for _, c := range commands {
		cs = append(cs, c)
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].Order < cs[j].Order })
	var b strings.Builder
	b.WriteString("rally: coordinate a lead and workers across AI coding agents.\n\nUsage: rally <command> [flags]\n\n")
	for _, c := range cs {
		fmt.Fprintf(&b, "  %-8s %s\n", c.Name, c.Summary)
	}
	b.WriteString("\nRun `rally <command> -h` for flags.\n")
	return b.String()
}

func flags(name string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("rally "+name, flag.ContinueOnError)
	fs.SetOutput(out)
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageError{err.Error()}
	}
	if fs.NArg() > 0 {
		return usageError{"unexpected arguments: " + strings.Join(fs.Args(), " ")}
	}
	return nil
}

func required(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			return usageError{"missing --" + pairs[i]}
		}
	}
	return nil
}
