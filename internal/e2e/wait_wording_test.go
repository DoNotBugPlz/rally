package e2e

import (
	"strings"
	"testing"
	"time"
)

func TestWaitResultsTellApartByFirstLine(t *testing.T) {
	s := StartServer(t, WithWaitLimit(2*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	alice.OK(t, "read")

	r := alice.Run(t, "wait")
	mustOK(t, r, "wait timeout")
	NotContains(t, r.Out, "New mail")
	if !strings.HasPrefix(r.Out, "Timed out after") {
		t.Errorf("timeout first line should start with 'Timed out after':\n%s", r.Out)
	}

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	r = alice.Run(t, "wait")
	mustOK(t, r, "wait mail")
	if !strings.HasPrefix(r.Out, "New mail") {
		t.Errorf("mail first line should start with 'New mail':\n%s", r.Out)
	}
}
