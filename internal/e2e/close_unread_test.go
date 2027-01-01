package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWaitAfterCloseMentionsUnreadLetters(t *testing.T) {
	limit := 5 * time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "announce", "", "closing: everyone leave"), "announce")
	mustOK(t, lead.Run(t, "close"), "close")

	w := alice.Run(t, "wait")
	mustOK(t, w, "wait after close")
	if w.Took >= limit {
		t.Errorf("wait after close should return immediately, took %s", w.Took)
	}
	Contains(t, w.Out, "this round is closed", "1 unread message(s)", "rally read", "Do not wait again.")

	Contains(t, alice.OK(t, "read"), "closing: everyone leave")
	again := alice.Run(t, "wait")
	mustOK(t, again, "wait after reading")
	Contains(t, again.Out, "this round is closed. Do not wait again.")
	NotContains(t, again.Out, "unread", "rally read")

	jw := lead.Run(t, "wait")
	Contains(t, jw.Out, "this round is closed. Do not wait again.")
	NotContains(t, jw.Out, "unread")
}

func TestWaitHangingAtCloseMentionsUnreadLetters(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	f := filepath.Join(t.TempDir(), "n.md")
	if err := os.WriteFile(f, []byte("closing: everyone leave"), 0o600); err != nil {
		t.Fatal(err)
	}
	byAnnounce, byCloseUnread, byCloseFirst := 0, 0, 0
	for i := 0; i < 20; i++ {
		lead := OpenRound(t, s, "lead")
		alice := Join(t, lead.Link, "alice")
		lead.OK(t, "read")
		p := alice.Start(t, "wait")
		eventually(t, lead, "alice (worker) listening")

		ann := lead.Start(t, "send", "--type", "announce", "--body-file", f)
		cl := lead.Start(t, "close")
		nr, cr := ann.Wait(t), cl.Wait(t)
		mustOK(t, cr, "close")
		w := p.Wait(t)
		mustOK(t, w, "alice wait")
		switch {
		case strings.Contains(w.Out, "New mail"):
			byAnnounce++
		case nr.Code == 0:
			Contains(t, w.Out, "this round is closed", "1 unread message(s)", "rally read")
			byCloseUnread++
		default:
			Contains(t, w.Out, "this round is closed. Do not wait again.")
			NotContains(t, w.Out, "unread")
			byCloseFirst++
		}
		alice.OK(t, "read")
		again := alice.Run(t, "wait")
		Contains(t, again.Out, "this round is closed. Do not wait again.")
		NotContains(t, again.Out, "unread")
	}
	t.Logf("announce first: %d; close with unread: %d; close first: %d", byAnnounce, byCloseUnread, byCloseFirst)
}
