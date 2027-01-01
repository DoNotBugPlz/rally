package cli

import "io"

func init() {
	command(&Command{Name: "close", Summary: "Close a round (lead only): clear all balls and wake waiting clients", Order: 80, Run: runClose})
}

func runClose(args []string, out io.Writer) error {
	fs := flags("close", out)
	as := asFlag(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	cred, err := as()
	if err != nil {
		return err
	}
	return memberCall(out, cred, "POST", "/v1/close", nil)
}
