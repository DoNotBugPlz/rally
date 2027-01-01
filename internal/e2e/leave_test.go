package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func section(status, head string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(status, "\n") {
		switch {
		case strings.HasPrefix(l, head):
			in = true
		case in && strings.HasPrefix(l, "  "):
			out = append(out, strings.TrimSpace(l))
		case in:
			return out
		}
	}
	return out
}

func present(t *testing.T, m *Member) []string {
	t.Helper()
	return section(m.OK(t, "status"), "Present:")
}

func lineCount(status, worker string) int {
	n := 0
	for _, l := range section(status, "Lines") {
		if strings.HasPrefix(l, "line "+worker+":") {
			n++
		}
	}
	return n
}

func mustOK(t *testing.T, r Result, what string) {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("%s failed:\n%s", what, r)
	}
}

func TestWorkerLeavesBallBackToLead(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	lead.OK(t, "read")

	leadWait := lead.Start(t, "wait")
	leadWait.StillRunning(t, 300*time.Millisecond)

	r := alice.Run(t, "leave")
	mustOK(t, r, "leave")
	Contains(t, r.Out, "You have left this round", "line alice: ball with lead (lead)")

	w := leadWait.Wait(t)
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "alice left", "line alice: ball with you")
	Contains(t, lead.OK(t, "read"), "left from alice (worker)")

	st := lead.OK(t, "status")
	Contains(t, st, "line alice: ball with lead (lead)", "worker left")
	for _, p := range section(st, "Present:") {
		if strings.HasPrefix(p, "alice") {
			t.Errorf("alice should not be present after leaving:\n%s", st)
		}
	}

	Fails(t, lead.Send(t, "assign", "alice", "do #13"), "alice", "has left")
	Contains(t, lead.OK(t, "status"), "line alice: ball with lead (lead)")
}

func TestLeadLeavesForWorker(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	alice.OK(t, "read")

	aliceWait := alice.Start(t, "wait")
	aliceWait.StillRunning(t, 300*time.Millisecond)

	r := lead.Run(t, "leave", "--for", "alice")
	mustOK(t, r, "lead removes alice")
	Contains(t, r.Out, "Removed alice", "line alice: ball with you")

	w := aliceWait.Wait(t)
	mustOK(t, w, "alice wait")
	if w.Took >= 10*time.Second {
		t.Errorf("wait should return immediately on removal, took %s", w.Took)
	}
	Contains(t, w.Out, "removed from this round by the lead (lead)", "Do not wait again.")

	for _, cmd := range [][]string{{"read"}, {"wait"}, {"status"}, {"leave"}} {
		Fails(t, alice.Run(t, cmd[0], cmd[1:]...), "removed from this round by the lead (lead)")
	}
	Fails(t, alice.Send(t, "deliver", "", "late delivery"), "removed from this round by the lead (lead)")
	Contains(t, lead.OK(t, "status"), "line alice: ball with lead (lead) (worker left)")

	again := Join(t, lead.Link, "alice")
	Contains(t, again.OK(t, "status"), "line alice: ball with lead (lead)")
}

func TestLeaveRejections(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")

	Fails(t, lead.Run(t, "leave"), "--for", "rally close")
	Fails(t, lead.Run(t, "leave", "--for", "carol"), "carol is not in this round")
	Fails(t, lead.Run(t, "leave", "--for", "lead"), "is not a worker")
	Fails(t, alice.Run(t, "leave", "--for", "bob"), "workers can only leave for themselves")
	mustOK(t, bob.Run(t, "leave"), "bob leave")
	Fails(t, lead.Run(t, "leave", "--for", "bob"), "bob has already left")
	Contains(t, section(lead.OK(t, "status"), "Present:")[1], "alice (worker)")
}

func TestRejoinAfterLeavingReturnsToSameLine(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12 unread"), "assign")
	mustOK(t, alice.Run(t, "leave"), "alice leave")
	lead.OK(t, "read")

	st := lead.OK(t, "status")
	Contains(t, st, "line alice: ball with lead (lead) (worker left)")
	if n := lineCount(st, "alice"); n != 1 {
		t.Errorf("expected 1 line for alice after leaving, got %d:\n%s", n, st)
	}

	leadWait := lead.Start(t, "wait")
	leadWait.StillRunning(t, 300*time.Millisecond)
	r := Run(t, "join", "--link", lead.Link, "--name", "alice")
	mustOK(t, r, "alice rejoin")
	Contains(t, r.Out, "Rejoined round", "line alice: ball with lead (lead)")
	NotContains(t, r.Out, "worker left")
	back := &Member{Name: "alice", Link: lead.Link, Cred: mustFind(t, credLine, r.Out)}

	w := leadWait.Wait(t)
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "alice joined", "line alice: ball with you")

	st = lead.OK(t, "status")
	Contains(t, strings.Join(section(st, "Present:"), "\n"), "alice (worker)")
	Contains(t, st, "line alice: ball with lead (lead)")
	NotContains(t, st, "worker left")
	if n := lineCount(st, "alice"); n != 1 {
		t.Errorf("expected 1 line for alice after rejoin, got %d:\n%s", n, st)
	}
	Contains(t, back.OK(t, "read"), "do #12 unread")
}

