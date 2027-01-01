package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCleanAllRemovesTheRoundsCorrespondence(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	mustOK(t, alice.Send(t, "deliver", "", "#12 done"), "deliver")

	out := lead.OK(t, "clean", "--all")
	Contains(t, out, "Deleted all messages in this round (3).")

	for _, who := range []*Member{lead, alice} {
		Contains(t, who.OK(t, "read"), "No new messages")
	}
	st := lead.OK(t, "status")
	NotContains(t, st, "do #12", "#12 done")
	Contains(t, st, "No messages yet.", "lead (lead)", "alice (worker)")
}

func secret(tag string, size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "SECRET-%s-LINE%d: must not remain in database\n", tag, i)
	}
	return b.String()
}

func filesHolding(t *testing.T, s *Server, needle string) []string {
	t.Helper()
	dir := filepath.Dir(s.Data)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(needle)) {
			found = append(found, e.Name())
		}
	}
	return found
}

func TestCleanAllLeavesNoBodyInTheDataFile(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	mustOK(t, lead.Send(t, "assign", "alice", secret("short", 60)), "assign short")
	mustOK(t, alice.Send(t, "deliver", "", secret("long", 80_000)), "deliver long")
	for i := 0; i < 120; i++ {
		body := secret(fmt.Sprintf("batch%d", i), 40+(i*37)%2500)
		if i%2 == 0 {
			mustOK(t, lead.Send(t, "assign", "alice", body), "assign batch")
		} else {
			mustOK(t, alice.Send(t, "deliver", "", body), "deliver batch")
		}
	}

	if got := filesHolding(t, s, "SECRET-long-"); len(got) == 0 {
		t.Fatal("positive control failed: long body not found before clean")
	}
	if got := filesHolding(t, s, "SECRET-short-"); len(got) == 0 {
		t.Fatal("positive control failed: short body not found before clean")
	}

	lead.OK(t, "clean", "--all")

	if got := filesHolding(t, s, "SECRET-"); len(got) > 0 {
		t.Errorf("secret text remained in data files after clean: %v", got)
	}
	Contains(t, lead.OK(t, "status"), "lead (lead)", "alice (worker)", "No messages yet.")
}

var sentNo = regexp.MustCompile(`\(#(\d+)\)`)

func letterNo(t *testing.T, r Result) string {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("send failed:\n%s", r)
	}
	return mustFind(t, sentNo, r.Out)
}

func TestCleanOneLetterRemovesOnlyThatLetter(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	lead.OK(t, "read")

	one := letterNo(t, lead.Send(t, "assign", "alice", "keep-one"))
	two := letterNo(t, alice.Send(t, "deliver", "", "secret-two"))
	three := letterNo(t, lead.Send(t, "assign", "alice", "keep-three"))
	Contains(t, alice.OK(t, "read"), "keep-one", "keep-three")

	out := lead.OK(t, "clean", "--letter", two)
	Contains(t, out, "Deleted #"+two)
	Contains(t, lead.OK(t, "read"), "No new messages")
	st := lead.OK(t, "status")
	Contains(t, st, "#"+one, "#"+three, "keep-one", "keep-three")
	NotContains(t, st, "#"+two, "secret-two")

	lead.OK(t, "clean", "--letter", one)
	st = lead.OK(t, "status")
	NotContains(t, st, "#"+one, "keep-one")
	Contains(t, st, "#"+three, "keep-three")
}

func TestCleanOneLetterLeavesNoBodyInTheDataFile(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	const total = 100
	nos := make([]string, total)
	for i := range nos {
		body := secret(fmt.Sprintf("msg%03d", i), 40+(i*53)%2400)
		if i%2 == 0 {
			nos[i] = letterNo(t, lead.Send(t, "assign", "alice", body))
		} else {
			nos[i] = letterNo(t, alice.Send(t, "deliver", "", body))
		}
	}
	for i := range nos {
		if got := filesHolding(t, s, fmt.Sprintf("SECRET-msg%03d-", i)); len(got) == 0 {
			t.Fatalf("positive control failed: message %d not found before clean", i)
		}
	}

	deleted := func(i int) bool { return i%7 == 3 }
	for i := range nos {
		if deleted(i) {
			lead.OK(t, "clean", "--letter", nos[i])
		}
	}

	for i := range nos {
		got := filesHolding(t, s, fmt.Sprintf("SECRET-msg%03d-", i))
		switch {
		case deleted(i) && len(got) > 0:
			t.Errorf("deleted message %d (#%s) still present in %v", i, nos[i], got)
		case !deleted(i) && len(got) == 0:
			t.Errorf("kept message %d (#%s) unexpectedly missing", i, nos[i])
		}
	}
}

