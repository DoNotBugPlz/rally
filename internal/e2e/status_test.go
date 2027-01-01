package e2e

import "testing"

func TestStatusShowsMembersBallsAndRecentLetters(t *testing.T) {
	s := StartServer(t)
	lead := OpenRound(t, s, "lead")
	alice := Join(t, lead.Link, "alice")
	Join(t, lead.Link, "bob")

	mustOK(t, lead.Send(t, "assign", "alice", "do #12 and #13\nread GLOSSARY.md first"), "assign")
	mustOK(t, alice.Send(t, "deliver", "", "#12 done"), "deliver")

	st := lead.OK(t, "status")
	Contains(t, st,
		"lead (lead)", "alice (worker)", "bob (worker)",
		"line alice: ball with lead (lead)", "line bob: ball with lead (lead)",
		"lead -> alice assign: do #12 and #13",
		"alice -> lead deliver: #12 done",
	)
	NotContains(t, st, "read GLOSSARY.md first")

	st = alice.OK(t, "status")
	Contains(t, st,
		"lead (lead)", "alice (worker)", "bob (worker)",
		"line alice: ball with lead (lead)",
		"lead -> alice assign: do #12 and #13",
		"alice -> lead deliver: #12 done",
	)
	NotContains(t, st, "line bob", "read GLOSSARY.md first")
}
