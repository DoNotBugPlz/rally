package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const replaced = "this session has been replaced"

func TestWorkerRejoinWithPresentNameTakesOverBallAndUnread(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	old := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	Contains(t, old.OK(t, "read"), "do #12")
	mustOK(t, lead.Send(t, "reply", "alice", "#12 use option B"), "reply")
	lead.OK(t, "read")

	leadWait := lead.Start(t, "wait")
	leadWait.StillRunning(t, 300*time.Millisecond)

	r := Run(t, "join", "--link", lead.Link, "--name", "alice")
	mustOK(t, r, "alice rejoin")
	Contains(t, r.Out, "You are a worker", "alice", "previous session for this name is now revoked", "line alice: ball with you")
	fresh := &Member{Name: "alice", Link: lead.Link, Cred: mustFind(t, credLine, r.Out)}
	if fresh.Cred == old.Cred {
		t.Fatalf("rejoin must issue a new credential")
	}

	w := leadWait.Wait(t)
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "New mail", "alice reconnected")
	Contains(t, lead.OK(t, "read"), "reconnected from alice (worker)")

	read := fresh.OK(t, "read")
	Contains(t, read, "1 new message(s):", "#12 use option B", "line alice: ball with you")
	NotContains(t, read, "do #12\n")

	st := lead.OK(t, "status")
	OneBall(t, st, "alice", ballAlice)
	if p := present(t, lead); strings.Count(strings.Join(p, "\n"), "alice (worker)") != 1 {
		t.Errorf("alice should be present exactly once:\n%s", st)
	}
}

