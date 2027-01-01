package e2e

import "testing"

type rejectScene struct {
	lead, alice, bob *Member
}

func newRejectScene(t *testing.T) *rejectScene {
	t.Helper()
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	return &rejectScene{lead, alice, bob}
}

func (sc *rejectScene) unchanged(t *testing.T) {
	t.Helper()
	st := sc.lead.OK(t, "status")
	OneBall(t, st, "alice", ballAlice)
	OneBall(t, st, "bob", ballLead)
	Contains(t, st, "#3 ")
	NotContains(t, st, "#4 ")
	Contains(t, sc.bob.OK(t, "read"), "No new messages")
	Contains(t, sc.lead.OK(t, "read"), "No new messages")
}

func TestUnknownLetterTypesAreRejected(t *testing.T) {
	sc := newRejectScene(t)
	for _, typ := range []string{"dispatch", "delivery", "notice", "merge", "reject", "URGENT"} {
		Fails(t, sc.lead.Send(t, typ, "alice", "x"), `unknown message type "`+typ+`"`,
			"assign, reply, revise, accept, announce, ask, deliver, note")
		Fails(t, sc.alice.Send(t, typ, "", "x"), `unknown message type "`+typ+`"`)
		sc.unchanged(t)
	}
}

func TestLetterTypesOfTheOtherRoleAreRejected(t *testing.T) {
	sc := newRejectScene(t)
	for _, typ := range []string{"assign", "reply", "revise", "accept", "announce"} {
		Fails(t, sc.alice.Send(t, typ, "", "worker cannot send"), typ+" can only be sent by a lead", "you are a worker")
		sc.unchanged(t)
	}
	for _, typ := range []string{"ask", "deliver"} {
		Fails(t, sc.lead.Send(t, typ, "alice", "lead cannot send"), typ+" can only be sent by a worker", "you are a lead")
		sc.unchanged(t)
	}
}

func TestLettersToTheWrongRecipientAreRejected(t *testing.T) {
	sc := newRejectScene(t)

	for _, typ := range []string{"assign", "reply", "revise", "accept", "note"} {
		Fails(t, sc.lead.Send(t, typ, "carol", "missing"), "carol is not in this round")
		Fails(t, sc.lead.Send(t, typ, "lead", "self"), "is not a worker")
		Fails(t, sc.lead.Send(t, typ, "", "no to"), "--to")
		sc.unchanged(t)
	}
	Fails(t, sc.lead.Send(t, "announce", "alice", "announce with to"), "announce", "--to")
	sc.unchanged(t)

	for _, typ := range []string{"ask", "deliver", "note"} {
		Fails(t, sc.alice.Send(t, typ, "bob", "other worker"), "workers can only send to the lead")
		Fails(t, sc.alice.Send(t, typ, "carol", "missing"), "workers can only send to the lead")
		sc.unchanged(t)
	}

	r := sc.alice.Send(t, "ask", "", "which approach?")
	mustOK(t, r, "ask")
	Contains(t, r.Out, "ask (#4)")
}
