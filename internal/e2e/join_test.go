package e2e

import "testing"

func TestJoinCreatesLineWithBallAtLead(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")

	r := Run(t, "join", "--link", lead.Link, "--name", "alice")
	if r.Code != 0 {
		t.Fatalf("join failed:\n%s", r)
	}
	Contains(t, r.Out, "You are a worker", "alice", "line alice: ball with lead (lead)")

	st := lead.OK(t, "status")
	Contains(t, st, "lead (lead)", "alice (worker)", "line alice: ball with lead (lead)")
	NotContains(t, st, "line alice: ball with worker")
}

func TestJoinWithTakenNameReplacesOldSession(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := Run(t, "join", "--link", lead.Link, "--name", "alice")
	mustOK(t, r, "alice rejoin")
	Contains(t, r.Out, "You are a worker")
	Fails(t, alice.Run(t, "status"), replaced)

	r = Run(t, "join", "--link", lead.Link, "--name", "lead")
	mustOK(t, r, "lead rejoin")
	Contains(t, r.Out, "You are the lead")
	Fails(t, lead.Run(t, "status"), replaced)
}

func TestJoinRejectsUnknownRound(t *testing.T) {
	s := StartServer(t)
	l := s.URL + "/rounds/nosuchround"
	Fails(t, Run(t, "join", "--link", l, "--name", "bob"), "round not found")
}

// Unicode member names (including CJK characters) continue to work cleanly.
func TestJoinSupportsUnicodeNames(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "队长")
	worker := Join(t, lead.Link, "小甲")
	mustOK(t, lead.Send(t, "assign", "小甲", "完成任务 #1"), "assign unicode")
	Contains(t, worker.OK(t, "read"), "assign from 队长 (lead)", "完成任务 #1")
	Contains(t, lead.OK(t, "status"), "队长 (lead)", "小甲 (worker)", "line 小甲: ball with worker (小甲)")
}
