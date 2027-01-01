// Package server implements the Rally HTTP server: storing messages, moving balls,
// and waking waiting clients when new mail arrives.
// Each concern lives in its own file and registers HTTP routes in init().
package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver so CGO_ENABLED=0 builds work across platforms.
)

// schemaVersion is stored in SQLite PRAGMA user_version.
const schemaVersion = 1

// serverHeader lets clients confirm they reached a real Rally server.
const serverHeader = "Rally-Server"

// Config holds server startup options.
type Config struct {
	Listen    string        // Listen address, e.g. 127.0.0.1:8080; port 0 picks an ephemeral port.
	Data      string        // Path to the SQLite database file.
	Key       string        // Server opening key required only by POST /v1/rounds.
	WaitLimit time.Duration // Maximum duration the server holds a /v1/wait request.
	KeepAlive time.Duration // Interval for writing a keepalive space during /v1/wait; 0 disables it.
}

// Server represents a running Rally server instance.
type Server struct {
	db        *sql.DB
	key       string
	waitLimit time.Duration
	keepAlive time.Duration
	hub       *hub
	listening *listening
}

//go:embed schema.sql
var schema string

type handler func(s *Server, w http.ResponseWriter, r *http.Request)

var routes = map[string]handler{}

// route registers an HTTP handler using net/http pattern syntax (e.g. "POST /v1/send").
func route(pattern string, h handler) {
	if _, dup := routes[pattern]; dup {
		panic("duplicate route: " + pattern)
	}
	routes[pattern] = h
}

// initSchema checks PRAGMA user_version and initializes empty databases.
// Existing unversioned databases (e.g. legacy incompatible schemas) are rejected immediately.
func initSchema(ctx context.Context, db *sql.DB) error {
	var userVersion int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	var tableCount int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&tableCount); err != nil {
		return fmt.Errorf("inspect tables: %w", err)
	}
	if userVersion == 0 && tableCount > 0 {
		return fmt.Errorf("incompatible database schema: found legacy unversioned tables (expected schema version %d); start with a fresh --data file", schemaVersion)
	}
	if userVersion != 0 && userVersion != schemaVersion {
		return fmt.Errorf("incompatible database schema version %d (expected %d)", userVersion, schemaVersion)
	}
	if userVersion == schemaVersion {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema init: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("create tables: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema init: %w", err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}
	return nil
}

// Run opens the database, binds the listener, writes a readiness line to ready,
// and serves requests until ctx is canceled.
func Run(ctx context.Context, cfg Config, ready io.Writer) error {
	if cfg.Key == "" {
		return fmt.Errorf("missing server key (--key or RALLY_KEY)")
	}
	if cfg.Data == "" {
		return fmt.Errorf("missing database file (--data)")
	}
	// secure_delete zeroes freed pages so clean actually removes message bodies from the file.
	// Journal mode stays DELETE (default) to avoid leaving WAL sidecar files when copying the DB.
	// Escape %, ?, and # so file: URI parsing preserves literal paths.
	path := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(cfg.Data)
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=secure_delete(1)")
	if err != nil {
		return err
	}
	defer db.Close()
	// Single connection serializes writes in arrival order and avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	if err := initSchema(ctx, db); err != nil {
		return err
	}

	s := &Server{db: db, key: cfg.Key, waitLimit: cfg.WaitLimit, keepAlive: cfg.KeepAlive, hub: newHub(), listening: newListening()}
	mux := http.NewServeMux()
	for p, h := range routes {
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) { h(s, w, r) })
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	fmt.Fprintf(ready, "Rally server listening on http://%s (data: %s, wait-limit: %s)\n", ln.Addr(), cfg.Data, cfg.WaitLimit)

	hs := &http.Server{Handler: mux}
	go func() {
		<-ctx.Done()
		_ = hs.Close()
	}()
	if err := hs.Serve(ln); err != http.ErrServerClosed {
		return err
	}
	return nil
}

// reply sends a JSON success response.
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set(serverHeader, "1")
	_ = json.NewEncoder(w).Encode(v)
}

// reject sends a JSON error response whose message the CLI prints verbatim before exiting non-zero.
func reject(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set(serverHeader, "1")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// internal sends a 500 response for unexpected server errors.
func internal(w http.ResponseWriter, err error) {
	reject(w, http.StatusInternalServerError, "server error: "+err.Error())
}

// decode parses JSON from the request body. On failure it writes a 400 response and returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		reject(w, http.StatusBadRequest, "invalid JSON request body: "+err.Error())
		return false
	}
	return true
}

func randomID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
