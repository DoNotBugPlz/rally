package e2e

import (
	"strings"
	"testing"
	"time"
)

func TestLeftWorkerNotInSituationOrAnnounceEcho(t *testing.T) {
	s := StartServer(t, WithWaitLimit(time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Join(t, lead.Link, "bob")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	lead.OK(t, "read")

	before := lead.Run(t, "wait")
	mustOK(t, before, "lead wait")
	Contains(t, before.Out, "status: holding ball but not listening: alice (line alice)")

	mustOK(t, alice.Run(t, "leave"), "alice leave")
	lead.OK(t, "read")
	after := lead.Run(t, "wait")
	mustOK(t, after, "lead wait")
	Contains(t, after.Out, "status:")
	NotContains(t, after.Out, "alice (line")

	r := lead.Send(t, "announce", "", "announce after alice left")
	mustOK(t, r, "announce")
	Contains(t, r.Out, "bob is currently not listening.")
	NotContains(t, r.Out, "alice is currently")

	refused := lead.Send(t, "assign", "alice", "to left worker")
	Fails(t, refused, "alice has left")
	NotContains(t, refused.All(), "is currently listening", "is currently not listening")
}

func TestStatusOmitsListeningForLeftWorker(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	p := alice.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")

	mustOK(t, lead.Run(t, "leave", "--for", "alice"), "lead removes alice")
	p.Wait(t)

	st := lead.OK(t, "status")
	for _, l := range section(st, "Present:") {
		if strings.HasPrefix(l, "alice") {
			t.Errorf("left worker should not appear in Present:\n%s", st)
		}
	}
	NotContains(t, st, "alice (worker) listening", "alice (worker) not listening")
	Contains(t, st, "line alice: ball with lead (lead) (worker left)")
}

func TestWaitReturnsForComingGoingAndCloseCarrySituation(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")

	p := lead.Start(t, "wait")
	eventually(t, lead, "lead (lead) listening")
	alice := Join(t, lead.Link, "alice")
	w := p.Wait(t)
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "alice joined", "status:")
	Contains(t, lead.OK(t, "status"), "lead (lead) not listening")
	lead.OK(t, "read")

	p = alice.Start(t, "wait")
	eventually(t, lead, "alice (worker) listening")
	mustOK(t, lead.Run(t, "leave", "--for", "alice"), "lead removes alice")
	w = p.Wait(t)
	mustOK(t, w, "alice wait")
	Contains(t, w.Out, "removed from this round by the lead (lead)", "status:")

	bob := Join(t, lead.Link, "bob")
	lead.OK(t, "read")
	pj, pb := lead.Start(t, "wait"), bob.Start(t, "wait")
	eventually(t, lead, "lead (lead) listening", "bob (worker) listening")
	mustOK(t, lead.Run(t, "close"), "close")
	for _, p := range []*Pending{pj, pb} {
		w := p.Wait(t)
		mustOK(t, w, "wait at close")
		Contains(t, w.Out, "this round is closed", "status: round closed, no active balls.")
		NotContains(t, w.Out, "no lines yet")
	}
	w = lead.Run(t, "wait")
	Contains(t, w.Out, "this round is closed", "status: round closed, no active balls.")
}
