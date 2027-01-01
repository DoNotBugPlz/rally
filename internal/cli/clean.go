package cli

import (
	"io"
	"strconv"
)

func init() {
	command(&Command{Name: "clean", Summary: "Delete all messages or one message in a round (lead only)", Order: 75, Run: runClean})
}

func runClean(args []string, out io.Writer) error {
	fs := flags("clean", out)
	as := asFlag(fs)
	all := fs.Bool("all", false, "delete all messages in this round (mutually exclusive with --letter)")
	letter := fs.String("letter", "", "delete one message by numeric ID, e.g. 3 (mutually exclusive with --all)")
	if err := parse(fs, args); err != nil {
		return err
	}
	cred, err := as()
	if err != nil {
		return err
	}
	if *all == (*letter != "") {
		return usageError{"specify exactly one of --all or --letter <id>"}
	}
	req := map[string]any{"all": *all}
	if *letter != "" {
		id, err := strconv.ParseInt(*letter, 10, 64)
		if err != nil || id <= 0 {
			return usageError{"--letter must be a positive integer message ID: " + *letter}
		}
		req["letter"] = id
	}
	return memberCall(out, cred, "POST", "/v1/clean", req)
}
