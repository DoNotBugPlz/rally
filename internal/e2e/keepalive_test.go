package e2e

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWaitSendsKeepaliveSpacesAndStaysListening(t *testing.T) {
	ready := serveReady(t, nil, "--listen", "127.0.0.1:0", "--data", filepath.Join(t.TempDir(), "rally.db"),
		"--key", testKey, "--wait-limit", "4s", "--keepalive", "1s")
	url := readyLine.FindStringSubmatch(ready)[1]
	s := &Server{URL: url, Key: testKey, Home: KeyHome(t, url, testKey)}
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	req, _ := http.NewRequest("GET", url+"/v1/wait", nil)
	req.Header.Set("Rally-Credential", alice.Cred[strings.LastIndex(alice.Cred, "/")+1:])
	start := time.Now()
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if v := resp.Header.Get("X-Accel-Buffering"); v != "no" {
		t.Fatalf("expected X-Accel-Buffering: no, got %q", v)
	}
	if v := resp.Header.Get("Rally-Server"); v != "1" {
		t.Fatalf("expected Rally-Server: 1, got %q", v)
	}

	buf := make([]byte, 64)
	got := ""
	var first, second time.Duration
	for strings.Count(got, " ") < 2 {
		n, err := resp.Body.Read(buf)
		got += string(buf[:n])
		if err != nil {
			t.Fatalf("response ended early: %q (%v)", got, err)
		}
		if first == 0 && strings.Count(got, " ") >= 1 {
			first = time.Since(start)
		}
	}
	second = time.Since(start)
	if second > 3500*time.Millisecond || strings.TrimSpace(got) != "" {
		t.Fatalf("expected two keepalive spaces before result, got %q at %s", got, second)
	}
	if first > 1900*time.Millisecond {
		t.Fatalf("first keepalive arrived late: %s (second: %s)", first, second)
	}
	Contains(t, lead.OK(t, "status"), "alice (worker) listening")

	rest, _ := io.ReadAll(resp.Body)
	all := got + string(rest)
	Contains(t, all, `"kind":"timeout"`, "Timed out after 4s with no new messages.")

	r := alice.Run(t, "wait")
	mustOK(t, r, "wait with keepalive")
	Contains(t, r.Out, "Timed out after")
}

func TestKeepaliveDefaultsToSixtySeconds(t *testing.T) {
	Contains(t, Run(t, "serve", "-h").All(), "-keepalive", "1m0s")
}

func TestWaitWorksThroughProxyThatHoldsTheWholeResponse(t *testing.T) {
	s := StartServer(t, WithWaitLimit(3*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	hold := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequest(r.Method, s.URL+r.URL.RequestURI(), r.Body)
		req.Header = r.Header.Clone()
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, bytes.NewReader(body))
	}))
	defer hold.Close()
	cred := strings.Replace(alice.Cred, s.URL, hold.URL, 1)
	r := Run(t, "wait", "--as", cred, "--margin", "1s")
	mustOK(t, r, "wait through buffering proxy")
	Contains(t, r.Out, "Timed out after 3s with no new messages.")
}

func TestWaitLimitIsTheShorterOfServerAndCommand(t *testing.T) {
	s := StartServer(t, WithWaitLimit(30*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	start := time.Now()
	r := alice.Run(t, "wait", "--limit", "2s")
	mustOK(t, r, "wait --limit 2s")
	Contains(t, r.Out, "Timed out after 2s with no new messages.")
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("expected return near 2s, took %s", d)
	}
	Contains(t, Run(t, "wait", "-h").All(), "-limit", "9m0s")
}

func TestWaitKeepsItsOwnDeadlineWhenServerReportsLonger(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Rally-Wait-Limit", "9m0s")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer old.Close()
	start := time.Now()
	r := Run(t, "wait", "--as", strings.Replace(alice.Cred, s.URL, old.URL, 1), "--limit", "2s", "--margin", "1s", "--retry", "50ms")
	if r.Code != 1 {
		t.Fatalf("expected exit 1, got %d:\n%s", r.Code, r.All())
	}
	Contains(t, r.All(), "timed out after", "failed 3 times in a row")
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("expected 3 attempts to finish in ~9s, took %s", d)
	}
}

func TestWaitRejectsNonPositiveLimit(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	for _, args := range [][]string{{"--limit", "0s"}, {"--limit", "-1s"}, {"--margin", "-1s"},
		{"--limit", "2562047h47m16.854775807s"}} {
		r := alice.Run(t, "wait", args...)
		if r.Code != 2 {
			t.Fatalf("%v should exit 2, got %d:\n%s", args, r.Code, r.All())
		}
		Contains(t, r.All(), "--limit must be positive")
	}
}

func TestWaitEncodesLimitInQuery(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	var got string
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
		w.Header().Set("Rally-Wait-Limit", "500µs")
		_, _ = io.WriteString(w, `{"kind":"mail","text":"New mail: 1 unread message(s). Run rally read."}`)
	}))
	defer stub.Close()
	r := Run(t, "wait", "--as", strings.Replace(alice.Cred, s.URL, stub.URL, 1), "--limit", "500us")
	mustOK(t, r, "--limit 500us")
	if got != "/v1/wait?limit=500%C2%B5s" {
		t.Fatalf("expected encoded query /v1/wait?limit=500%%C2%%B5s, got %q", got)
	}
}
