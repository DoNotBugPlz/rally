package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOpenUsesTheKeyInstalledOnThisMachine(t *testing.T) {
	s := StartServer(t)
	r := RunIn(t, s.Home, "open", "--server", s.URL, "--name", "lead")
	mustOK(t, r, "open with installed key")
	Contains(t, r.Out, "You are the lead")
	NotContains(t, r.All(), s.Key)

	r = RunIn(t, s.Home, "open", "--server", s.URL, "--key", s.Key, "--name", "lead")
	if r.Code != 2 {
		t.Errorf("--key flag was removed, expected exit 2:\n%s", r)
	}
}

func TestMachineWithoutTheKeyCannotOpen(t *testing.T) {
	var requests atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{"round":"a","credential":"b","text":"unexpected"}`)
	}))
	t.Cleanup(fake.Close)

	for name, home := range map[string]string{
		"missing key file": t.TempDir(),
		"only other key":   KeyHome(t, "http://127.0.0.1:1", "other-key"),
	} {
		r := RunIn(t, home, "open", "--server", fake.URL, "--name", "lead")
		if r.Code != 1 {
			t.Errorf("%s should exit 1:\n%s", name, r)
		}
		Contains(t, r.Err, "no opening key configured", "Stop and report", fake.URL, "--key-file")
		NotContains(t, r.All(), "other-key")
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("server should not have been contacted without key, got %d requests", n)
	}

	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Contains(t, alice.OK(t, "status"), "alice (worker)")
}

func TestKeysAreKeptPerServer(t *testing.T) {
	a := StartServer(t, WithKey("key-of-a"))
	b := StartServer(t, WithKey("key-of-b"))

	onlyA := KeyHome(t, a.URL, a.Key)
	mustOK(t, RunIn(t, onlyA, "open", "--server", a.URL, "--name", "lead"), "open on a")
	r := RunIn(t, onlyA, "open", "--server", b.URL, "--name", "lead")
	Fails(t, r, "no opening key configured", b.URL)
	NotContains(t, r.All(), a.Key)

	bLink := OpenRound(t, b, "lead-b").Link
	Join(t, bLink, "alice")
	mustOK(t, RunIn(t, onlyA, "join", "--link", bLink, "--name", "bob"), "join b without key")

	both := t.TempDir()
	WriteKeys(t, both, a.URL+" "+a.Key+"\n"+b.URL+" "+b.Key+"\n")
	mustOK(t, RunIn(t, both, "open", "--server", a.URL, "--name", "lead"), "open a")
	mustOK(t, RunIn(t, both, "open", "--server", b.URL, "--name", "lead"), "open b")

	swapped := t.TempDir()
	WriteKeys(t, swapped, a.URL+" "+a.Key+"\n"+b.URL+" "+a.Key+"\n")
	Fails(t, RunIn(t, swapped, "open", "--server", b.URL, "--name", "lead"), "invalid server key")
}

func TestKeyFileFormat(t *testing.T) {
	s := StartServer(t)
	home := t.TempDir()
	WriteKeys(t, home, "# keys\n\n"+s.URL+" old-key\n  "+s.URL+"/  \t"+s.Key+"  \r\n")
	mustOK(t, RunIn(t, home, "open", "--server", s.URL+"/", "--name", "lead"), "last line wins")

	named := byName(s.URL)
	WriteKeys(t, home, strings.Replace(named, "localhost", "LocalHost", 1)+" "+s.Key+"\n")
	WriteServersIn(t, home, named+"\n")
	mustOK(t, RunIn(t, home, "open", "--server", named, "--name", "lead"), "case-insensitive host")
}

func TestOpenWithoutServerFollowsTheApprovedList(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	named := byName(s.URL)
	other := "http://other.example:8080"

	one := WriteServers(t, "# approved\n"+named+"\n")
	WriteKeys(t, one, named+" "+s.Key+"\n")
	r := RunIn(t, one, "open", "--name", "lead")
	mustOK(t, r, "open with single allowlisted server")
	Contains(t, mustFind(t, linkLine, r.Out), named)
	Contains(t, RunIn(t, one, "status", "--as", mustFind(t, credLine, r.Out)).Out, "lead (lead)")

	many := WriteServers(t, other+"\n"+named+"\n")
	WriteKeys(t, many, named+" "+s.Key+"\n"+other+" other-key\n")
	r = RunIn(t, many, "open", "--name", "lead")
	Fails(t, r, "--server", "2 servers", named, other)
	if r.Code != 2 {
		t.Errorf("multiple servers without --server should exit 2:\n%s", r)
	}
	if strings.Index(r.Err, named) > strings.Index(r.Err, other) {
		t.Errorf("server list should be sorted:\n%s", r.Err)
	}
	mustOK(t, RunIn(t, many, "open", "--server", named, "--name", "lead"), "explicit --server works")

	none := KeyHome(t, s.URL, s.Key)
	r = RunIn(t, none, "open", "--name", "lead")
	Fails(t, r, "missing --server")
	if r.Code != 2 {
		t.Errorf("empty allowlist without --server should exit 2:\n%s", r)
	}

	noKey := WriteServers(t, named+"\n")
	r = RunIn(t, noKey, "open", "--name", "lead")
	Fails(t, r, "no opening key configured", named)
	if r.Code != 1 {
		t.Errorf("missing key should exit 1:\n%s", r)
	}

	bad := WriteServers(t, named+"\nnot a server\n")
	WriteKeys(t, bad, named+" "+s.Key+"\n")
	Fails(t, RunIn(t, bad, "open", "--name", "lead"), "line 2", "ignoring entire allowlist")
}

func TestKeyFileThatCannotBeUsed(t *testing.T) {
	s := StartServer(t)

	home := KeyHome(t, s.URL, s.Key)
	if os.Geteuid() != 0 {
		if err := os.Chmod(keysFile(home), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(keysFile(home), 0o600) })
		r := RunIn(t, home, "open", "--server", s.URL, "--name", "lead")
		Fails(t, r, "cannot read key file", keysFile(home), "round not opened")
		NotContains(t, r.All(), "no opening key configured")
	}

	for _, bad := range []string{
		"not-an-address SECRET-VALUE",
		s.URL + "/x SECRET-VALUE",
		s.URL + "\n",
		s.URL + " SECRET VALUE",
	} {
		home := t.TempDir()
		WriteKeys(t, home, "# header\n"+bad)
		r := RunIn(t, home, "open", "--server", s.URL, "--name", "lead")
		if r.Code != 1 {
			t.Errorf("bad line %q should fail:\n%s", bad, r)
		}
		Contains(t, r.Err, keysFile(home), "line 2", "ignoring entire key file", "round not opened")
		NotContains(t, r.All(), "SECRET-VALUE")
	}
}

func TestKeyWithCharactersOutsidePrintableASCIIIsABadLine(t *testing.T) {
	s := StartServer(t)
	for name, key := range map[string]string{
		"cjk":          "SECRET\u5bc6\u94a5",
		"accented":     "SECRETé",
		"zwsp":         "SECRET\u200b1",
		"ctrl":         "SECRET\x011",
		"esc":          "SECRET\x1b[1m",
		"del":          "SECRET\x7f1",
		"fullwidth":    "SECRET\u3000",
		"leading-fw":   "\u3000SECRET",
		"trailing-nb":  "SECRET\u00a0",
		"embedded-nbs": "SECRET\u00a0one",
	} {
		home := t.TempDir()
		WriteKeys(t, home, "# header\n"+s.URL+" "+key+"\n")
		r := RunIn(t, home, "open", "--server", s.URL, "--name", "lead")
		if r.Code != 1 {
			t.Errorf("%s should fail:\n%s", name, r)
		}
		Contains(t, r.Err, keysFile(home), "line 2", "ignoring entire key file")
		NotContains(t, r.All(), "SECRET")
	}

	home := t.TempDir()
	WriteKeys(t, home, "# header\n"+s.URL+"\u00a0SECRET\n")
	r := RunIn(t, home, "open", "--server", s.URL, "--name", "lead")
	Fails(t, r, keysFile(home), "line 2", "ignoring entire key file")
	NotContains(t, r.All(), "SECRET")

	var all strings.Builder
	for c := '!'; c <= '~'; c++ {
		all.WriteRune(c)
	}
	srv := StartServer(t, WithKey(all.String()))
	mustOK(t, RunIn(t, KeyHome(t, srv.URL, all.String()), "open", "--server", srv.URL, "--name", "lead"), "all printable ASCII allowed")
}

func TestRallyNeverWritesTheKeyFile(t *testing.T) {
	s := StartServer(t)
	home := t.TempDir()
	WriteKeys(t, home, s.URL+" "+s.Key+"\n")
	before := homeFiles(t, home)
	mustOK(t, RunIn(t, home, "open", "--server", s.URL, "--name", "lead"), "open")
	Fails(t, RunIn(t, home, "open", "--server", "http://127.0.0.1:1", "--name", "lead"), "no opening key configured")
	if after := homeFiles(t, home); len(after) != len(before) || after[".config/rally/keys"] != before[".config/rally/keys"] {
		t.Errorf("rally must not edit keys file:\nbefore %q\nafter %q", before, after)
	}
}

func TestOpenKeyDoesNotFollowARedirectToAnotherAddress(t *testing.T) {
	const key = "THE-OPEN-KEY"
	var reachedTarget, hops atomic.Int32
	var targetSaw atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reachedTarget.Add(1)
		targetSaw.Store(r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"round":"a","credential":"b","text":"unexpected"}`)
	}))
	defer target.Close()

	for name, to := range map[string]func(jump *httptest.Server) string{
		"different port": func(*httptest.Server) string { return target.URL },
		"different host": func(jump *httptest.Server) string { return byName(jump.URL) },
	} {
		hops.Store(0)
		reachedTarget.Store(0)
		var jump *httptest.Server
		jump = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hops.Add(1)
			http.Redirect(w, r, to(jump)+r.URL.Path, http.StatusTemporaryRedirect)
		}))
		home := WriteServers(t, to(jump)+"\n")
		WriteKeys(t, home, jump.URL+" "+key+"\n")
		r := RunIn(t, home, "open", "--server", jump.URL, "--name", "lead")
		jump.Close()
		Fails(t, r, "redirected", "opening key")
		NotContains(t, r.All(), key, "not in the approved server list")
		if n := reachedTarget.Load(); n != 0 {
			t.Errorf("%s: target must not be reached, got %d (%v)", name, n, targetSaw.Load())
		}
		if n := hops.Load(); n != 1 {
			t.Errorf("%s: expected 1 hit on original server, got %d", name, n)
		}
	}
}

func TestOpenKeyFollowsARedirectWithinTheSameAddress(t *testing.T) {
	var saw atomic.Value
	var fake *httptest.Server
	fake = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/rounds" {
			http.Redirect(w, r, fake.URL+"/v1/rounds-again", http.StatusTemporaryRedirect)
			return
		}
		saw.Store(r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"round":"`+strings.Repeat("a", 32)+`","credential":"`+strings.Repeat("b", 32)+`","text":"ok"}`)
	}))
	defer fake.Close()
	home := WriteServers(t, fake.URL+"\n")
	WriteKeys(t, home, fake.URL+" THE-OPEN-KEY\n")
	mustOK(t, RunIn(t, home, "open", "--server", fake.URL, "--name", "lead"), "same-origin redirect")
	if got := saw.Load(); got != "Bearer THE-OPEN-KEY" {
		t.Errorf("expected key header on same-origin redirect, got %v", got)
	}
}
