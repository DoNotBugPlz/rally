package e2e

import (
	"strings"
	"testing"
)

func TestDispatchFromFileMovesBallToWorkerAndIsReadOnce(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	body := "assign: #12 #13\nRead `GLOSSARY.md`; $(rm -rf /) & 'x' \"y\" > z\n" +
		strings.Repeat("long message body. ", 200_000) + "\nend"
	r := lead.Send(t, "assign", "alice", body)
	mustOK(t, r, "assign")
	Contains(t, r.Out, "assign", "alice", "line alice: ball with worker (alice)")
	Contains(t, lead.OK(t, "status"), "line alice: ball with worker (alice)")

	got := alice.OK(t, "read")
	Contains(t, got, "assign", "from lead (lead)", "line alice: ball with you")
	if !strings.Contains(got, body) {
		t.Errorf("read body differed from sent body (sent %d bytes, got %d bytes)", len(body), len(got))
	}

	again := alice.OK(t, "read")
	Contains(t, again, "No new messages")
	NotContains(t, again, "assign: #12")
}

func TestRejectedLettersAreNotStoredAndDoNotMoveBall(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	lead.OK(t, "read")

	Fails(t, alice.Send(t, "assign", "", "worker assigning"), "assign can only be sent by a lead")
	Fails(t, lead.Send(t, "unknown", "alice", "bad type"), `unknown message type "unknown"`, "Valid types")
	Fails(t, lead.Send(t, "assign", "", "missing recipient"), "--to")
	Fails(t, lead.Send(t, "assign", "carol", "missing worker"), "carol is not in this round")
	Fails(t, lead.Send(t, "assign", "lead", "self"), "is not a worker")
	Fails(t, alice.Send(t, "deliver", "bob", "cross worker"), "workers can only send to the lead")

	st := lead.OK(t, "status")
	Contains(t, st, "line alice: ball with lead (lead)")
	NotContains(t, strings.Join(section(st, "Recent messages"), "\n"),
		"worker assigning", "bad type", "missing recipient", "missing worker", "self", "cross worker")
	Contains(t, alice.OK(t, "read"), "No new messages")
	Contains(t, lead.OK(t, "read"), "No new messages")
}

func TestEachJoinSpeaksForItself(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	if lead.Cred == alice.Cred || alice.Cred == bob.Cred || lead.Cred == bob.Cred {
		t.Fatalf("credentials must be unique: %s %s %s", lead.Cred, alice.Cred, bob.Cred)
	}
	lead.OK(t, "read")

	mustOK(t, lead.Send(t, "assign", "alice", "only for alice"), "assign")
	Contains(t, bob.OK(t, "read"), "No new messages")
	Contains(t, lead.OK(t, "read"), "No new messages")
	Contains(t, alice.OK(t, "read"), "only for alice")

	st := lead.OK(t, "status")
	Contains(t, st, "line alice: ball with worker (alice)", "line bob: ball with lead (lead)")

	bad := alice.Cred[:strings.LastIndex(alice.Cred, "/")] + "/0000"
	Fails(t, Run(t, "read", "--as", bad), "does not recognize this credential")
}
