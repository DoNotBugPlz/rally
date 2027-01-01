package e2e

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var roundInLink = regexp.MustCompile(`/rounds/([0-9a-f]+)`)

func roundID(t *testing.T, link string) string {
	t.Helper()
	return mustFind(t, roundInLink, link)
}

func TestRoundsOnOneServerDoNotMix(t *testing.T) {
	s := StartServer(t)
	leadA := OpenRound(t, s, "lead")
	leadB := OpenRound(t, s, "lead")
	if leadA.Link == leadB.Link {
		t.Fatalf("two rounds should have different links: %s", leadA.Link)
	}
	aliceA := Join(t, leadA.Link, "alice")
	aliceB := Join(t, leadB.Link, "alice")
	Join(t, leadA.Link, "bob")
	Join(t, leadB.Link, "carol")
	leadA.OK(t, "read")
	leadB.OK(t, "read")

	stA, stB := leadA.OK(t, "status"), leadB.OK(t, "status")
	Contains(t, stA, "Round "+roundID(t, leadA.Link), "alice (worker)", "bob (worker)")
	NotContains(t, stA, roundID(t, leadB.Link), "carol")
	Contains(t, stB, "Round "+roundID(t, leadB.Link), "alice (worker)", "carol (worker)")
	NotContains(t, stB, roundID(t, leadA.Link), "bob")

	waitB := aliceB.Start(t, "wait")
	waitB.StillRunning(t, 300*time.Millisecond)

	mustOK(t, leadA.Send(t, "assign", "alice", "round A task: #12"), "assign A")
	waitB.StillRunning(t, 800*time.Millisecond)
	Contains(t, aliceB.OK(t, "read"), "No new messages")
	NotContains(t, aliceB.OK(t, "status"), "round A task")
	Contains(t, aliceA.OK(t, "read"), "round A task: #12")

	stA, stB = leadA.OK(t, "status"), leadB.OK(t, "status")
	Contains(t, stA, "line alice: ball with worker (alice)", "line bob: ball with lead (lead)", "round A task")
	Contains(t, stB, "line alice: ball with lead (lead)", "line carol: ball with lead (lead)")
	NotContains(t, stB, "round A task")

	mustOK(t, aliceB.Send(t, "deliver", "", "round B delivery"), "deliver B")
	Contains(t, leadB.OK(t, "read"), "round B delivery")
	Contains(t, leadA.OK(t, "read"), "No new messages")
	Contains(t, leadA.OK(t, "status"), "line alice: ball with worker (alice)")
	Contains(t, leadB.OK(t, "status"), "line alice: ball with lead (lead)")

	if r := waitB.Wait(t); r.Code != 0 {
		t.Errorf("waitB should succeed:\n%s", r)
	} else {
		Contains(t, r.Out, "Timed out after")
	}
}

func TestCleanStaysInItsOwnRound(t *testing.T) {
	s := StartServer(t)
	leadA := OpenRound(t, s, "lead")
	leadB := OpenRound(t, s, "lead")
	aliceA := Join(t, leadA.Link, "alice")
	aliceB := Join(t, leadB.Link, "alice")

	noA := letterNo(t, leadA.Send(t, "assign", "alice", secret("roundA", 500)))
	noB := letterNo(t, leadB.Send(t, "assign", "alice", "keep-roundB-assign"))
	letterNo(t, aliceB.Send(t, "deliver", "", secret("roundB", 500)))

	r := leadA.Run(t, "clean", "--letter", noB)
	Fails(t, r, "message #"+noB+" not found")
	if r.Code != 1 {
		t.Errorf("expected exit 1:\n%s", r)
	}
	Contains(t, leadB.OK(t, "status"), "#"+noB, "keep-roundB-assign")

	leadA.OK(t, "clean", "--letter", noA)
	letterNo(t, aliceA.Send(t, "deliver", "", secret("roundA", 500)))
	leadA.OK(t, "clean", "--all")

	Contains(t, leadA.OK(t, "status"), "No messages yet.")
	if got := filesHolding(t, s, "SECRET-roundA-"); len(got) > 0 {
		t.Errorf("roundA body remained after clean: %v", got)
	}
	if got := filesHolding(t, s, "SECRET-roundB-"); len(got) == 0 {
		t.Error("roundB body disappeared after cleaning roundA")
	}
	Contains(t, aliceB.OK(t, "read"), "keep-roundB-assign")
	Contains(t, leadB.OK(t, "read"), "SECRET-roundB-")
	Contains(t, leadB.OK(t, "status"), "#"+noB, "line alice: ball with lead (lead)")
}

func TestOneRoundsLinkDoesNotGetYouIntoAnother(t *testing.T) {
	s := StartServer(t)
	leadA := OpenRound(t, s, "lead")
	leadB := OpenRound(t, s, "lead")
	carolB := Join(t, leadB.Link, "carol")
	idA, idB := roundID(t, leadA.Link), roundID(t, leadB.Link)
	mustOK(t, carolB.Send(t, "deliver", "", "round B secret delivery"), "deliver B")

	fake := strings.Replace(leadA.Link, "/rounds/"+idA, "/rounds/"+strings.Repeat("0", len(idA)), 1)
	r := Run(t, "join", "--link", fake, "--name", "alice")
	Fails(t, r, "round not found")
	if r.Code != 1 {
		t.Errorf("expected exit 1:\n%s", r)
	}

	Join(t, leadA.Link, "carol")
	mustOK(t, leadA.Send(t, "assign", "carol", "round A task"), "assign A")
	Contains(t, leadB.OK(t, "read"), "round B secret delivery")
	NotContains(t, leadB.OK(t, "status"), "round A task")

	swapped := &Member{Name: leadA.Name, Link: leadB.Link,
		Cred: strings.Replace(leadA.Cred, "/rounds/"+idA+"/", "/rounds/"+idB+"/", 1)}
	st := swapped.OK(t, "status")
	Contains(t, st, "Round "+idA)
	NotContains(t, st, idB, "round B secret delivery")
	NotContains(t, swapped.OK(t, "read"), "round B secret delivery")
	mustOK(t, swapped.Send(t, "assign", "carol", "spoofed"), "assign in A")
	Contains(t, carolB.OK(t, "read"), "No new messages")
	NotContains(t, leadB.OK(t, "status"), "spoofed")
	mustOK(t, swapped.Run(t, "clean", "--all"), "clean A")
	Contains(t, leadB.OK(t, "status"), "round B secret delivery")
}
