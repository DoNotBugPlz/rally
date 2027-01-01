package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func byName(s string) string { return strings.Replace(s, "127.0.0.1", "localhost", 1) }

func TestServerNotOnTheListIsRefusedAndReceivesNothing(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	home := t.TempDir()
	named := byName(s.URL)
	WriteKeys(t, home, named+" "+s.Key+"\n")

	refused := func(what string, args ...string) {
		t.Helper()
		r := RunIn(t, home, args...)
		if r.Code != 1 {
			t.Errorf("%s should fail with exit 1:\n%s", what, r)
		}
		Contains(t, r.Err, "not in the approved server list", "not connecting", serversFile(home), named)
	}
	refused("open", "open", "--server", named, "--name", "carol")
	refused("join", "join", "--link", byName(lead.Link), "--name", "carol")
	refused("send", "send", "--as", byName(lead.Cred), "--type", "assign", "--to", "alice", "--body-file", bodyFile(t, "should not arrive"))
	refused("wait", "wait", "--as", byName(alice.Cred))
	refused("read", "read", "--as", byName(alice.Cred))
	refused("status", "status", "--as", byName(alice.Cred))
	refused("leave", "leave", "--as", byName(alice.Cred))
	refused("clean", "clean", "--as", byName(lead.Cred), "--all")
	refused("close", "close", "--as", byName(lead.Cred))

	st := lead.OK(t, "status")
	Contains(t, st, "alice (worker)", "line alice: ball with lead (lead)")
	NotContains(t, st, "carol", "assign", "closed")
	Contains(t, alice.OK(t, "read"), "No new messages")
}

func TestServerOnTheListIsAllowed(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	named := byName(s.URL)
	home := WriteServers(t, "# approved servers\n\nhttp://other.example:8080\n"+named+"/\n")
	WriteKeys(t, home, "http://other.example:8080 other-key\n"+named+" "+s.Key+"\n")

	r := RunIn(t, home, "open", "--server", named, "--name", "lead")
	if r.Code != 0 {
		t.Fatalf("open on allowlisted server failed:\n%s", r)
	}
	link, leadCred := mustFind(t, linkLine, r.Out), mustFind(t, credLine, r.Out)
	Contains(t, link, named)

	r = RunIn(t, home, "join", "--link", link, "--name", "alice")
	if r.Code != 0 {
		t.Fatalf("join failed:\n%s", r)
	}
	aliceCred := mustFind(t, credLine, r.Out)

	waiting := startIn(t, home, "wait", "--as", aliceCred)
	waiting.StillRunning(t, 300*time.Millisecond)
	r = RunIn(t, home, "send", "--as", leadCred, "--type", "assign", "--to", "alice", "--body-file", bodyFile(t, "do #12"))
	if r.Code != 0 {
		t.Fatalf("assign failed:\n%s", r)
	}
	if w := waiting.Wait(t); w.Code != 0 {
		t.Fatalf("wait failed:\n%s", w)
	}
	r = RunIn(t, home, "read", "--as", aliceCred)
	if r.Code != 0 {
		t.Fatalf("read failed:\n%s", r)
	}
	Contains(t, r.Out, "do #12")
}

func TestWithoutAListLoopbackIPWorksAndRallyNeverWritesTheList(t *testing.T) {
	s := StartServer(t)
	home := t.TempDir()
	WriteKeys(t, home, s.URL+" "+s.Key+"\n")
	before := homeFiles(t, home)

	r := RunIn(t, home, "open", "--server", s.URL, "--name", "lead")
	if r.Code != 0 {
		t.Fatalf("loopback IP open should succeed without allowlist:\n%s", r)
	}
	cred := mustFind(t, credLine, r.Out)
	if r := RunIn(t, home, "status", "--as", cred); r.Code != 0 {
		t.Fatalf("status failed:\n%s", r)
	}
	if r := RunIn(t, home, "status", "--as", byName(cred)); r.Code != 1 {
		t.Fatalf("localhost without allowlist should fail:\n%s", r)
	}
	if after := homeFiles(t, home); !reflect.DeepEqual(after, before) {
		t.Errorf("rally must not write to home directory:\nbefore %q\nafter %q", before, after)
	}

	var names []string
	for _, l := range strings.Split(RunIn(t, home).Out, "\n") {
		if strings.HasPrefix(l, "  ") {
			names = append(names, strings.Fields(l)[0])
		}
	}
	want := "open join send read wait status leave clean close serve version"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("command list changed; confirm new commands cannot edit allowlists:\ngot  %s\nwant %s", got, want)
	}
}

func homeFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(home, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(home, p)
		files[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestListWithALineItCannotReadCountsForNothing(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	named := byName(s.URL)

	for _, bad := range []string{
		"not a server",
		"localhost:8080",
		"ftp://files.example",
		named + "/x",
		named + "?a=1",
		"http://someone@files.example",
		"http://",
		"http://files.example:65536",
		"http://files.example:0",
		"http://\u6587\u4ef6.example",
		"http://[fe80::1%25en0]:8080",
	} {
		home := WriteServers(t, named+"\n"+bad+"\n")
		r := RunIn(t, home, "status", "--as", byName(lead.Cred))
		if r.Code != 1 {
			t.Errorf("bad line %q should fail:\n%s", bad, r)
		}
		Contains(t, r.Err, serversFile(home), "line 2", "ignoring entire allowlist", "not connecting")
	}
}

func TestDataFileAtTheListPathApprovesNothing(t *testing.T) {
	home := t.TempDir()
	f := serversFile(home)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	s := StartServer(t, WithDataFile(f))
	named := byName(s.URL)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "check this\n"+named+"\nthen deliver\n"), "assign")

	data, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("\n"+named+"\n")) {
		t.Fatalf("expected data file to contain line %s", named)
	}

	r := RunIn(t, home, "status", "--as", byName(alice.Cred))
	if r.Code != 1 {
		t.Errorf("database file must not pass as allowlist:\n%s", r)
	}
	Contains(t, r.Err, "ignoring entire allowlist", "not connecting")
}

func TestServerAddressMustBeJustSchemeHostAndPort(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	home := t.TempDir()

	for _, c := range [][]string{
		{"status", "--as", "http://127.0.0.1:1@192.0.2.1/rounds/a/c"},
		{"open", "--server", "http://127.0.0.1:1@192.0.2.1", "--name", "carol"},
		{"status", "--as", strings.Replace(lead.Cred, "/rounds/", "/x/rounds/", 1)},
		{"status", "--as", "http://\u6587\u4ef6.example/rounds/a/c"},
		{"status", "--as", "http://[fe80::1%25en0]:8080/rounds/a/c"},
		{"status", "--as", "http://files.example:65536/rounds/a/c"},
	} {
		r := RunIn(t, home, c...)
		if r.Code != 1 {
			t.Errorf("%v should fail with exit 1:\n%s", c, r)
		}
		if r.Took > 2*time.Second {
			t.Errorf("%v should fail immediately, took %s", c, r.Took)
		}
		Contains(t, r.Err, "invalid server address", "not connecting")
	}
}
