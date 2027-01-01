package e2e

import (
	"strings"
	"testing"
)

const (
	ballLead  = "ball with lead (lead)"
	ballAlice = "ball with worker (alice)"
	ballBob   = "ball with worker (bob)"
)

func OneBall(t *testing.T, status, worker, holder string) {
	t.Helper()
	if n := strings.Count(status, "line "+worker+":"); n != 1 {
		t.Errorf("line %s should appear exactly once in status, got %d:\n%s", worker, n, status)
		return
	}
	Contains(t, status, "line "+worker+": "+holder)
}

func TestBallFollowsLetterTypeThroughAWholeLine(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	steps := []struct {
		from, to *Member
		typ      string
		ball     string
	}{
		{lead, alice, "assign", ballAlice},
		{alice, lead, "ask", ballLead},
		{lead, alice, "reply", ballAlice},
		{alice, lead, "deliver", ballLead},
		{lead, alice, "revise", ballAlice},
		{alice, lead, "deliver", ballLead},
		{lead, alice, "accept", ballAlice},
	}
	for _, st := range steps {
		to := ""
		if st.from == lead {
			to = st.to.Name
		}
		r := st.from.Send(t, st.typ, to, "body of "+st.typ)
		if r.Code != 0 {
			t.Fatalf("%s sending %s failed:\n%s", st.from.Name, st.typ, r)
		}
		Contains(t, r.Out, st.typ, st.to.Name, "line alice: "+st.ball)

		OneBall(t, lead.OK(t, "status"), "alice", st.ball)

		got := st.to.OK(t, "read")
		Contains(t, got, st.typ+" from "+st.from.Name, "body of "+st.typ, "line alice: ball with you")
	}
}

func TestNoteFromEitherSideLeavesBallWhereItIs(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := lead.Send(t, "note", "alice", "lead note 1")
	mustOK(t, r, "lead note 1")
	Contains(t, r.Out, "note", "alice", "line alice: ball with you")

	r = alice.Send(t, "note", "", "worker note 1")
	mustOK(t, r, "worker note 1")
	Contains(t, r.Out, "note", "lead", "line alice: "+ballLead)
	OneBall(t, lead.OK(t, "status"), "alice", ballLead)

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	r = lead.Send(t, "note", "alice", "lead note 2")
	mustOK(t, r, "lead note 2")
	Contains(t, r.Out, "line alice: "+ballAlice)

	r = alice.Send(t, "note", "", "worker note 2")
	mustOK(t, r, "worker note 2")
	Contains(t, r.Out, "line alice: ball with you")
	OneBall(t, lead.OK(t, "status"), "alice", ballAlice)

	got := alice.OK(t, "read")
	Contains(t, got, "note from lead (lead)", "lead note 1", "lead note 2", "line alice: ball with you")
	got = lead.OK(t, "read")
	Contains(t, got, "note from alice (worker)", "worker note 1", "worker note 2")
}
