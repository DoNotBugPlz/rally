package server

import (
	"fmt"
	"net/http"
)

func init() {
	route("POST /v1/rounds", (*Server).handleOpen)
}

type openRequest struct {
	Name string `json:"name"`
}

// openReply returns the round ID and credential; the CLI formats the full link and credential URLs
// because the server does not know the external address used to reach it.
type openReply struct {
	Round      string `json:"round"`
	Credential string `json:"credential"`
	Text       string `json:"text"`
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	if !s.checkKey(w, r) {
		return
	}
	var req openRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Name == "" {
		reject(w, http.StatusBadRequest, "lead name is required (--name)")
		return
	}
	if why := nameProblem(req.Name); why != "" {
		reject(w, http.StatusBadRequest, why+"; round not opened")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()

	round := randomID(16)
	at := now()
	upto, err := lastLetterID(tx, r)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO rounds (id, created_at) VALUES (?, ?)`, round, at)
	}
	if err == nil {
		_, err = tx.ExecContext(r.Context(),
			`INSERT INTO members (round_id, name, role, read_upto, joined_at) VALUES (?, ?, ?, ?, ?)`,
			round, req.Name, roleLead, upto, at)
	}
	var cred string
	if err == nil {
		cred, err = newJoin(tx, r, round, req.Name)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	reply(w, openReply{
		Round:      round,
		Credential: cred,
		Text:       fmt.Sprintf("Opened round %s. You are the lead (%s). No workers have joined yet.", round, req.Name),
	})
}
