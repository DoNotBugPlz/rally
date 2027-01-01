package server

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// POST /v1/rounds authenticates with Authorization: Bearer <key>.
// All other endpoints authenticate with Rally-Credential: <credential>.
const credentialHeader = "Rally-Credential"

type member struct {
	Round    string
	Name     string
	Role     string
	ReadUpto int64
	Cred     string
}

func (s *Server) checkKey(w http.ResponseWriter, r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.key)) != 1 {
		reject(w, http.StatusUnauthorized, "invalid server key; round not opened")
		return false
	}
	return true
}

func (s *Server) caller(w http.ResponseWriter, r *http.Request) *member {
	cred := r.Header.Get(credentialHeader)
	if cred == "" {
		reject(w, http.StatusUnauthorized, "missing credential: pass --as <credential> from open or join")
		return nil
	}
	var m member
	var leftBy sql.NullString
	err := s.db.QueryRowContext(r.Context(), `
		SELECT m.round_id, m.name, m.role, m.read_upto, m.left_by
		FROM joins j JOIN members m ON m.round_id = j.round_id AND m.name = j.name
		WHERE j.credential = ?`, cred).Scan(&m.Round, &m.Name, &m.Role, &m.ReadUpto, &leftBy)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, http.StatusUnauthorized, "server does not recognize this credential; use the credential returned by open or join")
		return nil
	}
	if err != nil {
		internal(w, err)
		return nil
	}
	m.Cred = cred
	why, err := replacedWhy(s.db, r, &m)
	if err != nil {
		internal(w, err)
		return nil
	}
	if why != "" {
		reject(w, http.StatusForbidden, why+"; command not executed")
		return nil
	}
	if leftBy.Valid {
		reject(w, http.StatusForbidden, leftWhy(m.Name, leftBy.String)+"; command not executed")
		return nil
	}
	return &m
}

// newJoin issues a fresh credential for name and supersedes any earlier session for that name.
func newJoin(tx *sql.Tx, r *http.Request, round, name string) (string, error) {
	cred := randomID(16)
	_, err := tx.ExecContext(r.Context(),
		`INSERT INTO joins (credential, round_id, name, created_at) VALUES (?, ?, ?, ?)`,
		cred, round, name, now())
	if err == nil {
		_, err = tx.ExecContext(r.Context(),
			`UPDATE members SET credential = ? WHERE round_id = ? AND name = ?`, cred, round, name)
	}
	return cred, err
}

func replacedWhy(q querier, r *http.Request, m *member) (string, error) {
	var latest string
	err := q.QueryRowContext(r.Context(),
		`SELECT credential FROM members WHERE round_id = ? AND name = ?`, m.Round, m.Name).Scan(&latest)
	if err != nil || latest == m.Cred {
		return "", err
	}
	return fmt.Sprintf("this session has been replaced: %s rejoined with the same name, so only the new session represents %s", m.Name, m.Name), nil
}

// stillCurrent re-checks that m's credential is still active inside read/close/clean transactions
// (which remain allowed after a round closes).
func stillCurrent(w http.ResponseWriter, tx *sql.Tx, r *http.Request, m *member) bool {
	why, err := replacedWhy(tx, r, m)
	if err != nil {
		internal(w, err)
		return false
	}
	if why != "" {
		reject(w, http.StatusForbidden, why+"; command not executed")
		return false
	}
	return true
}

func lastLetterID(tx *sql.Tx, r *http.Request) (int64, error) {
	var id int64
	err := tx.QueryRowContext(r.Context(), `SELECT COALESCE(MAX(id), 0) FROM letters`).Scan(&id)
	return id, err
}