func statusAfterLeave(t *testing.T, lead *Member) {
	t.Helper()
	st := lead.OK(t, "status")
	for _, p := range section(st, "Present:") {
		if strings.HasPrefix(p, "alice") {
			t.Errorf("alice should not be present:\n%s", st)
		}
	}
	if n := lineCount(st, "alice"); n != 1 {
		t.Errorf("expected 1 line for alice, got %d:\n%s", n, st)
	}
	Contains(t, st, "line alice: ball with lead (lead) (worker left)")
}

func statusAfterRejoin(t *testing.T, lead *Member) {
	t.Helper()
	st := lead.OK(t, "status")
	Contains(t, strings.Join(section(st, "Present:"), "\n"), "alice (worker)")
	if n := lineCount(st, "alice"); n != 1 {
		t.Errorf("expected 1 line for alice after rejoin, got %d:\n%s", n, st)
	}
	Contains(t, st, "line alice: ball with lead (lead)")
	NotContains(t, st, "line alice: ball with worker", "worker left")
}

func TestDispatchThenLeave(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	Contains(t, lead.OK(t, "status"), "line alice: ball with worker (alice)")
	mustOK(t, alice.Run(t, "leave"), "alice leave")
	statusAfterLeave(t, lead)

	Join(t, lead.Link, "alice")
	statusAfterRejoin(t, lead)
}

func TestLeaveThenDispatch(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	mustOK(t, alice.Run(t, "leave"), "alice leave")
	Fails(t, lead.Send(t, "assign", "alice", "do #12"), "alice has left")
	statusAfterLeave(t, lead)

	Join(t, lead.Link, "alice")
	statusAfterRejoin(t, lead)
}

func TestDispatchAndLeaveAtOnce(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	f := filepath.Join(t.TempDir(), "d.md")
	if err := os.WriteFile(f, []byte("do #12"), 0o600); err != nil {
		t.Fatal(err)
	}

	accepted, refused := 0, 0
	for i := 0; i < 20; i++ {
		var send, leave *Pending
		if i%2 == 0 {
			send = lead.Start(t, "send", "--type", "assign", "--to", "alice", "--body-file", f)
			leave = alice.Start(t, "leave")
		} else {
			leave = alice.Start(t, "leave")
			send = lead.Start(t, "send", "--type", "assign", "--to", "alice", "--body-file", f)
		}
		sr, lr := send.Wait(t), leave.Wait(t)
		mustOK(t, lr, "alice leave")
		if sr.Code == 0 {
			accepted++
		} else {
			Fails(t, sr, "alice has left")
			refused++
		}
		statusAfterLeave(t, lead)
		alice = Join(t, lead.Link, "alice")
		statusAfterRejoin(t, lead)
	}
	t.Logf("assign first: %d, leave first: %d", accepted, refused)
}

func TestSilentlyGoneStaysPresentBallStays(t *testing.T) {
	limit := time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	lead.OK(t, "read")

	w := lead.Run(t, "wait")
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "Timed out after")

	st := lead.OK(t, "status")
	Contains(t, strings.Join(section(st, "Present:"), "\n"), "alice (worker)")
	Contains(t, st, "line alice: ball with worker (alice)")
	NotContains(t, st, "worker left")
}

func TestComingAndGoingReachLeadLikeLetters(t *testing.T) {
	limit := 2 * time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, alice.Run(t, "leave"), "alice leave")

	w := lead.Run(t, "wait")
	mustOK(t, w, "lead wait")
	if w.Took >= limit {
		t.Errorf("presence events between waits should return immediately, took %s", w.Took)
	}
	Contains(t, w.Out, "New mail", "2 unread message(s)", "alice joined", "alice left")

	got := lead.OK(t, "read")
	Contains(t, got, "joined from alice (worker)", "left from alice (worker)")
	Contains(t, lead.OK(t, "read"), "No new messages")

	again := lead.Run(t, "wait")
	mustOK(t, again, "wait after reading")
	if again.Took < limit {
		t.Errorf("expected full wait %s, got %s", limit, again.Took)
	}
	Contains(t, again.Out, "Timed out after")
}

func TestLeadWaitReturnsWhenSomeoneJoins(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	leadWait := lead.Start(t, "wait")
	leadWait.StillRunning(t, 300*time.Millisecond)

	Join(t, lead.Link, "alice")
	w := leadWait.Wait(t)
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "alice joined", "line alice: ball with you")
}

func TestWorkerWaitIgnoresOthersComingAndGoing(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	aliceWait := alice.Start(t, "wait")
	aliceWait.StillRunning(t, 300*time.Millisecond)
	bob := Join(t, lead.Link, "bob")
	mustOK(t, bob.Run(t, "leave"), "bob leave")
	Join(t, lead.Link, "carol")
	mustOK(t, lead.Run(t, "leave", "--for", "carol"), "lead removes carol")
	aliceWait.StillRunning(t, time.Second)
}
