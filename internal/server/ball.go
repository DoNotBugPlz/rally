package server

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
)

// All ball mutations live in this file: newLine, moveBall, and clearBalls.
// Callers invoke them only inside the same transaction as the triggering state change.

const (
	roleLead   = "lead"
	roleWorker = "worker"
)

// querier is satisfied by both *sql.DB and *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// line represents the conversation line between the lead and one worker.
// Ball is either roleLead or roleWorker.
type line struct {
	Worker string
	Ball   string
	Left   bool // True when the worker has left; the line remains with the ball on the lead.
}

// newLine creates a line when a worker first joins, starting with the ball on the lead.
func newLine(tx *sql.Tx, r *http.Request, round, worker string) error {
	_, err := tx.ExecContext(r.Context(),
		`INSERT INTO lines (round_id, worker, ball) VALUES (?, ?, ?)`, round, worker, roleLead)
	return err
}

// moveBall moves the ball on worker's line to target (roleLead or roleWorker).
// An empty target leaves the ball where it is.
func moveBall(tx *sql.Tx, r *http.Request, round, worker, to string) error {
	if to == "" {
		return nil
	}
	res, err := tx.ExecContext(r.Context(),
		`UPDATE lines SET ball = ? WHERE round_id = ? AND worker = ?`, to, round, worker)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("line not found for worker %s", worker)
	}
	return nil
}

// clearBalls removes all lines (and therefore balls) when closing a round.
func clearBalls(tx *sql.Tx, r *http.Request, round string) error {
	_, err := tx.ExecContext(r.Context(), `DELETE FROM lines WHERE round_id = ?`, round)
	return err
}

const closedBalls = "This round is closed: all lines and balls have been cleared."

// linesOf returns lines for a round; non-empty worker filters to that worker's line.
func linesOf(q querier, r *http.Request, round, worker string) ([]line, error) {
	rows, err := q.QueryContext(r.Context(), `
		SELECT l.worker, l.ball, m.left_at IS NOT NULL FROM lines l
		JOIN members m ON m.round_id = l.round_id AND m.name = l.worker
		WHERE l.round_id = ? AND (? = '' OR l.worker = ?)
		ORDER BY m.joined_at, l.worker`, round, worker, worker)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []line
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.Worker, &l.Ball, &l.Left); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ballLine formats who currently holds the ball on a line.
// When holder matches viewer, it prints "you"; an empty viewer always prints the role and name.
func ballLine(l line, lead, viewer string) string {
	holder := l.Worker
	if l.Ball == roleLead {
		holder = lead
	}
	who := fmt.Sprintf("%s (%s)", l.Ball, holder)
	if holder == viewer {
		who = "you"
	}
	if l.Left {
		return fmt.Sprintf("line %s: ball with %s (worker left)", l.Worker, who)
	}
	return fmt.Sprintf("line %s: ball with %s", l.Worker, who)
}

// ballSummary renders the lines visible to m: all lines for the lead, or only their own for a worker.
func ballSummary(q querier, r *http.Request, m *member) (string, error) {
	lead, err := leadName(q, r, m.Round)
	if err != nil {
		return "", err
	}
	only := ""
	if m.Role == roleWorker {
		only = m.Name
	}
	ls, err := linesOf(q, r, m.Round, only)
	if err != nil {
		return "", err
	}
	if len(ls) == 0 {
		closed, err := roundClosed(q, r, m.Round)
		if err != nil || closed {
			return closedBalls, err
		}
		return "No lines yet: no workers have joined.", nil
	}
	var b strings.Builder
	for i, l := range ls {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(ballLine(l, lead, m.Name))
	}
	return b.String(), nil
}
