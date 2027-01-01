package server

import (
	"fmt"
	"net/http"
	"time"
)

func init() {
	route("GET /v1/wait", (*Server).handleWait)
}

const waitLimitHeader = "Rally-Wait-Limit"

// Wait response kinds let clients branch on structured state instead of message text.
const (
	waitKindMail    = "mail"
	waitKindTimeout = "timeout"
	waitKindDone    = "done"
)

type waitResponse struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// handleWait blocks until the caller has unread mail, the round/session ends, or limit expires.
// Headers are flushed immediately after authentication so proxies stream keepalive spaces cleanly.
func (s *Server) handleWait(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	stop := s.listening.start(m)
	defer stop()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set(serverHeader, "1")
	limit := s.waitLimit
	if d, err := time.ParseDuration(r.URL.Query().Get("limit")); err == nil && d > 0 && d < limit {
		limit = d
	}
	w.Header().Set(waitLimitHeader, limit.String())
	w.WriteHeader(http.StatusOK)
	flush := func() {}
	if f, ok := w.(http.Flusher); ok {
		flush = f.Flush
	}
	flush()
	raw := w
	w = stopOnWrite{w, stop}

	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	var keep <-chan time.Time
	if s.keepAlive > 0 {
		t := time.NewTicker(s.keepAlive)
		defer t.Stop()
		keep = t.C
	}
	expired := false
	for {
		changed := s.hub.watch(m.Round)
		if why, err := replacedWhy(s.db, r, m); err != nil || why != "" {
			if err != nil {
				waitFailed(w, err)
			} else {
				reply(w, waitResponse{Kind: waitKindDone, Text: why + ". Do not wait again."})
			}
			return
		}
		if why, err := gone(s.db, r, m); err != nil || why != "" {
			if err != nil {
				waitFailed(w, err)
			} else {
				reason := why + ". Do not wait again."
				if why == closedWhy {
					n, err := s.unread(r, m)
					if err != nil {
						waitFailed(w, err)
						return
					}
					if n > 0 {
						reason = fmt.Sprintf("%s. You still have %d unread message(s); run rally read. Do not wait again.", why, n)
					}
				}
				s.waitReply(w, r, m, waitKindDone, reason)
			}
			return
		}
		n, err := s.unread(r, m)
		if err != nil {
			waitFailed(w, err)
			return
		}
		if n > 0 {
			events, err := unreadEvents(s.db, r, m)
			if err != nil {
				waitFailed(w, err)
				return
			}
			s.waitReply(w, r, m, waitKindMail, fmt.Sprintf("New mail: %d unread message(s)%s. Run rally read.", n, events))
			return
		}
		if expired {
			s.waitReply(w, r, m, waitKindTimeout, fmt.Sprintf("Timed out after %s with no new messages.", limit))
			return
		}
		for waiting := true; waiting; {
			select {
			case <-changed:
				waiting = false
			case <-deadline.C:
				expired, waiting = true, false
			case <-r.Context().Done():
				return
			case <-keep:
				if _, err := raw.Write([]byte(" ")); err != nil {
					return
				}
				flush()
			}
		}
	}
}

func (s *Server) waitReply(w http.ResponseWriter, r *http.Request, m *member, kind, reason string) {
	balls, err := ballSummary(s.db, r, m)
	if err != nil {
		waitFailed(w, err)
		return
	}
	sit, err := s.situation(s.db, r, m.Round)
	if err != nil {
		waitFailed(w, err)
		return
	}
	reply(w, waitResponse{Kind: kind, Text: reason + "\n" + balls + "\n" + sit})
}

func waitFailed(w http.ResponseWriter, err error) {
	reply(w, map[string]string{"error": "server error: " + err.Error()})
}

func (s *Server) unread(r *http.Request, m *member) (int, error) {
	var n int
	err := s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM letters WHERE `+unreadWhere, m.Round, m.Name).Scan(&n)
	return n, err
}
