package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
)

func init() {
	command(&Command{Name: "send", Summary: "Send a message with body loaded from a file", Order: 30, Run: runSend})
	command(&Command{Name: "read", Summary: "Read your unread messages", Order: 40, Run: runRead})
}

func runSend(args []string, out io.Writer) error {
	fs := flags("send", out)
	as := asFlag(fs)
	typ := fs.String("type", "", "message type: assign, reply, revise, accept, announce, ask, deliver, note (required)")
	to := fs.String("to", "", "recipient name: required for lead (except announce); optional for workers (defaults to lead)")
	file := fs.String("body-file", "", "path to file containing message body (required)")
	keep := fs.Bool("keep-ball", false, "keep the ball instead of passing it")
	if err := parse(fs, args); err != nil {
		return err
	}
	cred, err := as()
	if err != nil {
		return err
	}
	if err := required("type", *typ, "body-file", *file); err != nil {
		return err
	}
	body, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("cannot read body file; message not sent: %w", err)
	}
	err = memberCall(out, cred, "POST", "/v1/send", map[string]any{"type": *typ, "to": *to, "body": string(body), "keep_ball": *keep})
	var stall stallError
	if errors.As(err, &stall) {
		if stall.sent {
			return fmt.Errorf("%w: delivery status unknown; check rally status before retrying", err)
		}
		return fmt.Errorf("%w: message not sent", err)
	}
	return err
}

func runRead(args []string, out io.Writer) error {
	fs := flags("read", out)
	as := asFlag(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	cred, err := as()
	if err != nil {
		return err
	}
	var r struct {
		Text string `json:"text"`
		Upto int64  `json:"upto"`
	}
	if err := (request{Method: "POST", Server: cred.Server, Path: "/v1/read", Cred: cred.Join, Body: map[string]string{}}).call(&r); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, r.Text); err != nil {
		return fmt.Errorf("failed to print messages; read cursor not advanced, retry will return the same batch: %w", err)
	}
	if r.Upto == 0 {
		return nil
	}
	var ok struct{}
	if err := (request{Method: "POST", Server: cred.Server, Path: "/v1/read/confirm", Cred: cred.Join, Body: map[string]int64{"upto": r.Upto}}).call(&ok); err != nil {
		return fmt.Errorf("messages printed, but failed to confirm read cursor (%s); the next read may replay this batch", err)
	}
	return nil
}
