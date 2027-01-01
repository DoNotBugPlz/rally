package e2e

import (
	"strings"
	"testing"
)

func TestUrgentLettersTravelLikeAnyOther(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	send := func(who *Member, typ, to, body string) string {
		t.Helper()
		r := who.Send(t, typ, to, body)
		if r.Code != 0 {
			t.Fatalf("%s sending %s failed:\n%s", who.Name, typ, r)
		}
		return r.Out
	}

	if got, want := send(lead, "assign", "alice", "normal task"), "Sent assign (#2) to alice.\nalice is currently not listening.\nline alice: ball with worker (alice)\n"; got != want {
		t.Errorf("unexpected echo:\n%q\n%q", got, want)
	}
	if got, want := send(alice, "ask", "", "URGENT how to handle this?"), "Sent ask (#3) to lead.\nlead is currently not listening.\nline alice: ball with lead (lead)\n"; got != want {
		t.Errorf("unexpected urgent ask echo:\n%q\n%q", got, want)
	}
	if got, want := send(lead, "note", "alice", "URGENT"), "Sent note (#4) to alice.\nalice is currently not listening.\nline alice: ball with you\n"; got != want {
		t.Errorf("unexpected urgent note echo:\n%q\n%q", got, want)
	}
	if got, want := send(lead, "announce", "", "URGENT stop all work"), "Sent announce (#5) to everyone present: alice. Balls unchanged.\nalice is currently not listening.\n"; got != want {
		t.Errorf("unexpected urgent announce echo:\n%q\n%q", got, want)
	}
	if got, want := send(lead, "reply", "alice", "URGENT: use option 2"), "Sent reply (#6) to alice.\nalice is currently not listening.\nline alice: ball with worker (alice)\n"; got != want {
		t.Errorf("unexpected urgent reply echo:\n%q\n%q", got, want)
	}
	OneBall(t, lead.OK(t, "status"), "alice", ballAlice)

	got := alice.OK(t, "read")
	last := -1
	for _, want := range []string{"#2 assign from lead (lead)", "#4 note from lead (lead)", "#5 announce from lead (lead)", "#6 reply from lead (lead)"} {
		i := strings.Index(got, want)
		if i < 0 || i < last {
			t.Fatalf("messages should stay in chronological order, missing/out-of-order %q:\n%s", want, got)
		}
		last = i
	}
	Contains(t, got, "URGENT stop all work", "URGENT: use option 2")
	NotContains(t, got, "PRIORITY")
	Contains(t, lead.OK(t, "read"), "ask from alice (worker)", "URGENT how to handle this?")
}
