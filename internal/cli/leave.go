package cli

import "io"

func init() {
	command(&Command{Name: "leave", Summary: "Leave a round (workers leave themselves; lead passes --for <worker>)", Order: 70, Run: runLeave})
}

func runLeave(args []string, out io.Writer) error {
	fs := flags("leave", out)
	as := asFlag(fs)
	who := fs.String("for", "", "worker to remove (lead only)")
	if err := parse(fs, args); err != nil {
		return err
	}
	cred, err := as()
	if err != nil {
		return err
	}
	return memberCall(out, cred, "POST", "/v1/leave", map[string]string{"for": *who})
}
