package e2e

import "testing"

func TestStatusAfterCloseShowsEachMembersReadPosition(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	mustOK(t, lead.Send(t, "announce", "", "closing"), "announce")
	alice.OK(t, "read")
	mustOK(t, bob.Run(t, "leave"), "bob leave")
	mustOK(t, lead.Run(t, "close"), "close")

	st := lead.OK(t, "status")
	Contains(t, st, "lead: read through #2, 1 unread", "alice: read through #4", "bob: nothing read yet, 1 unread")
}
