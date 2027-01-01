package e2e

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const stall = time.Minute

func hangingServer(t *testing.T, head bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if head {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"text":"partial`)
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runLong(t *testing.T, args ...string) Result {
	t.Helper()
	p := Start(t, args...)
	select {
	case <-p.done:
		return p.res
	case <-time.After(3 * time.Minute):
		t.Fatalf("command timed out after 3m: %v", args)
		return Result{}
	}
}

func mustGiveUp(t *testing.T, r Result, start time.Time, what string) {
	t.Helper()
	if r.Code != 1 {
		t.Fatalf("%s expected exit 1, got %d: %s", what, r.Code, r.All())
	}
	Contains(t, r.All(), "timed out after 1m0s waiting for response")
	if d := time.Since(start); d < stall || d > stall+20*time.Second {
		t.Fatalf("%s expected timeout near 60s, got %s", what, d)
	}
}

func TestStatusGivesUpWhenServerNeverAnswers(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	alice := Join(t, OpenRound(t, s, "lead").Link, "alice")
	hang := hangingServer(t, false)
	start := time.Now()
	r := runLong(t, "status", "--as", strings.Replace(alice.Cred, s.URL, hang.URL, 1))
	mustGiveUp(t, r, start, "status")
}

func TestReadGivesUpWhenReplyStalls(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	alice := Join(t, OpenRound(t, s, "lead").Link, "alice")
	hang := hangingServer(t, true)
	start := time.Now()
	r := runLong(t, "read", "--as", strings.Replace(alice.Cred, s.URL, hang.URL, 1))
	mustGiveUp(t, r, start, "read")
}

func TestSendSaysResultUnknownWhenServerNeverAnswers(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	alice := Join(t, OpenRound(t, s, "lead").Link, "alice")
	hang := hangingServer(t, false)
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("quick question"), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r := runLong(t, "send", "--as", strings.Replace(alice.Cred, s.URL, hang.URL, 1), "--type", "ask", "--body-file", body)
	mustGiveUp(t, r, start, "send")
	Contains(t, r.All(), "delivery status unknown", "rally status")
}

func TestSlowUploadOfLongLetterIsNotCutOff(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got bytes.Buffer
		buf := make([]byte, 256<<10)
		for {
			n, err := io.ReadFull(r.Body, buf)
			got.Write(buf[:n])
			if err != nil {
				break
			}
			time.Sleep(time.Second)
		}
		req, _ := http.NewRequest(r.Method, s.URL+r.URL.RequestURI(), &got)
		req.Header = r.Header.Clone()
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(slow.Close)
	body := filepath.Join(t.TempDir(), "long.md")
	if err := os.WriteFile(body, bytes.Repeat([]byte("a"), 16<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r := runLong(t, "send", "--as", strings.Replace(alice.Cred, s.URL, slow.URL, 1), "--type", "ask", "--body-file", body)
	mustOK(t, r, "slow upload")
	if d := time.Since(start); d < stall {
		t.Fatalf("expected upload to exceed stallLimit, took %s", d)
	}
	Contains(t, lead.OK(t, "status"), "ask:")
}

func TestStatusGivesUpWhenErrorReplyStalls(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	alice := Join(t, OpenRound(t, s, "lead").Link, "alice")
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "busy")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(hang.Close)
	start := time.Now()
	r := runLong(t, "status", "--as", strings.Replace(alice.Cred, s.URL, hang.URL, 1))
	mustGiveUp(t, r, start, "status with stalled error body")
}

func TestSendReportsHandshakeTimeoutAsIs(t *testing.T) {
	s := StartServer(t)
	alice := Join(t, OpenRound(t, s, "lead").Link, "alice")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { c.Close() })
		}
	}()
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("question"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := Run(t, "send", "--as", strings.Replace(alice.Cred, s.URL, "https://"+ln.Addr().String(), 1), "--type", "ask", "--body-file", body)
	if r.Code != 1 {
		t.Fatalf("expected exit 1, got %d: %s", r.Code, r.All())
	}
	Contains(t, r.All(), "cannot reach server")
	if strings.Contains(r.All(), "timed out after") || strings.Contains(r.All(), "delivery status unknown") {
		t.Fatalf("handshake timeout should not report unknown delivery: %s", r.All())
	}
}

func runLongIn(t *testing.T, home string, args ...string) Result {
	t.Helper()
	p := startIn(t, home, args...)
	select {
	case <-p.done:
		return p.res
	case <-time.After(3 * time.Minute):
		t.Fatalf("command timed out after 3m: %v", args)
		return Result{}
	}
}

func TestSlowReplyInOneBigChunkIsNotCutOff(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	const perSecond, seconds = 16 << 10, 70
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 4096)
		_, _ = c.Read(buf)
		text := strings.Repeat("x", perSecond*seconds)
		body := `{"text":"` + text + `"}`
		_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n", len(body))
		for i := 0; i < len(body); i += perSecond {
			end := min(i+perSecond, len(body))
			if _, err := io.WriteString(c, body[i:end]); err != nil {
				return
			}
			time.Sleep(time.Second)
		}
		_, _ = io.WriteString(c, "\r\n0\r\n\r\n")
	}()
	start := time.Now()
	r := runLong(t, "status", "--as", "http://"+ln.Addr().String()+"/rounds/a/c")
	mustOK(t, r, "slow chunked reply")
	if d := time.Since(start); d < stall {
		t.Fatalf("expected reply to exceed stallLimit, took %s", d)
	}
}

func TestStalledRedirectBodyStopsTheWholeCall(t *testing.T) {
	t.Parallel()
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		_, _ = io.WriteString(w, `{"text":"reached"}`)
	}))
	t.Cleanup(target.Close)
	jump := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL+r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
		_, _ = io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(jump.Close)
	home := WriteServers(t, target.URL+"\n")
	start := time.Now()
	r := runLongIn(t, home, "status", "--as", jump.URL+"/rounds/a/c")
	mustGiveUp(t, r, start, "stalled redirect body")
	if n := reached.Load(); n != 0 {
		t.Fatalf("target must not be reached, got %d", n)
	}
}

func TestSwitchingProtocolsIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n")
		_ = buf.Flush()
		<-time.After(time.Minute)
	}))
	t.Cleanup(srv.Close)
	r := Run(t, "status", "--as", srv.URL+"/rounds/a/c")
	if r.Code != 1 {
		t.Fatalf("expected exit 1, got %d: %s", r.Code, r.All())
	}
	Contains(t, r.All(), "protocol switch (101)")
}
