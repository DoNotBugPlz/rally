package cli

import (
	"fmt"
	"io"
	"strings"
)

func init() {
	command(&Command{Name: "open", Summary: "Open a new round as the lead", Order: 10, Run: runOpen})
	command(&Command{Name: "join", Summary: "Join a round as a worker (rejoining with an existing name replaces its previous session)", Order: 20, Run: runJoin})
}

func runOpen(args []string, out io.Writer) error {
	fs := flags("open", out)
	server := fs.String("server", "", "server URL (e.g. http://127.0.0.1:8080); optional if the allowlist has exactly one server")
	name := fs.String("name", "", "lead name (required)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required("name", *name); err != nil {
		return err
	}
	srv := strings.TrimRight(*server, "/")
	if srv == "" {
		var err error
		if srv, err = onlyApprovedServer(); err != nil {
			return err
		}
	}
	key, err := openKey(srv)
	if err != nil {
		return err
	}
	var r struct {
		Round      string `json:"round"`
		Credential string `json:"credential"`
		Text       string `json:"text"`
	}
	if err := (request{Method: "POST", Server: srv, Path: "/v1/rounds", Key: key,
		Body: map[string]string{"name": *name}}).call(&r); err != nil {
		return err
	}
	l := link{Server: srv, Round: r.Round}
	fmt.Fprintln(out, r.Text)
	fmt.Fprintf(out, "Link: %s\nShare this link with the user; workers join with: rally join --link <link> --name <name>\n", l)
	printCredential(out, credential{link: l, Join: r.Credential})
	return nil
}

func runJoin(args []string, out io.Writer) error {
	fs := flags("join", out)
	raw := fs.String("link", "", "round link returned by open (required)")
	name := fs.String("name", "", "your name (required)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required("link", *raw, "name", *name); err != nil {
		return err
	}
	l, err := parseLink(*raw)
	if err != nil {
		return err
	}
	var r struct {
		Credential string `json:"credential"`
		Text       string `json:"text"`
	}
	if err := (request{Method: "POST", Server: l.Server, Path: "/v1/rounds/" + l.Round + "/join",
		Body: map[string]string{"name": *name}}).call(&r); err != nil {
		return err
	}
	fmt.Fprintln(out, r.Text)
	printCredential(out, credential{link: l, Join: r.Credential})
	return nil
}

func printCredential(out io.Writer, c credential) {
	fmt.Fprintf(out, "Credential: %s\nKeep this credential and pass --as %s to subsequent commands.\n", c, c)
}
