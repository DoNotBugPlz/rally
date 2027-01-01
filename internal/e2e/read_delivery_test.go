package e2e

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestReadThatCannotPrintKeepsLettersUnread(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	lead.OK(t, "read")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	mustOK(t, lead.Send(t, "note", "alice", "read README first"), "note")

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	cmd := exec.Command(rallyBin, "read", "--as", alice.Cred)
	cmd.Env = rallyEnv(testHome)
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("read with broken stdout pipe should fail")
		}
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("read timed out")
	}

	Contains(t, lead.OK(t, "status"), "alice: nothing read yet, 2 unread")
	got := alice.OK(t, "read")
	Contains(t, got, "2 new message(s):", "=== #2 assign from lead (lead)", "do #12", "=== #3 note from lead (lead)", "read README first")

	Contains(t, alice.OK(t, "read"), "No new messages.")
	Contains(t, lead.OK(t, "status"), "alice: read through #3")
}
