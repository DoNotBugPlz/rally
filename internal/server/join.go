package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
)

func init() {
	route("POST /v1/rounds/{round}/join", (*Server).handleJoin)
}

type joinRequest struct {
	Name string `json:"name"`
}

type joinReply struct {
	Credential string `json:"credential"`
	Text       string `json:"text"`
}

// handleJoin joins a round by link ID and name. No server key is required because
// the unguessable round ID scopes access to this single round.
func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req joinRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Name == "" {
		reject(w, http.StatusBadRequest, "member name is required (--name)")
		return
	}
	round := r.PathValue("round")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()

	lead, err := leadName(tx, r, round)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, http.StatusNotFound, "round not found on server: "+round)
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if closed, err := roundClosed(tx, r, round); err != nil || closed {
		if err != nil {
			internal(w, err)
		} else {
			reject(w, http.StatusConflict, "this round is closed; cannot join")
		}
		return
	}
	back, err := rejoin(tx, r, round, req.Name)
	if err != nil {
		internal(w, err)
		return
	}
	var again bool
	if !back {
		role, present, err := presentRole(tx, r, round, req.Name)
		if err != nil {
			internal(w, err)
			return
		}
		if present && role == roleLead {
			s.leadRejoin(w, r, tx, round, req.Name)
			return
		}
		again = present
	}
	if !back && !again {
		if why := nameProblem(req.Name); why != "" {
			reject(w, http.StatusBadRequest, why+"; not joined")
			return
		}
		upto, err := lastLetterID(tx, r)
		if err == nil {
			_, err = tx.ExecContext(r.Context(),
				`INSERT INTO members (round_id, name, role, read_upto, joined_at) VALUES (?, ?, ?, ?, ?)`,
				round, req.Name, roleWorker, upto, now())
		}
		if err == nil {
			err = newLine(tx, r, round, req.Name)
		}
		if err != nil {
			internal(w, err)
			return
		}
	}
	cred, err := newJoin(tx, r, round, req.Name)
	head, event, note := "Joined round", eventJoin, req.Name+" joined this round."
	switch {
	case back:
		head, note = "Rejoined round", req.Name+" rejoined this round on their previous line."
	case again:
		head, event, note = "Rejoined round", eventSwap,
			req.Name+" reconnected with the same name; the ball and unread messages stayed with this name, and the previous session is now revoked."
	}
	if err == nil {
		err = noteToLead(tx, r, round, lead, req.Name, event, note)
	}
	var ls []line
	if err == nil {
		ls, err = linesOf(tx, r, round, req.Name)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.hub.poke(round)
	reply(w, joinReply{
		Credential: cred,
		Text: fmt.Sprintf("%s %s. You are a worker (%s). Lead is %s.%s\n%s",
			head, round, req.Name, lead, againNote(again), ballLine(ls[0], lead, req.Name)),
	})
}

func (s *Server) leadRejoin(w http.ResponseWriter, r *http.Request, tx *sql.Tx, round, name string) {
	cred, err := newJoin(tx, r, round, name)
	var balls string
	if err == nil {
		balls, err = ballSummary(tx, r, &member{Round: round, Name: name, Role: roleLead})
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.hub.poke(round)
	reply(w, joinReply{
		Credential: cred,
		Text:       fmt.Sprintf("Rejoined round %s. You are the lead (%s).%s\n%s", round, name, againNote(true), balls),
	})
}

// leadName returns the lead's name for round, or sql.ErrNoRows if round does not exist.
func leadName(q querier, r *http.Request, round string) (string, error) {
	var name string
	err := q.QueryRowContext(r.Context(),
		`SELECT name FROM members WHERE round_id = ? AND role = ?`, round, roleLead).Scan(&name)
	return name, err
}

func againNote(again bool) string {
	if !again {
		return ""
	}
	return " The previous session for this name is now revoked."
}
