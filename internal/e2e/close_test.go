package e2e

import (
	"strings"
	"testing"
	"time"
)

func statusAfterClose(t *testing.T, m *Member) {
	t.Helper()
	st := m.OK(t, "status")
	Contains(t, st, "closed")
	for _, p := range section(st, "Present:") {
		if strings.Contains(p, "(lead)") || strings.Contains(p, "(worker)") {
			t.Errorf("closed round should have no present members:\n%s", st)
		}
	}
	NotContains(t, st, "ball with")
}

func TestCloseClearsBallsAndReturnsEveryWait(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	alice.OK(t, "read")
	lead.OK(t, "read")

	waits := map[string]*Pending{"lead": lead.Start(t, "wait"), "alice": alice.Start(t, "wait"), "bob": bob.Start(t, "wait")}
	for _, p := range waits {
		p.StillRunning(t, 300*time.Millisecond)
	}

	r := lead.Run(t, "close")
	mustOK(t, r, "close")
	Contains(t, r.Out, "Closed round", "balls")

	for who, p := range waits {
		w := p.Wait(t)
		mustOK(t, w, who+" wait")
		if w.Took >= 10*time.Second {
			t.Errorf("%s wait should return on close, took %s", who, w.Took)
		}
		Contains(t, w.Out, "this round is closed")
		NotContains(t, w.Out, "ball with")
	}
	statusAfterClose(t, lead)
	statusAfterClose(t, alice)
}

func TestAfterClose(t *testing.T) {
	limit := 5 * time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, alice.Send(t, "deliver", "", "#12 done"), "deliver")

	Fails(t, alice.Run(t, "close"), "only the lead can close")
	mustOK(t, lead.Run(t, "close"), "close")

	Fails(t, Run(t, "join", "--link", lead.Link, "--name", "bob"), "closed")
	Fails(t, lead.Send(t, "assign", "alice", "after close"), "closed")
	Fails(t, alice.Send(t, "deliver", "", "after close"), "closed")
	Fails(t, alice.Run(t, "leave"), "closed")
	Fails(t, lead.Run(t, "leave", "--for", "alice"), "closed")
	Fails(t, lead.Run(t, "close"), "closed")

	for _, m := range []*Member{lead, alice} {
		w := m.Run(t, "wait")
		mustOK(t, w, m.Name+" wait")
		if w.Took >= limit {
			t.Errorf("wait after close should return immediately, took %s", w.Took)
		}
		Contains(t, w.Out, "this round is closed")
	}

	got := lead.OK(t, "read")
	Contains(t, got, "#12 done", "closed")
	NotContains(t, got, "ball with")
	Contains(t, alice.OK(t, "read"), "No new messages")
	statusAfterClose(t, lead)
	NotContains(t, lead.OK(t, "status"), "after close")
}

func TestCleanAfterClose(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, alice.Send(t, "deliver", "", "pre-close delivery"), "deliver")
	mustOK(t, lead.Run(t, "close"), "close")

	Contains(t, lead.OK(t, "clean", "--all"), "Deleted all messages in this round")
	Contains(t, lead.OK(t, "read"), "No new messages")
	NotContains(t, lead.OK(t, "status"), "pre-close delivery")
	statusAfterClose(t, lead)
}

func TestJoinThenClose(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	Join(t, lead.Link, "alice")
	mustOK(t, lead.Run(t, "close"), "close")
	statusAfterClose(t, lead)
}

func TestCloseThenJoin(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	mustOK(t, lead.Run(t, "close"), "close")
	Fails(t, Run(t, "join", "--link", lead.Link, "--name", "alice"), "closed")
	statusAfterClose(t, lead)
}

func TestJoinAndCloseAtOnce(t *testing.T) {
	s := StartServer(t)
	joined, refused := 0, 0
	for i := 0; i < 20; i++ {
		lead := OpenRound(t, s, "lead")
		var join, cl *Pending
		if i%2 == 0 {
			join = Start(t, "join", "--link", lead.Link, "--name", "alice")
			cl = lead.Start(t, "close")
		} else {
			cl = lead.Start(t, "close")
			join = Start(t, "join", "--link", lead.Link, "--name", "alice")
		}
		jr, cr := join.Wait(t), cl.Wait(t)
		mustOK(t, cr, "close")
		if jr.Code == 0 {
			joined++
		} else {
			Fails(t, jr, "closed")
			refused++
		}
		statusAfterClose(t, lead)
	}
	t.Logf("join first: %d, close first: %d", joined, refused)
}
