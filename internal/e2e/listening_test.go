package e2e

import (
	"strings"
	"testing"
	"time"
)

func eventually(t *testing.T, m *Member, want ...string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := m.OK(t, "status")
		ok := true
		for _, w := range want {
			if !strings.Contains(st, w) {
				ok = false
			}
		}
		if ok {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("status did not contain %q within 10s:\n%s", want, st)
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestStatusShowsWhoIsListening(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Minute))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Join(t, lead.Link, "bob")

	Contains(t, lead.OK(t, "status"), "alice (worker) not listening", "bob (worker) not listening", "lead (lead) not listening")

	p := alice.Start(t, "wait")
	st := eventually(t, lead, "alice (worker) listening")
	Contains(t, st, "bob (worker) not listening", "lead (lead) not listening")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	mustOK(t, p.Wait(t), "alice wait")
	Contains(t, lead.OK(t, "status"), "alice (worker) not listening")
}

func TestOneMemberCanHoldSeveralWaits(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Minute))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	first := alice.Start(t, "wait")
	second := alice.Start(t, "wait")
	first.StillRunning(t, 300*time.Millisecond)
	second.StillRunning(t, 0)
	eventually(t, lead, "alice (worker) listening")

	kill(t, first)
	time.Sleep(300 * time.Millisecond)
	Contains(t, lead.OK(t, "status"), "alice (worker) listening")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	r := second.Wait(t)
	mustOK(t, r, "remaining wait")
	Contains(t, r.Out, "New mail")
	eventually(t, lead, "alice (worker) not listening")
}

func TestSendEchoSaysWhetherRecipientIsListening(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Minute))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := lead.Send(t, "assign", "alice", "do #12")
	mustOK(t, r, "assign")
	Contains(t, r.Out, "alice is currently not listening")

	alice.OK(t, "read")
	p := alice.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")
	r = lead.Send(t, "assign", "alice", "do #13")
	mustOK(t, r, "assign 2")
	Contains(t, r.Out, "alice is currently listening")
	NotContains(t, r.Out, "not listening")
	p.Wait(t)

	r = alice.Send(t, "deliver", "", "#12 done")
	Contains(t, r.Out, "lead is currently not listening")
	lead.OK(t, "read")
	lw := lead.Start(t, "wait")
	eventually(t, lead, "lead (lead) listening")
	r = alice.Send(t, "deliver", "", "#13 done")
	Contains(t, r.Out, "lead is currently listening")
	lw.Wait(t)
}

func TestWaitReturnSaysWhoHoldsBallWithoutListening(t *testing.T) {
	s := StartServer(t, WithWaitLimit(3*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")

	r := lead.Run(t, "wait")
	mustOK(t, r, "lead wait")
	Contains(t, r.Out, "Timed out after", "status: holding ball but not listening: alice (line alice)")
	NotContains(t, r.Out, "lead (line")

	alice.OK(t, "read")
	aw := alice.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")
	p := lead.Start(t, "wait")
	mustOK(t, bob.Send(t, "deliver", "", "#13 done"), "deliver")
	r = p.Wait(t)
	Contains(t, r.Out, "New mail", "status: everyone holding a ball is listening.")
	aw.Wait(t)

	r = bob.Run(t, "wait")
	Contains(t, r.Out, "status: holding ball but not listening:", "lead (line bob)")
}

func TestAnnounceEchoSaysWhoIsListening(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Minute))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Join(t, lead.Link, "bob")

	p := alice.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")
	r := lead.Send(t, "announce", "", "full test started")
	mustOK(t, r, "announce")
	Contains(t, r.Out, "alice is currently listening; bob is currently not listening.")
	mustOK(t, p.Wait(t), "alice wait")
}

func kill(t *testing.T, p *Pending) {
	t.Helper()
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatalf("failed to kill %v: %v", p.cmd.Args, err)
	}
	p.Wait(t)
}
