package e2e

import (
	"os"
	"strings"
	"testing"
)

func TestServerKeepsDataInOneSQLiteFile(t *testing.T) {
	s := StartServer(t)
	OpenRound(t, s, "lead")

	b, err := os.ReadFile(s.Data)
	if err != nil {
		t.Fatalf("data file missing: %v", err)
	}
	if !strings.HasPrefix(string(b), "SQLite format 3") {
		t.Fatalf("data file is not SQLite")
	}
}

func TestOpenGivesLinkWithServerAndRound(t *testing.T) {
	s := StartServer(t)
	r := RunIn(t, s.Home, "open", "--server", s.URL, "--name", "lead")
	mustOK(t, r, "open")
	link := mustFind(t, linkLine, r.Out)
	if !strings.HasPrefix(link, s.URL+"/") {
		t.Errorf("link should start with server URL %s: %s", s.URL, link)
	}
	if strings.Contains(link, s.Key) {
		t.Errorf("link must not contain key: %s", link)
	}
	Contains(t, r.Out, "lead", "You are the lead")

	other := mustFind(t, linkLine, RunIn(t, s.Home, "open", "--server", s.URL, "--name", "lead").Out)
	if other == link {
		t.Errorf("two opened rounds produced identical link: %s", link)
	}
}

func TestWrongKeyIsRejected(t *testing.T) {
	s := StartServer(t)
	Fails(t, RunIn(t, KeyHome(t, s.URL, "wrong"), "open", "--server", s.URL, "--name", "lead"), "invalid server key")
}
