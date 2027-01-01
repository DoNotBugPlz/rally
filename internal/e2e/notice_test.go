package e2e

import (
	"testing"
	"time"
)

func TestAnnounceReachesEveryPresentWorkerAndMovesNoBall(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	alice.OK(t, "read")

	waiting := bob.Start(t, "wait")
	waiting.StillRunning(t, 300*time.Millisecond)

	r := lead.Send(t, "announce", "", "running full suite: hold main")
	mustOK(t, r, "announce")
	Contains(t, r.Out, "announce", "everyone present", "alice", "bob")

	res := waiting.Wait(t)
	mustOK(t, res, "bob wait")
	Contains(t, res.Out, "New mail")

	st := lead.OK(t, "status")
	OneBall(t, st, "alice", ballAlice)
	OneBall(t, st, "bob", ballLead)

	for _, who := range []*Member{alice, bob} {
		Contains(t, who.OK(t, "read"), "announce from lead (lead)", "running full suite: hold main")
	}
	Contains(t, lead.OK(t, "read"), "No new messages")
	Contains(t, alice.OK(t, "read"), "No new messages")
	Contains(t, st, "lead -> everyone announce: running full suite: hold main")
}

func TestAnnounceIsNotDeliveredToThoseWhoJoinLater(t *testing.T) {
	s := StartServer(t, WithWaitLimit(300*time.Millisecond))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	mustOK(t, lead.Send(t, "announce", "", "first announce"), "announce 1")
	bob := Join(t, lead.Link, "bob")

	Contains(t, bob.OK(t, "read"), "No new messages")
	Contains(t, bob.Run(t, "wait").Out, "Timed out after")

	st := lead.OK(t, "status")
	Contains(t, st, "#2 announce: unread: alice\n")
	NotContains(t, st, "alice, bob", "read: bob", "unread: bob")

	mustOK(t, lead.Send(t, "announce", "", "second announce"), "announce 2")
	Contains(t, bob.OK(t, "read"), "announce from lead (lead)", "second announce")
	NotContains(t, bob.OK(t, "read"), "first announce")

	st = lead.OK(t, "status")
	Contains(t, st, "#2 announce: unread: alice\n", "#4 announce: read: bob; unread: alice\n")

	Contains(t, alice.OK(t, "read"), "first announce", "second announce")
	st = lead.OK(t, "status")
	Contains(t, st, "#2 announce: read: alice\n", "#4 announce: read: alice, bob\n")
}

func TestAnnounceRejectsToAndWorksWithNobodyElsePresent(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")

	r := lead.Send(t, "announce", "", "nobody else here")
	mustOK(t, r, "announce alone")
	Contains(t, r.Out, "no one else is present")

	alice := Join(t, lead.Link, "alice")
	Fails(t, lead.Send(t, "announce", "alice", "with to"), "announce", "--to")
	Contains(t, alice.OK(t, "read"), "No new messages")
}

func TestAnnounceStaysInItsOwnRound(t *testing.T) {
	s := StartServer(t)
	leadA := OpenRound(t, s, "lead")
	aliceA := Join(t, leadA.Link, "alice")
	leadB := OpenRound(t, s, "other-lead")
	aliceB := Join(t, leadB.Link, "alice")
	leadB.OK(t, "read")

	mustOK(t, leadA.Send(t, "announce", "", "round A only"), "announce A")
	Contains(t, aliceA.OK(t, "read"), "round A only")
	Contains(t, aliceB.OK(t, "read"), "No new messages")
	Contains(t, leadB.OK(t, "read"), "No new messages")
	NotContains(t, leadB.OK(t, "status"), "round A only")
}
