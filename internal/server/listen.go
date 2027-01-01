package server

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// listening tracks who currently has an active /v1/wait request open.
// In-memory only: no timeouts or offline detection are inferred.
type listening struct {
	mu   sync.Mutex
	n    map[listener]int
	last map[listener]time.Time
}

type listener struct{ round, name string }

func newListening() *listening {
	return &listening{n: map[listener]int{}, last: map[listener]time.Time{}}
}

func (l *listening) start(m *member) (stop func()) {
	k := listener{m.Round, m.Name}
	l.mu.Lock()
	l.n[k]++
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.n[k]--; l.n[k] <= 0 {
				delete(l.n, k)
				l.last[k] = time.Now()
			}
		})
	}
}

// stopOnWrite ends listening status before writing the response body,
// so status and send echoes immediately reflect that the waiter is awake.
type stopOnWrite struct {
	http.ResponseWriter
	stop func()
}

func (w stopOnWrite) Write(b []byte) (int, error) {
	w.stop()
	return w.ResponseWriter.Write(b)
}

func (l *listening) is(round, name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n[listener{round, name}] > 0
}

func (l *listening) lastHeard(round, name string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := listener{round, name}
	at, ok := l.last[k]
	if !ok || l.n[k] > 0 {
		return ""
	}
	return ", last listening " + spell(time.Since(at)) + " ago"
}

func (l *listening) word(round, name string) string {
	if l.is(round, name) {
		return "listening"
	}
	return "not listening" + l.lastHeard(round, name)
}

func spell(d time.Duration) string {
	m := int(d.Minutes())
	switch {
	case m < 1:
		return "<1m"
	case m < 60:
		return fmt.Sprintf("%dm", m)
	default:
		return fmt.Sprintf("%dh %dm", m/60, m%60)
	}
}

// situation summarizes anyone holding a ball while not currently listening.
func (s *Server) situation(q querier, r *http.Request, round string) (string, error) {
	lead, err := leadName(q, r, round)
	if err != nil {
		return "", err
	}
	ls, err := linesOf(q, r, round, "")
	if err != nil {
		return "", err
	}
	if len(ls) == 0 {
		closed, err := roundClosed(q, r, round)
		if err != nil || closed {
			return "status: round closed, no active balls.", err
		}
		return "status: no lines yet.", nil
	}
	var holders []string
	lines := map[string][]string{}
	for _, l := range ls {
		holder := l.Worker
		if l.Ball == roleLead {
			holder = lead
		}
		if s.listening.is(round, holder) {
			continue
		}
		if _, seen := lines[holder]; !seen {
			holders = append(holders, holder)
		}
		lines[holder] = append(lines[holder], "line "+l.Worker)
	}
	if len(holders) == 0 {
		return "status: everyone holding a ball is listening.", nil
	}
	parts := make([]string, len(holders))
	for i, h := range holders {
		waiting, err := unreadLine(q, r, round, h)
		if err != nil {
			return "", err
		}
		parts[i] = fmt.Sprintf("%s (%s)%s%s", h, strings.Join(lines[h], ", "), s.listening.lastHeard(round, h), waiting)
	}
	return "status: holding ball but not listening: " + strings.Join(parts, "; ") + ".", nil
}

func (s *Server) heardLine(round string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = fmt.Sprintf("%s is currently %s", n, s.listening.word(round, n))
	}
	return strings.Join(parts, "; ") + "."
}
