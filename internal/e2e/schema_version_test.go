package e2e

import (
	"database/sql"
	"os/exec"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// A newly initialized database records PRAGMA user_version = 1 and can be reopened across restarts.
func TestSchemaInitializesUserVersionOne(t *testing.T) {
	data := filepath.Join(t.TempDir(), "rally.db")
	s := StartServer(t, WithDataFile(data))
	lead := OpenRound(t, s, "lead")
	s.Stop()

	db, err := sql.Open("sqlite", data)
	if err != nil {
		t.Fatal(err)
	}
	var uv int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&uv); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	if uv != 1 {
		t.Fatalf("expected PRAGMA user_version = 1, got %d", uv)
	}

	s2 := StartServer(t, WithDataFile(data))
	moved := &Member{Name: lead.Name, Cred: lead.Cred[:len(lead.Cred)-len(lead.Cred)]}
	_ = moved
	r := Run(t, "status", "--as", s2.URL+lead.Cred[len(s.URL):])
	mustOK(t, r, "status after restart")
	Contains(t, r.Out, "lead (lead)")
}

// Existing unversioned databases (such as legacy incompatible schemas) are rejected on startup.
func TestSchemaRejectsLegacyUnversionedDatabase(t *testing.T) {
	data := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE members (round_id TEXT, name TEXT, role TEXT CHECK (role IN ('old_lead', 'old_worker')))`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	cmd := exec.Command(rallyBin, "serve", "--listen", "127.0.0.1:0", "--data", data, "--key", testKey)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("server should reject legacy unversioned DB, stdout/stderr:\n%s", out)
	}
	Contains(t, string(out), "incompatible database schema", "legacy unversioned")
}

// Databases with an unknown PRAGMA user_version are rejected on startup.
func TestSchemaRejectsUnsupportedUserVersion(t *testing.T) {
	data := filepath.Join(t.TempDir(), "future.db")
	db, err := sql.Open("sqlite", data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 99`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	cmd := exec.Command(rallyBin, "serve", "--listen", "127.0.0.1:0", "--data", data, "--key", testKey)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("server should reject user_version 99, stdout/stderr:\n%s", out)
	}
	Contains(t, string(out), "incompatible database schema version 99", "expected 1")
}
