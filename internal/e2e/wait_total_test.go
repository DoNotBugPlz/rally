package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitKeepsHangingUntilTotalLimit(t *testing.T) {
	t.Parallel()
	s := StartServer(t, WithWaitLimit(time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := alice.Run(t, "wait", "--limit", "4s")
	mustOK(t, r, "multi-stretch wait")
	if r.Took < 4*time.Second || r.Took > 8*time.Second {
		t.Errorf("expected total wait near 4s, took %s", r.Took)
	}
	if !strings.HasPrefix(r.Out, "Timed out after 4s with no new messages.\n") {
		t.Errorf("first line should report total duration:\n%s", r.Out)
	}
	if n := strings.Count(r.Out, "Timed out after"); n != 1 {
		t.Errorf("intermediate timeouts must not print, got %d:\n%s", n, r.Out)
	}
	Contains(t, r.Out, "line alice: ball with lead (lead)", "status:")
}

func TestWaitWithoutLimitReturnsAfterOneStretch(t *testing.T) {
	t.Parallel()
	s := StartServer(t, WithWaitLimit(time.Second))
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")

	r := alice.Run(t, "wait")
	mustOK(t, r, "single-stretch wait")
	Contains(t, r.Out, "Timed out after 1s")
}

func TestLaterStretchReturnsAtOnce(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, lead, alice *Member)
		want string
	}{
		{"mail", func(t *testing.T, lead, _ *Member) {
			mustOK(t, lead.Send(t, "assign", "alice", "do #12"), "assign")
		}, "New mail"},
		{"close", func(t *testing.T, lead, _ *Member) { lead.OK(t, "close") }, "Do not wait again."},
		{"removed", func(t *testing.T, lead, _ *Member) { lead.OK(t, "leave", "--for", "alice") }, "Do not wait again."},
		{"replaced", func(t *testing.T, _, alice *Member) { Join(t, alice.Link, "alice") }, "Do not wait again."},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := StartServer(t, WithWaitLimit(time.Second))
			lead := OpenRound(t, s, "lead")
			alice := Join(t, lead.Link, "alice")
			p := alice.Start(t, "wait", "--limit", "1m")
			p.StillRunning(t, 2500*time.Millisecond)
			c.do(t, lead, alice)
			r := p.Wait(t)
			mustOK(t, r, c.name)
			if r.Took > 15*time.Second {
				t.Errorf("should return immediately, took %s", r.Took)
			}
			Contains(t, r.Out, c.want)
			NotContains(t, r.Out, "Timed out after")
		})
	}
}

func fakeWaits(t *testing.T, answer func(n int, w http.ResponseWriter)) (cred string, count *atomic.Int64) {
	t.Helper()
	count = new(atomic.Int64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer(int(count.Add(1)), w)
	}))
	t.Cleanup(srv.Close)
	id := strings.Repeat("a", 32)
	return srv.URL + "/rounds/" + id + "/" + id, count
}

func waitKindText(w http.ResponseWriter, kind, text string) {
	w.Header().Set("Rally-Wait-Limit", "1s")
	fmt.Fprintf(w, `{"kind":%q,"text":%q}`, kind, text)
}

func waitError(w http.ResponseWriter, status int, why string) {
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":%q}`, why)
}

