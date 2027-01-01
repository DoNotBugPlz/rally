package server

import (
	"fmt"
	"net/http"
	"strings"
)

func init() {
	route("GET /v1/status", (*Server).handleStatus)
}

// handleStatus reports presence, balls, read cursors, and recent messages.
// The lead sees the whole round; workers see only their own line and messages involving them.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	text, err := s.status(r, m)
	if err != nil {
		internal(w, err)
		return
	}
	reply(w, map[string]string{"text": text})
}

func (s *Server) status(r *http.Request, m *member) (string, error) {
	round := m.Round
	only := ""
	if m.Role == roleWorker {
		only = m.Name
	}
	var b strings.Builder
	closed, err := roundClosed(s.db, r, round)
	if err != nil {
		return "", err
	}
	if closed {
		fmt.Fprintf(&b, "Round %s (closed)\nPresent:\n  none: this round is closed.\n", round)
	} else {
		fmt.Fprintf(&b, "Round %s\nPresent:\n", round)
	}
	ms, err := presentMembers(s.db, r, round)
	if err != nil {
		return "", err
	}
	for _, p := range ms {
		fmt.Fprintf(&b, "  %s (%s) %s\n", p.Name, p.Role, s.listening.word(round, p.Name))
	}

	lead, err := leadName(s.db, r, round)
	if err != nil {
		return "", err
	}
	ls, err := linesOf(s.db, r, round, only)
	if err != nil {
		return "", err
	}
	b.WriteString("Lines (one ball per line):\n")
	switch {
	case closed:
		b.WriteString("  " + closedBalls + "\n")
	case len(ls) == 0:
		b.WriteString("  No lines yet: no workers have joined.\n")
	}
	for _, l := range ls {
		fmt.Fprintf(&b, "  %s\n", ballLine(l, lead, ""))
	}

	if err := s.readSections(r, round, only, &b); err != nil {
		return "", err
	}
	if err := s.recentLetters(r, round, only, &b); err != nil {
		return "", err
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

const recentCount = 10

func (s *Server) recentLetters(r *http.Request, round, only string, b *strings.Builder) error {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, sender, recipient, type, body, created_at FROM (
			SELECT * FROM letters WHERE round_id = ?1
			AND (?2 = '' OR sender = ?2 OR recipient = ?2 OR id IN (SELECT letter_id FROM announce_audience WHERE name = ?2))
			ORDER BY id DESC LIMIT ?3
		) ORDER BY id`, round, only, recentCount)
	if err != nil {
		return err
	}
	defer rows.Close()
	fmt.Fprintf(b, "Recent messages (up to %d, oldest first):\n", recentCount)
	n := 0
	for rows.Next() {
		var id int64
		var from, to, typ, body, at string
		if err := rows.Scan(&id, &from, &to, &typ, &body, &at); err != nil {
			return err
		}
		n++
		if to == toEveryone {
			to = "everyone"
		}
		fmt.Fprintf(b, "  #%d %s %s -> %s %s: %s\n", id, at, from, to, typ, firstLine(body, 60))
	}
	if n == 0 {
		b.WriteString("  No messages yet.\n")
	}
	return rows.Err()
}

func firstLine(body string, max int) string {
	line, _, more := strings.Cut(strings.TrimRight(body, "\n"), "\n")
	rs := []rune(line)
	if len(rs) > max {
		return string(rs[:max]) + "..."
	}
	if more {
		return line + " ..."
	}
	return line
}
