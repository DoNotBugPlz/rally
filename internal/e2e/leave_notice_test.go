package e2e

import (
	"strings"
	"testing"
)

func TestAnnounceSkipsWorkerWhoLeft(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	mustOK(t, alice.Run(t, "leave"), "alice leave")

	r := lead.Send(t, "announce", "", "announce after alice left")
	mustOK(t, r, "announce")
	Contains(t, r.Out, "everyone present: bob.")
	Contains(t, bob.OK(t, "read"), "announce after alice left")

	back := Join(t, lead.Link, "alice")
	got := back.OK(t, "read")
	Contains(t, got, "No new messages")
	NotContains(t, got, "announce after alice left")
	for _, l := range section(lead.OK(t, "status"), "Read cursors:") {
		if strings.HasPrefix(l, "alice:") && strings.Contains(l, "unread") {
			t.Errorf("announcement sent while alice was away should not count as unread: %s", l)
		}
	}
}

func TestEveryLetterTypeRefusedAfterClose(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Run(t, "close"), "close")

	for _, typ := range []string{"assign", "reply", "revise", "accept", "note"} {
		Fails(t, lead.Send(t, typ, "alice", "after close "+typ), "closed")
	}
	Fails(t, lead.Send(t, "announce", "", "after close announce"), "closed")
	for _, typ := range []string{"ask", "deliver", "note"} {
		Fails(t, alice.Send(t, typ, "", "after close "+typ), "closed")
	}
	NotContains(t, lead.OK(t, "status"), "after close")
	Contains(t, alice.OK(t, "read"), "No new messages")
}