func TestLateLeaveAndDeliveryFromReplacedSessionChangeNothing(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	old := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	fresh := Join(t, lead.Link, "alice")
	lead.OK(t, "read")
	before := lead.OK(t, "status")
	OneBall(t, before, "alice", ballAlice)

	Fails(t, old.Run(t, "leave"), replaced)
	Fails(t, old.Send(t, "deliver", "", "#12 done (stale)"), replaced)

	after := lead.OK(t, "status")
	OneBall(t, after, "alice", ballAlice)
	NotContains(t, after, "worker left", "(stale)")
	Contains(t, strings.Join(section(after, "Present:"), "\n"), "alice (worker)")
	if strings.Join(section(after, "Recent messages"), "\n") != strings.Join(section(before, "Recent messages"), "\n") {
		t.Errorf("rejected leave/deliver must not add messages:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	Contains(t, lead.OK(t, "read"), "No new messages")
	Contains(t, fresh.OK(t, "read"), "do #12", "line alice: ball with you")
}

func TestOldCredentialStaysDeadAfterLeaveAndRejoin(t *testing.T) {
	for _, byLead := range []bool{true, false} {
		s := StartServer(t)
		lead := OpenRound(t, s, "lead")
		old := Join(t, lead.Link, "alice")
		if byLead {
			mustOK(t, lead.Run(t, "leave", "--for", "alice"), "lead removes alice")
		} else {
			mustOK(t, old.Run(t, "leave"), "alice leaves")
		}
		Fails(t, old.Run(t, "status"), "this round", "no longer present")

		fresh := Join(t, lead.Link, "alice")
		for _, args := range [][]string{{"status"}, {"read"}, {"wait"}, {"leave"}} {
			Fails(t, old.Run(t, args[0], args[1:]...), replaced, "command not executed")
		}
		Fails(t, old.Send(t, "deliver", "", "stale delivery"), replaced)

		st := lead.OK(t, "status")
		Contains(t, strings.Join(section(st, "Present:"), "\n"), "alice (worker)")
		OneBall(t, st, "alice", ballLead)
		NotContains(t, st, "stale delivery")
		mustOK(t, fresh.Run(t, "status"), "fresh status")
	}
}

func TestConcurrentSameNameJoinsLeaveExactlyOneSession(t *testing.T) {
	s := StartServer(t)
	for i := 0; i < 10; i++ {
		lead := OpenRound(t, s, "lead")
		var creds []string
		for pair := 0; pair < 2; pair++ {
			a := Start(t, "join", "--link", lead.Link, "--name", "alice")
			b := Start(t, "join", "--link", lead.Link, "--name", "alice")
			for _, p := range []*Pending{a, b} {
				r := p.Wait(t)
				mustOK(t, r, "concurrent join")
				creds = append(creds, mustFind(t, credLine, r.Out))
			}
		}
		alive := 0
		for _, c := range creds {
			m := &Member{Name: "alice", Link: lead.Link, Cred: c}
			r := m.Run(t, "status")
			if r.Code == 0 {
				alive++
				continue
			}
			Contains(t, r.All(), replaced)
		}
		if alive != 1 {
			t.Errorf("round %d: expected exactly 1 valid credential, got %d", i+1, alive)
		}
		st := lead.OK(t, "status")
		if n := strings.Count(strings.Join(section(st, "Present:"), "\n"), "alice (worker)"); n != 1 {
			t.Errorf("round %d: expected alice present once, got %d:\n%s", i+1, n, st)
		}
		OneBall(t, st, "alice", ballLead)
		if n := strings.Count(st, ": ball with "); n != 1 {
			t.Errorf("round %d: expected 1 ball line, got %d:\n%s", i+1, n, st)
		}
	}
}

func TestLeadRejoinStaysLeadBallsStay(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	old := OpenRound(t, s, "lead")
	alice := Join(t, old.Link, "alice")
	bob := Join(t, old.Link, "bob")
	mustOK(t, old.Send(t, "assign", "alice", "do #12"), "assign alice")
	mustOK(t, old.Send(t, "assign", "bob", "do #13"), "assign bob")
	mustOK(t, bob.Send(t, "deliver", "", "#13 done"), "bob deliver")
	Contains(t, old.OK(t, "read"), "#13 done")
	before := section(old.OK(t, "status"), "Lines")

	oldWait := old.Start(t, "wait")
	eventually(t, old, "lead (lead) listening")

	r := Run(t, "join", "--link", old.Link, "--name", "lead")
	mustOK(t, r, "lead rejoin")
	Contains(t, r.Out, "You are the lead", "lead", "previous session for this name is now revoked",
		"line alice: ball with worker (alice)", "line bob: ball with you")
	NotContains(t, r.Out, "You are a worker")
	fresh := &Member{Name: "lead", Link: old.Link, Cred: mustFind(t, credLine, r.Out)}

	w := oldWait.Wait(t)
	Contains(t, w.All(), replaced, "Do not wait again.")

	st := fresh.OK(t, "status")
	if after := section(st, "Lines"); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("balls should not change on lead rejoin:\nbefore: %v\nafter: %v", before, after)
	}
	Contains(t, strings.Join(section(st, "Present:"), "\n"), "lead (lead)")
	if n := strings.Count(st, "(lead)"); n != 2 { // "lead (lead)" in Present and "ball with lead (lead)"
		t.Logf("status:\n%s", st)
	}

	Contains(t, fresh.OK(t, "read"), "No new messages")
	mustOK(t, alice.Send(t, "ask", "", "option A or B?"), "alice ask")
	Contains(t, fresh.OK(t, "read"), "1 new message(s):", "option A or B?")

	Fails(t, old.Send(t, "reply", "alice", "B"), replaced)
	Fails(t, old.Run(t, "leave", "--for", "bob"), replaced)
	Fails(t, old.Run(t, "close"), replaced)
	Fails(t, old.Run(t, "clean", "--all"), replaced)
	st = fresh.OK(t, "status")
	Contains(t, strings.Join(section(st, "Present:"), "\n"), "bob (worker)")
	OneBall(t, st, "alice", ballLead)

	mustOK(t, fresh.Send(t, "reply", "alice", "B"), "fresh reply")
	Contains(t, fresh.OK(t, "status"), "line alice: "+ballAlice)
	mustOK(t, fresh.Run(t, "close"), "fresh close")
}

func TestLeadRejoinBeforeAnyWorker(t *testing.T) {
	s := StartServer(t)
	old := OpenRound(t, s, "lead")
	r := Run(t, "join", "--link", old.Link, "--name", "lead")
	mustOK(t, r, "lead rejoin")
	Contains(t, r.Out, "You are the lead", "No lines yet")
	Fails(t, old.Run(t, "status"), replaced)
	fresh := &Member{Name: "lead", Link: old.Link, Cred: mustFind(t, credLine, r.Out)}
	Join(t, old.Link, "alice")
	mustOK(t, fresh.Send(t, "assign", "alice", "do #12"), "assign")
}

func bodyFile(t *testing.T, body string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestReplacedSessionIsRefusedAndItsWaitReturns(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	old := Join(t, lead.Link, "alice")

	oldWait := old.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")

	fresh := Join(t, lead.Link, "alice")
	w := oldWait.Wait(t)
	Contains(t, w.All(), replaced, "Do not wait again.")
	if w.Code != 0 {
		t.Errorf("replaced wait should exit 0:\n%s", w)
	}
	Contains(t, lead.OK(t, "status"), "alice (worker) not listening")

	body := bodyFile(t, "deliver #12")
	for _, args := range [][]string{
		{"read"}, {"status"}, {"wait"}, {"leave"},
		{"send", "--type", "deliver", "--body-file", body},
	} {
		Fails(t, old.Run(t, args[0], args[1:]...), replaced, "command not executed")
	}
	mustOK(t, fresh.Run(t, "status"), "fresh status")
}
