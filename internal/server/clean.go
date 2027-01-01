package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
)

func init() {
	route("POST /v1/clean", (*Server).handleClean)
}

type cleanRequest struct {
	All    bool  `json:"all"`
	Letter int64 `json:"letter"`
}

// handleClean deletes either all letters in a round or a single letter by ID without touching balls or members.
func (s *Server) handleClean(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	var req cleanRequest
	if !decode(w, r, &req) {
		return
	}
	if m.Role != roleLead {
		reject(w, http.StatusForbidden, fmt.Sprintf("only the %s can clean messages, and you are a %s; nothing deleted", roleLead, m.Role))
		return
	}
	if req.All == (req.Letter != 0) {
		reject(w, http.StatusBadRequest, "specify exactly one of all or letter")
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

	var done string
	if req.All {
		res, err := tx.ExecContext(r.Context(), `DELETE FROM letters WHERE round_id = ?`, m.Round)
		if err != nil {
			internal(w, err)
			return
		}
		n, _ := res.RowsAffected()
		done = fmt.Sprintf("Deleted all messages in this round (%d).", n)
	} else {
		var sender, to, typ string
		err := tx.QueryRowContext(r.Context(),
			`SELECT sender, recipient, type FROM letters WHERE id = ? AND round_id = ?`, req.Letter, m.Round).
			Scan(&sender, &to, &typ)
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, http.StatusNotFound, fmt.Sprintf("message #%d not found in this round; nothing deleted", req.Letter))
			return
		}
		if err == nil {
			_, err = tx.ExecContext(r.Context(), `DELETE FROM letters WHERE id = ? AND round_id = ?`, req.Letter, m.Round)
		}
		if err != nil {
			internal(w, err)
			return
		}
		if to == toEveryone {
			to = "everyone"
		}
		done = fmt.Sprintf("Deleted #%d (%s -> %s %s).", req.Letter, sender, to, typ)
	}

	balls, err := ballSummary(tx, r, m)
	if err != nil {
		internal(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	reply(w, map[string]string{"text": done + "\nBalls unchanged:\n" + balls})
}
