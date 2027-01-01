package e2e

import (
	"syscall"
	"testing"
	"time"
)

func TestWaitReturnsAtOnceForBallStillLettersThatArrivedBefore(t *testing.T) {
	limit := 3 * time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	for _, c := range []struct{ typ, to, body string }{
		{"announce", "", "suite started"},
		{"note", "alice", "scope updated"},
	} {
		mustOK(t, lead.Send(t, c.typ, c.to, c.body), c.typ)
		r := alice.Run(t, "wait")
		mustOK(t, r, "wait")
		if r.Took >= limit {
			t.Errorf("%s arrived before wait and should return immediately, took %s", c.typ, r.Took)
		}
		Contains(t, r.Out, "New mail", "1 unread message(s)")
		Contains(t, alice.OK(t, "read"), c.typ, c.body)

		r = alice.Run(t, "wait")
		if r.Took < limit {
			t.Errorf("wait after reading %s should block until %s, took %s", c.typ, limit, r.Took)
		}
		Contains(t, r.Out, "Timed out after")
	}
}

func TestWaitReturnsAtOnceForLettersThatArrivedBefore(t *testing.T) {
	limit := 3 * time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")

	for i := 0; i < 2; i++ {
		r := alice.Run(t, "wait")
		mustOK(t, r, "wait")
		if r.Took >= limit {
			t.Errorf("wait %d should return immediately, took %s", i+1, r.Took)
		}
		Contains(t, r.Out, "New mail", "1 unread message(s)")
	}

	Contains(t, alice.OK(t, "read"), "do #12")

	r := alice.Run(t, "wait")
	mustOK(t, r, "wait after read")
	if r.Took < limit {
		t.Errorf("expected full wait %s, took %s", limit, r.Took)
	}
	Contains(t, r.Out, "Timed out after")
}

func TestWaitFailsWhenServerUnreachable(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	s.Stop()

	r := alice.Run(t, "wait")
	Fails(t, r, "cannot reach server")
	NotContains(t, r.All(), "Timed out after")
}

func freeze(t *testing.T, s *Server) {
	t.Helper()
	if err := s.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatalf("failed to freeze server: %v", err)
	}
	t.Cleanup(func() { _ = s.cmd.Process.Signal(syscall.SIGCONT) })
}

func TestWaitFailsWhenServerNeverAnswers(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Minute))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	freeze(t, s)

	r := alice.Run(t, "wait", "--limit", "1s", "--margin", "1s", "--retry", "50ms")
	Fails(t, r, "waiting for server response")
	NotContains(t, r.All(), "Timed out after")
	if r.Took < 2*time.Second || r.Took >= 10*time.Second {
		t.Errorf("expected 3 attempts (~6s), took %s", r.Took)
	}
}

func TestPendingWaitFailsWhenServerStopsAnswering(t *testing.T) {
	limit, margin := 2*time.Second, time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	p := alice.Start(t, "wait", "--margin", margin.String())
	eventually(t, lead, "alice (worker) listening")
	freeze(t, s)

	r := p.Wait(t)
	Fails(t, r, "waiting for server response body", "server limit 2s")
	NotContains(t, r.All(), "Timed out after")
	if r.Took < limit+margin || r.Took >= limit+margin+5*time.Second {
		t.Errorf("expected error near %s, took %s", limit+margin, r.Took)
	}
}

func TestEmptyReturnAtLimitIsNotAnErrorEvenWithTinyMargin(t *testing.T) {
	limit := 2 * time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := alice.Run(t, "wait", "--margin", "500ms")
	mustOK(t, r, "timeout with small margin")
	Contains(t, r.Out, "Timed out after")
}

func TestPendingWaitFailsWhenServerStops(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Minute))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	p := alice.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")
	s.Stop()

	r := p.Wait(t)
	Fails(t, r, "server response")
	NotContains(t, r.All(), "Timed out after")
	if r.Took >= time.Minute {
		t.Errorf("expected immediate failure after server stop, took %s", r.Took)
	}
}
