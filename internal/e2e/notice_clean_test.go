package e2e

import (
	"testing"
	"time"
)

func TestCleaningAnAnnounceRemovesItForEveryone(t *testing.T) {
	s := StartServer(t, WithWaitLimit(300*time.Millisecond))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")

	body := secret("announce", 6000)
	no := letterNo(t, lead.Send(t, "announce", "", body))
	keep := letterNo(t, lead.Send(t, "announce", "", "kept announcement"))
	alice.OK(t, "read")

	st := lead.OK(t, "status")
	Contains(t, st, "#"+no+" announce: read: alice; unread: bob\n", "bob: nothing read yet, 2 unread")

	Contains(t, lead.OK(t, "clean", "--letter", no), "Deleted #"+no)

	st = lead.OK(t, "status")
	NotContains(t, st, "#"+no+" announce")
	Contains(t, st, "#"+keep+" announce: read: alice; unread: bob\n", "bob: nothing read yet, 1 unread")
	if got := filesHolding(t, s, "SECRET-announce-"); len(got) != 0 {
		t.Errorf("announcement body remained after clean: %v", got)
	}

	got := bob.OK(t, "read")
	Contains(t, got, "kept announcement")
	NotContains(t, got, "SECRET-announce-")

	lead.OK(t, "clean", "--all")
	NotContains(t, lead.OK(t, "status"), "Announcements (")
	Contains(t, bob.Run(t, "wait").Out, "Timed out after")
	next := letterNo(t, lead.Send(t, "announce", "", "after clean"))
	if next == no || next == keep {
		t.Errorf("new announcement ID #%s reused deleted ID", next)
	}
	for _, who := range []*Member{alice, bob} {
		Contains(t, who.OK(t, "read"), "after clean")
	}
}
