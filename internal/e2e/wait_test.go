package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWorkerWaitReturnsOnDispatch(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	bob := Join(t, lead.Link, "bob")

	aliceWait := alice.Start(t, "wait")
	bobWait := bob.Start(t, "wait")
	aliceWait.StillRunning(t, 300*time.Millisecond)

	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	r := aliceWait.Wait(t)
	mustOK(t, r, "alice wait")
	if r.Took >= 10*time.Second {
		t.Errorf("wait should wake on assign, took %s", r.Took)
	}
	Contains(t, r.Out, "New mail", "1 unread message(s)", "line alice: ball with you")

	bobWait.StillRunning(t, 500*time.Millisecond)
	Contains(t, alice.OK(t, "read"), "assign", "from lead (lead)", "do #12")
}

func TestLeadWaitReturnsOnDelivery(t *testing.T) {
	s := StartServer(t, WithWaitLimit(10*time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
	lead.OK(t, "read")

	leadWait := lead.Start(t, "wait")
	leadWait.StillRunning(t, 300*time.Millisecond)

	r := alice.Send(t, "deliver", "", "#12 done")
	mustOK(t, r, "deliver")
	Contains(t, r.Out, "deliver", "lead", "line alice: ball with lead (lead)")

	w := leadWait.Wait(t)
	mustOK(t, w, "lead wait")
	Contains(t, w.Out, "New mail", "line alice: ball with you")

	Contains(t, lead.OK(t, "read"), "deliver", "from alice (worker)", "#12 done")
	Contains(t, lead.OK(t, "status"), "line alice: ball with lead (lead)")
}

func TestWaitReturnsNormallyAtLimitWithoutNewLetters(t *testing.T) {
	limit := time.Second
	s := StartServer(t, WithWaitLimit(limit))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := alice.Run(t, "wait")
	mustOK(t, r, "wait timeout")
	if r.Took < limit {
		t.Errorf("expected full wait %s, took %s", limit, r.Took)
	}
	Contains(t, r.Out, "Timed out after", "line alice: ball with lead (lead)")
}

func TestWaitLimitDefaultsToNineMinutes(t *testing.T) {
	r := Run(t, "serve", "-h")
	Contains(t, r.All(), "-wait-limit", "9m0s")
}

// Verify structured `kind` field returned directly by GET /v1/wait.
func TestWaitEndpointReturnsStructuredKind(t *testing.T) {
	s := StartServer(t, WithWaitLimit(300*time.Millisecond))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	aliceJoin := alice.Cred[strings.LastIndex(alice.Cred, "/")+1:]

	callWait := func() (kind, text, srvHdr string) {
		t.Helper()
		req, _ := http.NewRequest("GET", s.URL+"/v1/wait?limit=300ms", nil)
		req.Header.Set("Rally-Credential", aliceJoin)
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Kind, body.Text, resp.Header.Get("Rally-Server")
	}

	k, txt, hdr := callWait()
	if k != "timeout" || hdr != "1" {
		t.Fatalf("expected kind=timeout and Rally-Server=1, got kind=%q hdr=%q text=%q", k, hdr, txt)
	}

	mustOK(t, lead.Send(t, "assign", "alice", "hello"), "assign")
	k, txt, hdr = callWait()
	if k != "mail" || hdr != "1" {
		t.Fatalf("expected kind=mail and Rally-Server=1, got kind=%q hdr=%q text=%q", k, hdr, txt)
	}

	mustOK(t, lead.Run(t, "close"), "close")
	k, txt, hdr = callWait()
	if k != "done" || hdr != "1" {
		t.Fatalf("expected kind=done and Rally-Server=1, got kind=%q hdr=%q text=%q", k, hdr, txt)
	}
}
