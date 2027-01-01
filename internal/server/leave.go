package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
)

func init() {
	route("POST /v1/leave", (*Server).handleLeave)
}

type leaveRequest struct {
	For string `json:"for"`
}

// handleLeave marks a worker as left and returns the ball on their line to the lead.
// The line remains so the worker can rejoin later with the same name.
func (s *Server) handleLeave(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	var req leaveRequest
	if !decode(w, r, &req) {
		return
	}
	worker := m.Name
	if m.Role == roleWorker && req.For != "" {
		reject(w, http.StatusForbidden, "workers can only leave for themselves without --for; did not leave")
		return
	}
	if m.Role == roleLead {
		if req.For == "" {
			reject(w, http.StatusBadRequest, "lead must pass --for <worker>; to end the round use rally close")
			return
		}
		worker = req.For
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()

	why, err := gone(tx, r, m)
	if err != nil {
		internal(w, err)
		return
	}
	if why != "" {
		reject(w, http.StatusConflict, why+"; did not leave")
		return
	}
	var role string
	err = tx.QueryRowContext(r.Context(),
		`SELECT role FROM members WHERE round_id = ? AND name = ?`, m.Round, worker).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, http.StatusBadRequest, fmt.Sprintf("%s is not in this round; did not leave", worker))
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if role != roleWorker {
		reject(w, http.StatusBadRequest, fmt.Sprintf("%s is not a worker; did not leave", worker))
		return
	}
	res, err := tx.ExecContext(r.Context(),
		`UPDATE members SET left_at = ?, left_by = ? WHERE round_id = ? AND name = ? AND left_at IS NULL`,
		now(), m.Name, m.Round, worker)
	if err != nil {
		internal(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		reject(w, http.StatusConflict, fmt.Sprintf("%s has already left; did not leave", worker))
		return
	}
	lead, err := leadName(tx, r, m.Round)
	if err == nil {
		err = moveBall(tx, r, m.Round, worker, roleLead)
	}
	if err == nil && m.Role == roleWorker {
		err = noteToLead(tx, r, m.Round, lead, worker, eventLeave, worker+" left this round.")
	}
	var balls []line
	if err == nil {
		balls, err = linesOf(tx, r, m.Round, worker)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.hub.poke(m.Round)

	head := "You have left this round. Rejoin with the link and the same name to return."
	if m.Role == roleLead {
		head = fmt.Sprintf("Removed %s from this round.", worker)
	}
	reply(w, map[string]string{"text": head + "\n" + ballLine(balls[0], lead, m.Name)})
}
