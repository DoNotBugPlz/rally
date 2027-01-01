package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestLinkIsServerAndRoundOnly(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")

	m := regexp.MustCompile(`^` + regexp.QuoteMeta(s.URL) + `/rounds/([0-9a-f]+)$`).FindStringSubmatch(lead.Link)
	if m == nil {
		t.Fatalf("expected link <server>/rounds/<id>, got %s", lead.Link)
	}
	if strings.Contains(lead.Link, s.Key) || strings.Contains(lead.Cred, s.Key) {
		t.Errorf("link or credential must not contain key: %s %s", lead.Link, lead.Cred)
	}
	if len(m[1]) != 32 {
		t.Errorf("expected 32 hex char round ID, got %d: %s", len(m[1]), m[1])
	}
	join, ok := strings.CutPrefix(lead.Cred, lead.Link+"/")
	if !ok || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(join) {
		t.Errorf("expected credential <link>/<32-hex>, got %s", lead.Cred)
	}
}

func TestBorrowedMachineWithOnlyTheLink(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	other := OpenRound(t, s, "other-lead")
	mustOK(t, other.Send(t, "announce", "", "other round secret"), "other announce")

	alice := Join(t, lead.Link, "alice")
	Contains(t, alice.OK(t, "status"), "alice (worker)")
	r := Run(t, "join", "--link", lead.Link, "--name", "alice")
	mustOK(t, r, "worker rejoin")
	Contains(t, r.Out, "You are a worker")

	r = Run(t, "join", "--link", lead.Link, "--name", "lead")
	mustOK(t, r, "lead rejoin")
	Contains(t, r.Out, "You are the lead")
	back := &Member{Name: "lead", Link: lead.Link, Cred: mustFind(t, credLine, r.Out)}
	Contains(t, back.OK(t, "status"), "lead (lead)", "alice (worker)")

	for _, auth := range []string{"", "Bearer wrong", "Bearer " + roundID(t, lead.Link)} {
		req, _ := http.NewRequest("POST", s.URL+"/v1/rounds", strings.NewReader(`{"name":"bob"}`))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("Authorization %q should return 401, got %d", auth, resp.StatusCode)
		}
	}
	Fails(t, RunIn(t, KeyHome(t, s.URL, "wrong"), "open", "--server", s.URL, "--name", "bob"), "invalid server key")

	idThis, idOther := roundID(t, lead.Link), roundID(t, other.Link)
	guess := strings.Replace(lead.Link, idThis, strings.Repeat("0", len(idThis)), 1)
	Fails(t, Run(t, "join", "--link", guess, "--name", "bob"), "round not found")
	Fails(t, alice.Run(t, "status"), replaced)

	alice2 := Join(t, lead.Link, "alice")
	swapped := &Member{Name: "alice", Cred: strings.Replace(alice2.Cred, idThis, idOther, 1)}
	st := swapped.OK(t, "status")
	Contains(t, st, "Round "+idThis)
	NotContains(t, st, idOther, "other round secret")
	NotContains(t, swapped.OK(t, "read"), "other round secret")
	NotContains(t, other.OK(t, "status"), "alice")
}

func TestRoundKeepsGoingAfterKeyChange(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	lead.OK(t, "read")

	s.Stop()
	s2 := StartServer(t, WithDataFile(s.Data), WithKey("new-key"))
	moved := func(m *Member) *Member {
		return &Member{Name: m.Name, Link: strings.Replace(m.Link, s.URL, s2.URL, 1), Cred: strings.Replace(m.Cred, s.URL, s2.URL, 1)}
	}
	lead, alice = moved(lead), moved(alice)

	bob := Join(t, lead.Link, "bob")
	Contains(t, lead.OK(t, "read"), "bob joined this round")
	wait := lead.Start(t, "wait")
	wait.StillRunning(t, 300*time.Millisecond)
	mustOK(t, alice.Send(t, "deliver", "", "delivery after key rotation"), "deliver")
	r := wait.Wait(t)
	mustOK(t, r, "lead wait")
	Contains(t, r.Out, "New mail")
	Contains(t, lead.OK(t, "read"), "delivery after key rotation")

	mustOK(t, lead.Send(t, "assign", "bob", "task for bob"), "assign bob")
	Contains(t, bob.OK(t, "wait"), "New mail")
	Contains(t, bob.OK(t, "read"), "task for bob")

	Fails(t, RunIn(t, KeyHome(t, s2.URL, testKey), "open", "--server", s2.URL, "--name", "carol"), "invalid server key")
	mustOK(t, RunIn(t, s2.Home, "open", "--server", s2.URL, "--name", "carol"), "open with new key")
}

func TestClosedRoundsLinkNoLongerJoins(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	no := letterNo(t, lead.Send(t, "assign", "alice", "before close"))
	lead.OK(t, "close")

	for _, name := range []string{"bob", "alice", "lead"} {
		Fails(t, Run(t, "join", "--link", lead.Link, "--name", name), "this round is closed")
	}
	Contains(t, alice.OK(t, "read"), "before close")
	Contains(t, lead.OK(t, "status"), "#"+no)
	lead.OK(t, "clean", "--letter", no)
	NotContains(t, lead.OK(t, "status"), "#"+no)
}

func TestLinkWithExtraSegmentIsRefusedWithoutEchoing(t *testing.T) {
	const server = "http://127.0.0.1:8080"
	round, secretSeg := strings.Repeat("a", 32), "SECRET-SEGMENT-12345"
	badLink := server + "/rounds/" + round + "/" + secretSeg
	r := Run(t, "join", "--link", badLink, "--name", "alice")
	if r.Code != 2 {
		t.Fatalf("expected exit 2, got %d:\n%s", r.Code, r)
	}
	Contains(t, r.All(), "extra path segment", "not a credential")
	NotContains(t, r.All(), secretSeg, round)
}

func TestOnlyOpenSendsTheKey(t *testing.T) {
	seen := make(chan string, 16)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method + " " + r.URL.Path + " Authorization=" + r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"round":"`+strings.Repeat("a", 32)+`","credential":"`+strings.Repeat("b", 32)+`","text":"ok"}`)
	}))
	t.Cleanup(fake.Close)
	round := fake.URL + "/rounds/" + strings.Repeat("a", 32)
	cred := round + "/" + strings.Repeat("b", 32)
	mustOK(t, RunIn(t, KeyHome(t, fake.URL, "k"), "open", "--server", fake.URL, "--name", "lead"), "open")
	if got := <-seen; got != "POST /v1/rounds Authorization=Bearer k" {
		t.Errorf("open must send key: %s", got)
	}
	mustOK(t, Run(t, "join", "--link", round, "--name", "alice"), "join")
	mustOK(t, Run(t, "status", "--as", cred), "status")
	for range 2 {
		if got := <-seen; !strings.HasSuffix(got, "Authorization=") {
			t.Errorf("must not send key: %s", got)
		}
	}
}