// Reconnecting across structured kind:"timeout" continues even when wording varies.
func TestLetterBetweenStretchesUsesStructuredKind(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(n int, w http.ResponseWriter) {
		switch n {
		case 1:
			waitKindText(w, "timeout", "Custom timeout wording.\nline alice: ball with you")
		case 2:
			waitKindText(w, "timeout", "Timed out after 1s with no new messages.\nline alice: ball with you")
		default:
			waitKindText(w, "mail", "New mail: 1 unread message(s). Run rally read.")
		}
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m")
	mustOK(t, r, "wait")
	if !strings.HasPrefix(r.Out, "New mail") || n.Load() != 3 {
		t.Errorf("expected 3 stretches ending in mail, got %d:\n%s", n.Load(), r)
	}
}

func TestUnknownWaitKindIsReturnedAsIs(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(_ int, w http.ResponseWriter) {
		waitKindText(w, "future", "Timed out? No, future response.")
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m")
	mustOK(t, r, "wait")
	if r.Out != "Timed out? No, future response.\n" || n.Load() != 1 {
		t.Errorf("unknown kind must return verbatim without retrying, got %d:\n%s", n.Load(), r)
	}
}

func TestWaitRetriesPassingErrors(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(n int, w http.ResponseWriter) {
		switch n {
		case 1:
			waitError(w, http.StatusBadGateway, "upstream unavailable")
		case 2:
			w.Header().Set("Rally-Wait-Limit", "1s")
			fmt.Fprint(w, `{"error":"server error: db busy"}`)
		default:
			waitKindText(w, "mail", "New mail: 1 unread message(s). Run rally read.")
		}
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m", "--retry", "50ms")
	mustOK(t, r, "wait")
	if !strings.HasPrefix(r.Out, "New mail") || n.Load() != 3 {
		t.Errorf("expected 3 attempts ending in mail, got %d:\n%s", n.Load(), r)
	}
	Contains(t, r.Out, "Reconnected after 2 transient drop(s)", "db busy")
}

func TestWaitGivesUpAfterThreeErrorsInARow(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(n int, w http.ResponseWriter) {
		if n == 3 {
			waitKindText(w, "timeout", "Timed out after 1s with no new messages.")
			return
		}
		waitError(w, http.StatusServiceUnavailable, "restarting")
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m", "--retry", "50ms")
	Fails(t, r, "restarting", "failed 3 times in a row")
	if r.Code != 1 || n.Load() != 6 {
		t.Errorf("expected failure on attempt 6, got %d:\n%s", n.Load(), r)
	}
	NotContains(t, r.All(), "Timed out after")
}

func TestWaitRetriesReplyThatEndsWithoutResult(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(n int, w http.ResponseWriter) {
		if n == 1 {
			w.Header().Set("Rally-Wait-Limit", "1s")
			fmt.Fprint(w, "   ")
			return
		}
		waitKindText(w, "mail", "New mail: 1 unread message(s). Run rally read.")
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m", "--retry", "50ms")
	mustOK(t, r, "wait")
	if !strings.HasPrefix(r.Out, "New mail") || n.Load() != 2 {
		t.Errorf("expected retry after empty body, got %d:\n%s", n.Load(), r)
	}
}

func TestWaitGivesUpWhenEveryReplyIsAnError(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(_ int, w http.ResponseWriter) {
		w.Header().Set("Rally-Wait-Limit", "1s")
		time.Sleep(20 * time.Millisecond)
		fmt.Fprint(w, `{"error":"server error: db busy"}`)
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m", "--retry", "0s")
	Fails(t, r, "db busy", "failed 3 times in a row")
	if n.Load() != 3 {
		t.Errorf("expected 3 attempts, got %d", n.Load())
	}
}

func TestRefusalAfterBreaksMentionsThem(t *testing.T) {
	t.Parallel()
	cred, _ := fakeWaits(t, func(n int, w http.ResponseWriter) {
		if n < 3 {
			waitError(w, http.StatusBadGateway, "bad gateway")
			return
		}
		waitError(w, http.StatusUnauthorized, "server does not recognize this credential")
	})
	r := Run(t, "wait", "--as", cred, "--limit", "1m", "--retry", "50ms")
	Fails(t, r, "server does not recognize this credential", "previously dropped 2 time(s)", "bad gateway")
}

func TestBreakAfterLongHoldStartsCountingAgain(t *testing.T) {
	t.Parallel()
	cred, n := fakeWaits(t, func(n int, w http.ResponseWriter) {
		switch n {
		case 3:
			w.Header().Set("Rally-Wait-Limit", "9m")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			time.Sleep(61 * time.Second)
			panic(http.ErrAbortHandler)
		case 5:
			waitKindText(w, "mail", "New mail: 1 unread message(s). Run rally read.")
		default:
			waitError(w, http.StatusBadGateway, "bad gateway")
		}
	})
	p := Start(t, "wait", "--as", cred, "--limit", "9m", "--retry", "50ms")
	p.StillRunning(t, 40*time.Second)
	r := p.Wait(t)
	mustOK(t, r, "wait")
	Contains(t, r.Out, "New mail", "Reconnected after 4 transient drop(s)")
	if n.Load() != 5 {
		t.Errorf("expected 5 attempts, got %d", n.Load())
	}
}

func TestWaitGivesUpWhenServerStaysDown(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	s.Stop()
	r := lead.Run(t, "wait", "--limit", "1m", "--retry", "50ms")
	Fails(t, r, "cannot reach server", "failed 3 times in a row")
}

func TestWaitDoesNotRetryRefusals(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]func(int, http.ResponseWriter){
		"unauthorized": func(_ int, w http.ResponseWriter) {
			waitError(w, http.StatusUnauthorized, "server does not recognize this credential")
		},
		"unlisted redirect": func(_ int, w http.ResponseWriter) {
			w.Header().Set("Location", "http://rally.example.com/v1/wait")
			w.WriteHeader(http.StatusFound)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cred, n := fakeWaits(t, answer)
			r := Run(t, "wait", "--as", cred, "--limit", "1m", "--retry", "50ms")
			Fails(t, r)
			NotContains(t, r.All(), "failed 3 times")
			if n.Load() != 1 {
				t.Errorf("must not retry permanent refusal, got %d:\n%s", n.Load(), r)
			}
		})
	}
	r := Run(t, "wait", "--as", "http://rally.example.com/rounds/"+strings.Repeat("a", 32)+"/"+strings.Repeat("a", 32), "--limit", "1m")
	Fails(t, r, "not in the approved server list")
	NotContains(t, r.All(), "failed 3 times")
}