func TestCleanDoesNotMoveTheBall(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Join(t, lead.Link, "bob")

	const aliceWorker, aliceLead, bobLead = "line alice: ball with worker (alice)", "line alice: ball with lead (lead)", "line bob: ball with lead (lead)"

	dispatch := letterNo(t, lead.Send(t, "assign", "alice", "do #12"))
	Contains(t, lead.OK(t, "status"), aliceWorker, bobLead)

	out := lead.OK(t, "clean", "--letter", dispatch)
	Contains(t, out, aliceWorker, "line bob: ball with you")
	Contains(t, lead.OK(t, "status"), aliceWorker, bobLead)

	mustOK(t, alice.Send(t, "deliver", "", "#12 done"), "deliver")
	Contains(t, lead.OK(t, "status"), aliceLead)
	lead.OK(t, "clean", "--all")
	Contains(t, lead.OK(t, "status"), aliceLead, bobLead)

	mustOK(t, lead.Send(t, "assign", "bob", "do #13"), "assign bob")
	lead.OK(t, "clean", "--all")
	Contains(t, lead.OK(t, "status"), "line bob: ball with worker (bob)", aliceLead)
}

func TestRoundKeepsWorkingAfterClean(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	letterNo(t, lead.Send(t, "assign", "alice", "first"))
	Contains(t, alice.OK(t, "read"), "first")
	lead.OK(t, "clean", "--all")
	letterNo(t, lead.Send(t, "assign", "alice", "second"))
	Contains(t, alice.OK(t, "wait"), "New mail")
	Contains(t, alice.OK(t, "read"), "second")

	last := letterNo(t, lead.Send(t, "assign", "alice", "third"))
	Contains(t, alice.OK(t, "read"), "third")
	lead.OK(t, "clean", "--letter", last)
	letterNo(t, lead.Send(t, "assign", "alice", "fourth"))
	Contains(t, alice.OK(t, "wait"), "New mail")
	Contains(t, alice.OK(t, "read"), "fourth")

	last = letterNo(t, alice.Send(t, "deliver", "", "delivery-one"))
	Contains(t, lead.OK(t, "read"), "delivery-one")
	lead.OK(t, "clean", "--letter", last)
	letterNo(t, alice.Send(t, "deliver", "", "delivery-two"))
	Contains(t, lead.OK(t, "wait"), "New mail")
	Contains(t, lead.OK(t, "read"), "delivery-two")
}

func TestCleanIsForTheLeadAndNeedsExactlyOneChoice(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	no := letterNo(t, alice.Send(t, "deliver", "", "#12 done"))
	nothingDeleted := func() {
		t.Helper()
		Contains(t, lead.OK(t, "status"), "#"+no, "#12 done")
	}

	r := alice.Run(t, "clean", "--all")
	Fails(t, r, "only the lead can clean messages", "you are a worker")
	if r.Code != 1 {
		t.Errorf("worker clean should exit 1:\n%s", r)
	}
	if r := alice.Run(t, "clean", "--letter", no); r.Code != 1 {
		t.Errorf("worker clean --letter should exit 1:\n%s", r)
	}
	nothingDeleted()

	for name, args := range map[string][]string{
		"none":          {},
		"both":          {"--all", "--letter", no},
		"non-numeric":   {"--letter", "abc"},
		"zero":          {"--letter", "0"},
		"negative":      {"--letter", "-1"},
		"hash-prefixed": {"--letter", "#" + no},
		"extra-arg":     {"--all", no},
	} {
		r := lead.Run(t, "clean", args...)
		if r.Code != 2 {
			t.Errorf("%s should exit 2:\n%s", name, r)
		}
		Contains(t, r.Err, "rally clean")
		nothingDeleted()
	}

	r = lead.Run(t, "clean", "--letter", "9999")
	Fails(t, r, "message #9999 not found", "nothing deleted")
	if r.Code != 1 {
		t.Errorf("missing message should exit 1:\n%s", r)
	}
	nothingDeleted()

	if r := Run(t, "clean", "--all"); r.Code != 2 {
		t.Errorf("missing --as should exit 2:\n%s", r)
	}
}
