package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataFileNameWithQuestionMark(t *testing.T) { dataFileSurvivesRestart(t, "rally?v=1.db") }

func TestDataFileNameWithHash(t *testing.T) { dataFileSurvivesRestart(t, "rally#1.db") }

func dataFileSurvivesRestart(t *testing.T, name string) {
	data := filepath.Join(t.TempDir(), name)
	s := StartServer(t, WithDataFile(data))
	lead := OpenRound(t, s, "lead")
	Join(t, lead.Link, "alice")
	s.Stop()

	if _, err := os.Stat(data); err != nil {
		t.Fatalf("data file %s missing: %v", data, err)
	}
	again := StartServer(t, WithDataFile(data))
	moved := &Member{Name: lead.Name, Cred: strings.Replace(lead.Cred, s.URL, again.URL, 1)}
	Contains(t, moved.OK(t, "status"), "lead (lead)", "alice (worker)")
}
