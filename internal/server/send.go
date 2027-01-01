package server

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
)

func init() {
	route("POST /v1/send", (*Server).handleSend)
}

type sendRequest struct {
	Type     string `json:"type"`
	To       string `json:"to"`
	Body     string `json:"body"`
	KeepBall bool   `json:"keep_ball"`
}

// handleSend validates the recipient, stores the message, and moves the ball in one transaction.
func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	m := s.caller(w, r)
	if m == nil {
		return
	}
	var req sendRequest
	if !decode(w, r, &req) {
		return
	}
	rule, ok := letterRules[req.Type]
	if !ok {
		reject(w, http.StatusBadRequest, fmt.Sprintf("unknown message type %q; message not sent. Valid types: %s",
			req.Type, strings.Join(letterTypes, ", ")))
		return
	}
	if rule.From != "" && m.Role != rule.From {
		reject(w, http.StatusForbidden, fmt.Sprintf("%s can only be sent by a %s, and you are a %s; message not sent", req.Type, rule.From, m.Role))
		return
	}
	if rule.ToAll && req.To != "" {
		reject(w, http.StatusBadRequest, fmt.Sprintf("%s goes to everyone present and cannot take --to; message not sent", req.Type))
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()

	if why, err := gone(tx, r, m); err != nil || why != "" {
		if err != nil {
			internal(w, err)
		} else {
			reject(w, http.StatusConflict, why+"; message not sent")
		}
		return
	}
	lead, err := leadName(tx, r, m.Round)
	if err != nil {
		internal(w, err)
		return
	}
	var to, worker string
	var audience []string
	if rule.ToAll {
		to = toEveryone
		audience, err = announceAudience(tx, r, m.Round, m.Name)
	} else {
		var why string
		to, worker, why, err = recipient(tx, r, m, lead, req.To)
		if err == nil && why != "" {
			reject(w, http.StatusBadRequest, why+"; message not sent")
			return
		}
	}
	if err != nil {
		internal(w, err)
		return
	}

	res, err := tx.ExecContext(r.Context(),
		`INSERT INTO letters (round_id, sender, recipient, type, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.Round, m.Name, to, req.Type, req.Body, now())
	if err != nil {
		internal(w, err)
		return
	}
	id, _ := res.LastInsertId()

	var head, tail string
	heardBy := audience
	if rule.ToAll {
		if err := saveAudience(tx, r, id, audience); err != nil {
			internal(w, err)
			return
		}
		head = announceEcho(id, audience)
	} else {
		heardBy = []string{to}
		passTo := rule.Ball
		if req.KeepBall {
			passTo = ""
		}
		if err := moveBall(tx, r, m.Round, worker, passTo); err != nil {
			internal(w, err)
			return
		}
		ls, err := linesOf(tx, r, m.Round, worker)
		if err != nil || len(ls) != 1 {
			internal(w, fmt.Errorf("cannot read line for %s: %v", worker, err))
			return
		}
		kept := ""
		if req.KeepBall && rule.Ball != "" {
			kept = " Ball kept."
		}
		head = fmt.Sprintf("Sent %s (#%d) to %s.%s", req.Type, id, to, kept)
		tail = ballLine(ls[0], lead, m.Name)
	}
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	// Check listening state before waking waiters, otherwise the waiter may already have exited.
	heard := s.heardLine(m.Round, heardBy)
	s.hub.poke(m.Round)

	text := head
	for _, part := range []string{heard, tail} {
		if part != "" {
			text += "\n" + part
		}
	}
	reply(w, map[string]string{"text": text})
}

func recipient(tx *sql.Tx, r *http.Request, m *member, lead, to string) (name, worker, why string, err error) {
	if m.Role == roleWorker {
		if to != "" && to != lead {
			return "", "", fmt.Sprintf("workers can only send to the lead (%s), not %s", lead, to), nil
		}
		return lead, m.Name, "", nil
	}
	if to == "" {
		return "", "", "lead must specify a worker recipient with --to", nil
	}
	role, present, err := presentRole(tx, r, m.Round, to)
	if err != nil {
		return "", "", "", err
	}
	if role == "" {
		return "", "", fmt.Sprintf("recipient %s is not in this round", to), nil
	}
	if role != roleWorker {
		return "", "", fmt.Sprintf("recipient %s is not a worker", to), nil
	}
	if !present {
		return "", "", fmt.Sprintf("recipient %s has left this round", to), nil
	}
	return to, to, "", nil
}
