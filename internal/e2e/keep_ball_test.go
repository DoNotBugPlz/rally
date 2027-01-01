package e2e

import "testing"

func TestKeepBallDoesNotMoveBallButLetterIsDelivered(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := lead.Send(t, "assign", "alice", "batch 1: do #12", "--keep-ball")
	if r.Code != 0 {
		t.Fatalf("assign with --keep-ball failed:\n%s", r)
	}
	Contains(t, r.Out, "assign", "alice", "Ball kept.", "line alice: ball with you")
	OneBall(t, lead.OK(t, "status"), "alice", ballLead)

	got := alice.OK(t, "read")
	Contains(t, got, "assign from lead (lead)", "batch 1: do #12", "line alice: ball with lead (lead)")
	NotContains(t, got, "ball with you")

	r = lead.Send(t, "assign", "alice", "batch 2: do #13")
	if r.Code != 0 {
		t.Fatalf("assign failed:\n%s", r)
	}
	NotContains(t, r.Out, "Ball kept.")
	OneBall(t, lead.OK(t, "status"), "alice", ballAlice)
}

func TestKeepBallIsABareSwitch(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := lead.Send(t, "assign", "alice", "do #12", "--keep-ball", "false")
	if r.Code != 2 {
		t.Errorf("expected exit 2 for extra arg:\n%s", r)
	}
	Contains(t, r.All(), "unexpected arguments")
	OneBall(t, lead.OK(t, "status"), "alice", ballLead)
	Contains(t, alice.OK(t, "read"), "No new messages")
}

func TestKeepBallWorksForEverySenderAndIsHarmlessOnNote(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	mustOK(t, alice.Send(t, "deliver", "", "#12 mostly done", "--keep-ball"), "deliver keep-ball")
	OneBall(t, lead.OK(t, "status"), "alice", ballAlice)

	mustOK(t, alice.Send(t, "deliver", "", "#12 finished"), "deliver")
	OneBall(t, lead.OK(t, "status"), "alice", ballLead)

	mustOK(t, lead.Send(t, "reply", "alice", "sounds good", "--keep-ball"), "reply keep-ball")
	OneBall(t, lead.OK(t, "status"), "alice", ballLead)

	mustOK(t, lead.Send(t, "note", "alice", "fyi", "--keep-ball"), "note keep-ball")
	OneBall(t, lead.OK(t, "status"), "alice", ballLead)
	Contains(t, alice.OK(t, "read"), "sounds good", "fyi")
}
