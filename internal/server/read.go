package server

import (
	"fmt"
	"net/http"
	"strings"
)

func init() {
	route("POST /v1/read", (*Server).handleRead)
	route("POST /v1/read/confirm", (*Server).handleReadConfirm)
}

const addressedTo = `round_id = ?1 AND (recipient = ?2 OR id IN (SELECT letter_id FROM announce_audience WHERE name = ?2))`

const unreadWhere = addressedTo + ` AND id > (SELECT read_upto FROM members WHERE round_id = ?1 AND name = ?2)`

// Reading is two-phase (still one `rally read` command):
//  1. POST /v1/read fetches unread messages and returns the highest id (upto) without moving read_upto.
//  2. After printing the messages, the CLI calls POST /v1/read/confirm to advance read_upto to upto.
//
// If step 2 fails, the next read replays the same batch (at-least-once delivery).

func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if !stillCurrent(w, tx, r, m) {
		return
	}

	roles := map[string]string{}
	rows, err := tx.QueryContext(r.Context(), `SELECT name, role FROM members WHERE round_id = ?`, m.Round)
	if err != nil {
		internal(w, err)
		return
	}
	for rows.Next() {
		var n, role string
		if err := rows.Scan(&n, &role); err != nil {
			rows.Close()
			internal(w, err)
			return
		}
		roles[n] = role
	}
	rows.Close()

	rows, err = tx.QueryContext(r.Context(),
		`SELECT id, sender, type, body, created_at FROM letters WHERE `+unreadWhere+` ORDER BY id`,
		m.Round, m.Name)
	if err != nil {
		internal(w, err)
		return
	}
	var b strings.Builder
	var n int
	var last int64
	for rows.Next() {
		var id int64
		var sender, typ, body, at string
		if err := rows.Scan(&id, &sender, &typ, &body, &at); err != nil {
			rows.Close()
			internal(w, err)
			return
		}
		n++
		last = id
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		fmt.Fprintf(&b, "=== #%d %s from %s (%s) %s ===\n%s=== #%d end ===\n", id, typ, sender, roles[sender], at, body, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	if n == 0 {
		b.WriteString("No new messages.\n")
	} else {
		head := fmt.Sprintf("%d new message(s):\n", n)
		body := b.String()
		b.Reset()
		b.WriteString(head)
		b.WriteString(body)
	}
	balls, err := ballSummary(tx, r, m)
	if err != nil {
		internal(w, err)
		return
	}
	b.WriteString(balls)
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	reply(w, readReply{Text: b.String(), Upto: last})
}

type readReply struct {
	Text string `json:"text"`
	Upto int64  `json:"upto,omitempty"`
}

func (s *Server) handleReadConfirm(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	var req struct {
		Upto int64 `json:"upto"`
	}
	if !decode(w, r, &req) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if !stillCurrent(w, tx, r, m) {
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		UPDATE members SET read_upto = ?3
		WHERE round_id = ?1 AND name = ?2 AND read_upto < ?3
		AND ?3 <= COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'letters'), 0)`,
		m.Round, m.Name, req.Upto); err != nil {
		internal(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	reply(w, map[string]string{})
}
