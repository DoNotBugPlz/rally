package server

import (
	"fmt"
	"unicode"
)

// letterRule defines who can send a message type and how it moves the ball.
type letterRule struct {
	From  string // roleLead, roleWorker, or empty for either role.
	Ball  string // Target ball holder (roleLead, roleWorker), or empty to leave the ball unchanged.
	ToAll bool   // True for announcements delivered to every present member except the sender.
}

var letterRules = map[string]letterRule{
	"assign":   {From: roleLead, Ball: roleWorker},
	"reply":    {From: roleLead, Ball: roleWorker},
	"revise":   {From: roleLead, Ball: roleWorker},
	"accept":   {From: roleLead, Ball: roleWorker},
	"announce": {From: roleLead, ToAll: true},
	"ask":      {From: roleWorker, Ball: roleLead},
	"deliver":  {From: roleWorker, Ball: roleLead},
	"note":     {},
}

// letterTypes lists valid message types in canonical display order.
var letterTypes = []string{"assign", "reply", "revise", "accept", "announce", "ask", "deliver", "note"}

// nameProblem checks whether a member name is safe to pass unquoted on the command line:
// Unicode letters, digits, '-', '_', or '.', between 1 and 32 runes.
func nameProblem(name string) string {
	n := 0
	for _, r := range name {
		n++
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.') {
			n = -1
			break
		}
	}
	if n < 1 || n > 32 {
		return fmt.Sprintf("name must be 1-32 characters using only letters, digits, '-', '_', or '.': %q", name)
	}
	return ""
}
