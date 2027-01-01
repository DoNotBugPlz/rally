package e2e

import "testing"

func TestStatusShowsEachMembersReadPosition(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	lead.OK(t, "read")

	st := lead.OK(t, "status")
	Contains(t, st, "lead: read through #2", "alice: nothing read yet", "bob: nothing read yet")
	NotContains(t, st, "1 unread", "2 unread")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	mustOK(t, lead.Send(t, "announce", "", "suite started"), "announce")
	st = lead.OK(t, "status")
	Contains(t, st, "lead: read through #2", "alice: nothing read yet, 2 unread", "bob: nothing read yet, 1 unread")

	mustOK(t, alice.Run(t, "wait"), "wait does not advance cursor")
	Contains(t, lead.OK(t, "status"), "alice: nothing read yet, 2 unread")

	alice.OK(t, "read")
	st = lead.OK(t, "status")
	Contains(t, st, "alice: read through #4", "bob: nothing read yet, 1 unread")
	NotContains(t, st, "alice: read through #4,")

	bob.OK(t, "read")
	mustOK(t, alice.Send(t, "deliver", "", "#12 done"), "deliver")
	st = lead.OK(t, "status")
	Contains(t, st, "lead: read through #2, 1 unread", "bob: read through #4")

	lead.OK(t, "read")
	st = lead.OK(t, "status")
	Contains(t, st, "lead: read through #5", "alice: read through #4", "bob: read through #4")
	NotContains(t, st, "nothing read yet")

	st = alice.OK(t, "status")
	Contains(t, st, "alice: read through #4")
	NotContains(t, st, "lead: read through", "bob: read through")
}
