package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

func init() {
	command(&Command{Name: "wait", Summary: "Wait until unread mail arrives, the session ends, or the limit expires", Order: 50, Run: runWait})
}

const waitMargin = 30 * time.Second

// stretchLimit caps a single HTTP long-poll request so foreground harnesses with a 10m cap
// receive a clean return, and --limit reconnects in stretches to detect silent drops.
const stretchLimit = 9 * time.Minute

const waitTries = 3

// heldLong is the minimum healthy wait duration before resetting consecutive transient failures.
const heldLong = time.Minute

type waitReply struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

func runWait(args []string, out io.Writer) error {
	fs := flags("wait", out)
	as := asFlag(fs)
	total := fs.Duration("limit", stretchLimit, "total duration to wait; reconnects and retries transient errors until reached")
	margin := fs.Duration("margin", waitMargin, "extra time past the server wait limit before treating silence as an error")
	retry := fs.Duration("retry", time.Minute, "delay between retries on transient errors when --limit is set (fails after 3 in a row)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *total <= 0 || *margin < 0 || *retry < 0 || *total+*margin < *total {
		return usageError{"--limit must be positive (e.g. 45m), --margin and --retry must be non-negative, and --limit + --margin must not overflow"}
	}
	cred, err := as()
	if err != nil {
		return err
	}
	keepOn := false
	fs.Visit(func(f *flag.Flag) { keepOn = keepOn || f.Name == "limit" })
	if !keepOn {
		r, _, err := waitOnce(cred, stretchLimit, *margin)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, r.Text)
		return nil
	}

	deadline := time.Now().Add(*total)
	stretch := min(*total, stretchLimit)
	inARow, broken := 0, 0
	var last error
	for {
		began := time.Now()
		r, held, err := waitOnce(cred, stretch, *margin)
		if err != nil {
			var p passingError
			if !errors.As(err, &p) {
				if broken > 0 {
					return fmt.Errorf("%w (previously dropped %d time(s); last transient error: %v)", err, broken, last)
				}
				return err
			}
			if held && time.Since(began) > heldLong && time.Now().Before(deadline) {
				inARow = 0
			}
			inARow++
			broken++
			last = err
			if inARow >= waitTries {
				return fmt.Errorf("%w (failed %d times in a row, retry interval %s)", err, inARow, *retry)
			}
			time.Sleep(*retry)
			if stretch = min(time.Until(deadline), stretchLimit); stretch <= 0 {
				stretch = time.Second
			}
			continue
		}
		inARow = 0
		text := r.Text
		if r.Kind == "timeout" {
			if stretch = min(time.Until(deadline), stretchLimit); stretch > 0 {
				continue
			}
			rest := ""
			if i := strings.IndexByte(text, '\n'); i >= 0 {
				rest = text[i:]
			}
			text = fmt.Sprintf("Timed out after %s with no new messages.%s", *total, rest)
		}
		fmt.Fprintln(out, text)
		if broken > 0 {
			fmt.Fprintf(out, "Reconnected after %d transient drop(s). Last error: %v\n", broken, last)
		}
		return nil
	}
}

func waitOnce(cred credential, want, margin time.Duration) (r waitReply, held bool, err error) {
	total := want + margin
	start := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(total, cancel)
	defer timer.Stop()
	resp, err := (request{Method: "GET", Server: cred.Server, Path: "/v1/wait?limit=" + url.QueryEscape(want.String()), Cred: cred.Join}).send(ctx, client)
	if ctx.Err() != nil {
		if err == nil {
			resp.Body.Close()
		}
		return waitReply{}, false, passingError{fmt.Errorf("timed out after %s waiting for server response headers", total)}
	}
	if err != nil {
		return waitReply{}, false, err
	}
	defer resp.Body.Close()

	limit, err := time.ParseDuration(resp.Header.Get("Rally-Wait-Limit"))
	if err != nil {
		return waitReply{}, false, fmt.Errorf("server response missing valid Rally-Wait-Limit header")
	}
	if limit < want && timer.Stop() {
		total = limit + margin
		timer.Reset(total - time.Since(start))
	}

	if err := decodeReply(resp.Body, &r); err != nil {
		if ctx.Err() != nil {
			return waitReply{}, false, passingError{fmt.Errorf("timed out after %s waiting for server response body (server limit %s)", total, limit)}
		}
		return waitReply{}, true, err
	}
	return r, true, nil
}
