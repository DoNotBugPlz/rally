package e2e

import (
	"strings"
	"testing"
)

func TestEveryLineHasExactlyOneBallAfterAnySequence(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")
	carol := Join(t, lead.Link, "carol")

	type step struct {
		who      *Member
		typ      string
		to       string
		keep     bool
		wantFail bool
		balls    [3]string
	}
	L, W := "lead", "worker"
	steps := []step{
		{who: lead, typ: "assign", to: "alice", balls: [3]string{W, L, L}},
		{who: lead, typ: "assign", to: "bob", keep: true, balls: [3]string{W, L, L}},
		{who: lead, typ: "assign", to: "carol", balls: [3]string{W, L, W}},
		{who: bob, typ: "ask", balls: [3]string{W, L, W}},
		{who: alice, typ: "deliver", balls: [3]string{L, L, W}},
		{who: lead, typ: "announce", balls: [3]string{L, L, W}},
		{who: lead, typ: "accept", to: "alice", balls: [3]string{W, L, W}},
		{who: carol, typ: "deliver", keep: true, balls: [3]string{W, L, W}},
		{who: carol, typ: "note", balls: [3]string{W, L, W}},
		{who: lead, typ: "reply", to: "bob", balls: [3]string{W, W, W}},
		{who: bob, typ: "assign", wantFail: true, balls: [3]string{W, W, W}},
		{who: lead, typ: "revise", to: "carol", balls: [3]string{W, W, W}},
		{who: alice, typ: "deliver", balls: [3]string{L, W, W}},
		{who: bob, typ: "deliver", balls: [3]string{L, L, W}},
		{who: carol, typ: "ask", balls: [3]string{L, L, L}},
		{who: lead, typ: "note", to: "alice", balls: [3]string{L, L, L}},
	}
	workers := []string{"alice", "bob", "carol"}
	for i, st := range steps {
		var extra []string
		if st.keep {
			extra = append(extra, "--keep-ball")
		}
		r := st.who.Send(t, st.typ, st.to, "step "+string(rune('A'+i)), extra...)
		if st.wantFail {
			if r.Code == 0 {
				t.Fatalf("step %d (%s %s) should fail:\n%s", i+1, st.who.Name, st.typ, r)
			}
		} else if r.Code != 0 {
			t.Fatalf("step %d (%s %s) failed:\n%s", i+1, st.who.Name, st.typ, r)
		}

		status := lead.OK(t, "status")
		for k, w := range workers {
			want := ballLead
			if st.balls[k] == W {
				want = "ball with worker (" + w + ")"
			}
			OneBall(t, status, w, want)
		}
		if n := strings.Count(status, ": ball with "); n != 3 {
			t.Fatalf("step %d expected 3 ball lines, got %d:\n%s", i+1, n, status)
		}
	}
}
