package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// All HTTP calls go through this file.
// POST /v1/rounds sends Authorization: Bearer <key>.
// All other endpoints send Rally-Credential: <credential>.

const credentialHeader = "Rally-Credential"

type request struct {
	Method string
	Server string
	Path   string
	Key    string
	Cred   string
	Body   any
}

// client is used by /v1/wait, which manages its own deadline in wait.go.
var client = &http.Client{CheckRedirect: checkHop}

// stallLimit bounds how long non-wait commands allow zero byte traffic before aborting.
const stallLimit = time.Minute

var (
	processStart = time.Now()
	lastActivity atomic.Int64
)

func touch() { lastActivity.Store(int64(time.Since(processStart))) }

func idleFor() time.Duration { return time.Since(processStart) - time.Duration(lastActivity.Load()) }

type activeConn struct{ net.Conn }

func (c activeConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		touch()
	}
	return n, err
}

func (c activeConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		touch()
	}
	return n, err
}

// callClient disables HTTP/2 so idle ping frames do not defeat the byte-level stall watchdog.
var callClient = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ForceAttemptHTTP2 = false
	t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	if t.TLSClientConfig == nil {
		t.TLSClientConfig = &tls.Config{}
	}
	t.TLSClientConfig.NextProtos = []string{"http/1.1"}
	dial := t.DialContext
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return activeConn{c}, nil
	}
	return &http.Client{Transport: t, CheckRedirect: checkHop}
}()

// passingError marks transient failures that `rally wait --limit` may retry.
type passingError struct{ error }

func (e passingError) Unwrap() error { return e.error }

// refusedHop marks redirect refusals that must never be retried.
type refusedHop struct{ error }

func (e refusedHop) Unwrap() error { return e.error }

func checkHop(req *http.Request, via []*http.Request) error {
	if err := hopProblem(req, via); err != nil {
		return refusedHop{err}
	}
	return nil
}

func hopProblem(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("too many redirects; stopping")
	}
	// Requests carrying the server opening key must stay on the exact original origin
	// (Go's stdlib checks host only, not scheme or port).
	if first := via[0]; first.Header.Get("Authorization") != "" && origin(first.URL) != origin(req.URL) {
		return fmt.Errorf("server %s redirected to %s (different origin); refusing to forward the opening key. %s already received the request; stop and report this to the user",
			origin(first.URL), origin(req.URL), origin(first.URL))
	}
	return checkRedirect(req.URL.Scheme + "://" + req.URL.Host)
}

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

type stallError struct{ sent bool }

func (e stallError) Error() string {
	if !e.sent {
		return fmt.Sprintf("timed out after %s before sending request", stallLimit)
	}
	return fmt.Sprintf("timed out after %s waiting for response", stallLimit)
}

func (q request) send(ctx context.Context, c *http.Client) (*http.Response, error) {
	if err := checkServer(q.Server); err != nil {
		return nil, err
	}
	var body io.Reader
	if q.Body != nil {
		b, err := json.Marshal(q.Body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, q.Method, strings.TrimRight(q.Server, "/")+q.Path, body)
	if err != nil {
		return nil, err
	}
	if q.Key != "" {
		req.Header.Set("Authorization", "Bearer "+q.Key)
	}
	if q.Cred != "" {
		req.Header.Set(credentialHeader, q.Cred)
	}
	if q.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		err = fmt.Errorf("cannot reach server %s: %w", q.Server, err)
		var hop refusedHop
		if errors.As(err, &hop) {
			return nil, err
		}
		return nil, passingError{err}
	}
	if resp.StatusCode == http.StatusSwitchingProtocols {
		resp.Body.Close()
		return nil, fmt.Errorf("server requested protocol switch (101), which Rally does not support")
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		err := decodeError(resp)
		if resp.StatusCode >= 500 {
			err = passingError{err}
		}
		return nil, err
	}
	return resp, nil
}

func (q request) call(out any) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stalled, sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	touch()
	watch := time.NewTicker(time.Second)
	defer watch.Stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-watch.C:
				if idleFor() > stallLimit {
					stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	resp, err := q.send(ctx, callClient)
	if err == nil {
		defer resp.Body.Close()
		err = decodeReply(resp.Body, out)
	}
	if err != nil && stalled.Load() && errors.Is(err, context.Canceled) {
		return stallError{sent: sent.Load()}
	}
	return err
}

func decodeReply(r io.Reader, out any) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return passingError{fmt.Errorf("interrupted reading server response: %w", err)}
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return passingError{fmt.Errorf("empty response from server (connection likely dropped)")}
	}
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return passingError{fmt.Errorf("%s", e.Error)}
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("invalid response from server: %w", err)
	}
	return nil
}

func decodeError(resp *http.Response) error {
	b, err := io.ReadAll(resp.Body)
	if errors.Is(err, context.Canceled) {
		return err
	}
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return fmt.Errorf("%s", e.Error)
	}
	return fmt.Errorf("server returned %s: %s", resp.Status, bytes.TrimSpace(b))
}

type textReply struct {
	Text string `json:"text"`
}

func memberCall(out io.Writer, cred credential, method, path string, body any) error {
	var r textReply
	if err := (request{Method: method, Server: cred.Server, Path: path, Cred: cred.Join, Body: body}).call(&r); err != nil {
		return err
	}
	fmt.Fprintln(out, r.Text)
	return nil
}
