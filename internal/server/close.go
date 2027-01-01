package server

import (
	"fmt"
	"net/http"
)

func init() {
	route("POST /v1/close", (*Server).handleClose)
}

// handleClose closes a round (lead only), clears all lines/balls, and wakes every waiter.
// Afterward join/send/leave are rejected, while read/status remain allowed.
func (s *Server) handleClose(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	if m.Role != roleLead {
		reject(w, http.StatusForbidden, fmt.Sprintf("only the lead can close a round, and you are a %s; round not closed", m.Role))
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

	res, err := tx.ExecContext(r.Context(),
		`UPDATE rounds SET closed_at = ? WHERE id = ? AND closed_at IS NULL`, now(), m.Round)
	if err != nil {
		internal(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		reject(w, http.StatusConflict, "this round is already closed")
		return
	}
	if err := clearBalls(tx, r, m.Round); err != nil {
		internal(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	s.hub.poke(m.Round)
	reply(w, map[string]string{"text": fmt.Sprintf(
		"Closed round %s. %s All waiting clients will return.", m.Round, closedBalls)})
}
