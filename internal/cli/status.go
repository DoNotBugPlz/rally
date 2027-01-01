package cli

import "io"

func init() {
	command(&Command{Name: "status", Summary: "Show presence, ball holders, read cursors, and recent messages", Order: 60, Run: runStatus})
}

func runStatus(args []string, out io.Writer) error {
	fs := flags("status", out)
	as := asFlag(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	cred, err := as()
	if err != nil {
		return err
	}
	return memberCall(out, cred, "GET", "/v1/status", nil)
}
