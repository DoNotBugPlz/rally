package server

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
)

// Announcements are sent to everyone present in the round except the sender.
// One row is stored in letters with recipient = toEveryone; individual recipients
// are recorded in announce_audience so later joiners do not receive old announcements.
const toEveryone = ""

// announceAudience returns all currently present members except sender.
func announceAudience(tx *sql.Tx, r *http.Request, round, sender string) ([]string, error) {
	ms, err := presentMembers(tx, r, round)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range ms {
		if p.Name != sender {
			names = append(names, p.Name)
		}
	}
	return names, nil
}

// saveAudience records the recipients for an announcement letter ID.
func saveAudience(tx *sql.Tx, r *http.Request, letterID int64, names []string) error {
	for _, n := range names {
		if _, err := tx.ExecContext(r.Context(),
			`INSERT INTO announce_audience (letter_id, name) VALUES (?, ?)`, letterID, n); err != nil {
			return err
		}
	}
	return nil
}

// announceEcho formats the confirmation line after sending an announcement.
func announceEcho(id int64, names []string) string {
	if len(names) == 0 {
		return fmt.Sprintf("Saved announce (#%d), but no one else is present to receive it.", id)
	}
	return fmt.Sprintf("Sent announce (#%d) to everyone present: %s. Balls unchanged.", id, strings.Join(names, ", "))
}
