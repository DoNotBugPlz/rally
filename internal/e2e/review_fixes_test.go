package e2e

import (
	"bufio"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestNamesWithShellCharactersAreRefused(t *testing.T) {
	s := StartServer(t)
	for _, bad := range []string{"agent(one)", "alice bob", "a*b", "x;y", "it's", strings.Repeat("a", 33)} {
		r := RunIn(t, s.Home, "open", "--server", s.URL, "--name", bad)
		Fails(t, r, "name must be 1-32 characters")
	}
	lead := OpenRound(t, s, "lead")
	for _, bad := range []string{"worker(gpt)", "a b"} {
		r := Run(t, "join", "--link", lead.Link, "--name", bad)
		Fails(t, r, "name must be 1-32 characters")
	}
	for _, ok := range []string{"worker1", "Codex-1", "a_b.c", strings.Repeat("x", 32)} {
		Join(t, lead.Link, ok)
	}
}

func TestServeReadsKeyFromEnvironment(t *testing.T) {
	ready := serveReady(t, []string{"RALLY_KEY=env-key"}, "--listen", "127.0.0.1:0", "--data", filepath.Join(t.TempDir(), "rally.db"))
	url := readyLine.FindStringSubmatch(ready)[1]
	mustOK(t, RunIn(t, KeyHome(t, url, "env-key"), "open", "--server", url, "--name", "lead"), "open with RALLY_KEY")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd0 := exec.CommandContext(ctx, rallyBin, "serve", "--listen", "127.0.0.1:0", "--data", filepath.Join(t.TempDir(), "rally.db"), "--key", "")
	cmd0.Env = append(rallyEnv(testHome), "RALLY_KEY=env-key")
	out0, err0 := cmd0.CombinedOutput()
	if code := cmd0.ProcessState.ExitCode(); err0 == nil || code != 2 {
		t.Fatalf("explicit empty --key should exit 2, got %d:\n%s", code, out0)
	}

	cmd := exec.Command(rallyBin, "serve", "--data", filepath.Join(t.TempDir(), "rally.db"))
	cmd.Env = append(rallyEnv(testHome), "RALLY_KEY=")
	out, err := cmd.CombinedOutput()
	if code := cmd.ProcessState.ExitCode(); err == nil || code != 2 {
		t.Fatalf("missing key should exit 2, got %d:\n%s", code, out)
	}
	Contains(t, string(out), "--key", "RALLY_KEY")
}

func TestRedirectToUnlistedServerIsRefused(t *testing.T) {
	var hops atomic.Int32
	jump := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hops.Add(1)
		http.Redirect(w, r, "http://192.0.2.1:9"+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer jump.Close()
	start := time.Now()
	r := Run(t, "status", "--as", jump.URL+"/rounds/a/c")
	Fails(t, r, "not in the approved server list", "192.0.2.1")
	if n := hops.Load(); n != 1 {
		t.Fatalf("expected 1 hit on original server, got %d", n)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("should stop before contacting unlisted target, took %s", d)
	}
}

func TestRedirectFromRemoteToLoopbackNeedsTheList(t *testing.T) {
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
	}))
	defer target.Close()
	jump := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer jump.Close()
	remote := byName(jump.URL)
	home := WriteServers(t, remote+"\n")
	r := RunIn(t, home, "status", "--as", remote+"/rounds/a/c")
	Fails(t, r, "not in the approved server list", target.URL)
	if n := reached.Load(); n != 0 {
		t.Fatalf("loopback redirect target must not be contacted, got %d", n)
	}
}

func TestRedirectBetweenLoopbackServicesNeedsTheList(t *testing.T) {
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
	}))
	defer target.Close()
	jump := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer jump.Close()
	r := Run(t, "status", "--as", jump.URL+"/rounds/a/c")
	Fails(t, r, "not in the approved server list", target.URL)
	if n := reached.Load(); n != 0 {
		t.Fatalf("loopback redirect target must not be contacted, got %d", n)
	}
}

func TestTrailingSlashInServerAddressStillWorks(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	cred := strings.Replace(lead.Cred, "/rounds/", "//rounds/", 1)
	mustOK(t, Run(t, "status", "--as", cred), "trailing slash in server URL")
}

func TestOldNamesCanStillRejoin(t *testing.T) {
	data := filepath.Join(t.TempDir(), "rally.db")
	s := StartServer(t, WithDataFile(data))
	lead := OpenRound(t, s, "lead")
	Join(t, lead.Link, "alice")
	s.Stop()

	db, err := sql.Open("sqlite", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, rename := range [][2]string{{"lead", "lead (old)"}, {"alice", "alice(old)"}} {
		for _, q := range []string{
			`UPDATE members SET name = ? WHERE name = ?`,
			`UPDATE joins SET name = ? WHERE name = ?`,
			`UPDATE lines SET worker = ? WHERE worker = ?`,
		} {
			if _, err := db.Exec(q, rename[1], rename[0]); err != nil {
				t.Fatal(err)
			}
		}
	}
	db.Close()

	s2 := StartServer(t, WithDataFile(data))
	link := strings.Replace(lead.Link, s.URL, s2.URL, 1)
	r := Run(t, "join", "--link", link, "--name", "alice(old)")
	mustOK(t, r, "legacy worker rejoin")
	Contains(t, r.Out, "Rejoined round", "You are a worker")
	r = Run(t, "join", "--link", link, "--name", "lead (old)")
	mustOK(t, r, "legacy lead rejoin")
	Contains(t, r.Out, "You are the lead")
	Fails(t, Run(t, "join", "--link", link, "--name", "new(name)"), "name must be 1-32 characters")
}

func TestKeyWithoutBearerPrefixIsRefused(t *testing.T) {
	s := StartServer(t)
	for _, tc := range []struct {
		auth string
		want int
	}{
		{s.Key, http.StatusUnauthorized},
		{"Bearer " + s.Key + "x", http.StatusUnauthorized},
		{"Bearer " + s.Key, http.StatusBadRequest},
	} {
		req, _ := http.NewRequest("POST", s.URL+"/v1/rounds", strings.NewReader(`{}`))
		req.Header.Set("Authorization", tc.auth)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("Authorization %q should return %d, got %d", tc.auth, tc.want, resp.StatusCode)
		}
	}
}

func TestWorkerStatusShowsOnlyItsOwnLine(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	mustOK(t, lead.Send(t, "assign", "alice", "task for alice"), "assign alice")
	mustOK(t, lead.Send(t, "assign", "bob", "task for bob"), "assign bob")
	mustOK(t, lead.Send(t, "announce", "", "hello everyone"), "announce")

	st := bob.OK(t, "status")
	Contains(t, st, "line bob:", "task for bob", "hello everyone", "bob:")
	NotContains(t, st, "line alice", "task for alice", "alice: read through", "alice: nothing read")

	Contains(t, alice.OK(t, "status"), "line alice:", "task for alice")
	Contains(t, lead.OK(t, "status"), "line alice:", "line bob:", "task for alice", "task for bob")
}

func serveReady(t *testing.T, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command(rallyBin, append([]string{"serve"}, args...)...)
	cmd.Env = append(rallyEnv(testHome), env...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			line <- sc.Text()
		}
		close(line)
	}()
	select {
	case l, ok := <-line:
		if !ok {
			t.Fatal("server failed to start")
		}
		return l
	case <-time.After(10 * time.Second):
		t.Fatal("server did not report ready within 10s")
	}
	return ""
}
