package server

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (s *Server) readSections(r *http.Request, round, only string, b *strings.Builder) error {
	if err := s.memberReads(r, round, only, b); err != nil {
		return err
	}
	if only != "" {
		return nil
	}
	return s.announceReads(r, round, b)
}

func (s *Server) memberReads(r *http.Request, round, only string, b *strings.Builder) error {
	ms, err := readListMembers(s.db, r, round)
	if err != nil {
		return err
	}
	b.WriteString("Read cursors:\n")
	for _, p := range ms {
		if only != "" && p.Name != only {
			continue
		}
		var last sql.NullInt64
		if err := s.db.QueryRowContext(r.Context(),
			`SELECT MAX(id) FROM letters WHERE `+addressedTo+` AND id <= (
				SELECT read_upto FROM members WHERE round_id = ?1 AND name = ?2)`, round, p.Name).Scan(&last); err != nil {
			return err
		}
		unread, err := unreadLine(s.db, r, round, p.Name)
		if err != nil {
			return err
		}
		pos := "nothing read yet"
		if last.Valid {
			pos = fmt.Sprintf("read through #%d", last.Int64)
		}
		fmt.Fprintf(b, "  %s: %s%s\n", p.Name, pos, unread)
	}
	return nil
}

func unreadLine(q querier, r *http.Request, round, name string) (string, error) {
	var n int
	var oldest sql.NullString
	if err := q.QueryRowContext(r.Context(), `
		SELECT COUNT(*), (SELECT created_at FROM letters WHERE `+unreadWhere+` ORDER BY id LIMIT 1)
		FROM letters WHERE `+unreadWhere, round, name).Scan(&n, &oldest); err != nil || n == 0 {
		return "", err
	}
	at, err := time.Parse(time.RFC3339Nano, oldest.String)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(", %d unread (oldest waiting %s)", n, spell(time.Since(at))), nil
}

func readListMembers(q querier, r *http.Request, round string) ([]presentMember, error) {
	closed, err := roundClosed(q, r, round)
	if err != nil {
		return nil, err
	}
	if !closed {
		return presentMembers(q, r, round)
	}
	rows, err := q.QueryContext(r.Context(),
		`SELECT name, role FROM members WHERE round_id = ? ORDER BY rowid`, round)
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

func (s *Server) announceReads(r *http.Request, round string, b *strings.Builder) error {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id FROM (
			SELECT id FROM letters WHERE round_id = ? AND recipient = ? ORDER BY id DESC LIMIT ?
		) ORDER BY id`, round, toEveryone, recentCount)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}

	fmt.Fprintf(b, "Announcements (up to %d recent):\n", recentCount)
	for _, id := range ids {
		read, unread, err := s.announceReaders(r, round, id)
		if err != nil {
			return err
		}
		var parts []string
		if len(read) > 0 {
			parts = append(parts, "read: "+strings.Join(read, ", "))
		}
		if len(unread) > 0 {
			parts = append(parts, "unread: "+strings.Join(unread, ", "))
		}
		if len(parts) == 0 {
			parts = append(parts, "no one else was present")
		}
		fmt.Fprintf(b, "  #%d announce: %s\n", id, strings.Join(parts, "; "))
	}
	return nil
}

func (s *Server) announceReaders(r *http.Request, round string, letterID int64) (read, unread []string, err error) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT a.name, m.read_upto >= a.letter_id
		FROM announce_audience a JOIN members m ON m.round_id = ? AND m.name = a.name
		WHERE a.letter_id = ? ORDER BY m.rowid`, round, letterID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var done bool
		if err := rows.Scan(&name, &done); err != nil {
			return nil, nil, err
		}
		if done {
			read = append(read, name)
		} else {
			unread = append(unread, name)
		}
	}
	return read, unread, rows.Err()
}
