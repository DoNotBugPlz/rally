package e2e

import (
	"database/sql"
	"testing"
	"time"
)

func backdate(t *testing.T, s *Server, d time.Duration) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+s.Data+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE letters SET created_at = ?`, time.Now().Add(-d).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}

func TestNotListeningSaysHowLongAgo(t *testing.T) {
	t.Parallel()
	s := StartServer(t, WithWaitLimit(time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Join(t, lead.Link, "bob")

	st := lead.OK(t, "status")
	Contains(t, st, "alice (worker) not listening\n", "bob (worker) not listening\n")
	NotContains(t, st, "last listening")
	r := lead.Send(t, "note", "alice", "check #12")
	Contains(t, r.Out, "alice is currently not listening.")

	alice.OK(t, "read")
	mustOK(t, alice.Run(t, "wait"), "alice wait")

	Contains(t, lead.OK(t, "status"), "alice (worker) not listening, last listening <1m ago\n", "bob (worker) not listening\n")
	r = lead.Send(t, "announce", "", "full suite started")
	Contains(t, r.Out, "alice is currently not listening, last listening <1m ago; bob is currently not listening.")

	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	r = lead.Run(t, "wait")
	Contains(t, r.Out, "status: holding ball but not listening: alice (line alice), last listening <1m ago, 2 unread (oldest waiting <1m).")
}

func TestUnreadSaysHowLongOldestWaited(t *testing.T) {
	t.Parallel()
	s := StartServer(t, WithWaitLimit(time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	backdate(t, s, 35*time.Minute+10*time.Second)
	mustOK(t, lead.Send(t, "note", "alice", "scope updated"), "note")

	Contains(t, lead.OK(t, "status"), "2 unread (oldest waiting 35m)\n")
	Contains(t, lead.Run(t, "wait").Out, "alice (line alice), 2 unread (oldest waiting 35m).")

	backdate(t, s, 125*time.Minute)
	Contains(t, lead.OK(t, "status"), "oldest waiting 2h 5m)\n")

	alice.OK(t, "read")
	NotContains(t, lead.OK(t, "status"), "oldest waiting")
	NotContains(t, lead.Run(t, "wait").Out, "unread", "oldest waiting")
}
