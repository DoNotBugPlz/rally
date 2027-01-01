package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Presence checks live in this file: whether a member is present, who is present,
// and whether a round is closed. Present means joined, not left (left_at IS NULL),
// and the round is still open.

// Presence events stored as letters addressed to the lead.
// Senders cannot emit these types through /v1/send.
const (
	eventJoin  = "joined"
	eventLeave = "left"
	eventSwap  = "reconnected"
)

const closedWhy = "this round is closed"

// leftWhy explains why a departed member cannot act.
func leftWhy(name, leftBy string) string {
	if leftBy == name {
		return "you have left this round and are no longer present. Rejoin with the link and the same name to return"
	}
	return fmt.Sprintf("you were removed from this round by the lead (%s) and are no longer present. Rejoin with the link and the same name to return", leftBy)
}

func roundClosed(q querier, r *http.Request, round string) (bool, error) {
	var closed bool
	err := q.QueryRowContext(r.Context(),
		`SELECT closed_at IS NOT NULL FROM rounds WHERE id = ?`, round).Scan(&closed)
	return closed, err
}

// gone checks whether m can still mutate this round (not replaced, not closed, not left).
func gone(q querier, r *http.Request, m *member) (why string, err error) {
	if why, err := replacedWhy(q, r, m); err != nil || why != "" {
		return why, err
	}
	closed, err := roundClosed(q, r, m.Round)
	if err != nil {
		return "", err
	}
	if closed {
		return closedWhy, nil
	}
	var leftBy sql.NullString
	if err := q.QueryRowContext(r.Context(),
		`SELECT left_by FROM members WHERE round_id = ? AND name = ?`, m.Round, m.Name).Scan(&leftBy); err != nil {
		return "", err
	}
	if leftBy.Valid {
		return leftWhy(m.Name, leftBy.String), nil
	}
	return "", nil
}

// unreadEvents summarizes unread presence events for m (e.g. " (events: alice joined, bob left)").
func unreadEvents(q querier, r *http.Request, m *member) (string, error) {
	rows, err := q.QueryContext(r.Context(),
		`SELECT sender, type FROM letters WHERE `+unreadWhere+` AND type IN (?3, ?4, ?5) ORDER BY id`,
		m.Round, m.Name, eventJoin, eventLeave, eventSwap)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var who, typ string
		if err := rows.Scan(&who, &typ); err != nil {
			return "", err
		}
		list = append(list, who+" "+typ)
	}
	if err := rows.Err(); err != nil || len(list) == 0 {
		return "", err
	}
	return " (events: " + strings.Join(list, ", ") + ")", nil
}

// rejoin restores a previously departed worker under the same name, keeping their line and cursor.
func rejoin(tx *sql.Tx, r *http.Request, round, name string) (back bool, err error) {
	res, err := tx.ExecContext(r.Context(), `
		UPDATE members SET left_at = NULL, left_by = NULL
		WHERE round_id = ? AND name = ? AND role = ? AND left_at IS NOT NULL`, round, name, roleWorker)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// noteToLead records a presence event letter for the lead so it wakes wait and appears in read.
func noteToLead(tx *sql.Tx, r *http.Request, round, lead, who, event, body string) error {
	_, err := tx.ExecContext(r.Context(),
		`INSERT INTO letters (round_id, sender, recipient, type, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		round, who, lead, event, body, now())
	return err
}

type presentMember struct {
	Name string
	Role string
}

// presentRole returns the member's role and whether they are currently present.
// If the member has never joined, role is empty and present is false.
func presentRole(q querier, r *http.Request, round, name string) (role string, present bool, err error) {
	err = q.QueryRowContext(r.Context(), `
		SELECT m.role, m.left_at IS NULL AND r.closed_at IS NULL
		FROM members m JOIN rounds r ON r.id = m.round_id
		WHERE m.round_id = ? AND m.name = ?`, round, name).Scan(&role, &present)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, present, nil
}

// presentMembers lists currently present members in join order. Empty when the round is closed.
func presentMembers(q querier, r *http.Request, round string) ([]presentMember, error) {
	rows, err := q.QueryContext(r.Context(), `
		SELECT m.name, m.role FROM members m JOIN rounds r ON r.id = m.round_id
		WHERE m.round_id = ? AND m.left_at IS NULL AND r.closed_at IS NULL ORDER BY m.rowid`, round)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []presentMember
	for rows.Next() {
		var p presentMember
		if err := rows.Scan(&p.Name, &p.Role); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
