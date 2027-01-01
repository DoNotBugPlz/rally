package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestUnreadableServersListPointsAtSandbox(t *testing.T) {
	home := WriteServers(t, "http://example.test\n")
	f := serversFile(home)
	if err := os.Chmod(f, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f, 0o600) })
	if _, err := os.ReadFile(f); err == nil {
		t.Skip("current user can still read chmod 0 files (e.g. root)")
	}
	r := RunIn(t, home, "status", "--as", "http://example.test/rounds/a/c")
	if r.Code != 1 {
		t.Fatalf("expected exit 1, got %d: %s", r.Code, r.All())
	}
	Contains(t, r.All(), "cannot read allowlist", "was not sent", "run outside the sandbox")
	if strings.Contains(r.All(), "Ask the user to fix") || strings.Contains(r.All(), "check rally status") {
		t.Fatalf("unexpected wording for pre-request unreadable allowlist: %s", r.All())
	}
}

func TestUnreadableServersListOnRedirectSaysRequestMayHaveArrived(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer target.Close()
	jump := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer jump.Close()
	home := WriteServers(t, target.URL+"\n")
	f := serversFile(home)
	if err := os.Chmod(f, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f, 0o600) })
	if _, err := os.ReadFile(f); err == nil {
		t.Skip("current user can still read chmod 0 files (e.g. root)")
	}
	r := RunIn(t, home, "status", "--as", jump.URL+"/rounds/a/c")
	if r.Code != 1 {
		t.Fatalf("expected exit 1, got %d: %s", r.Code, r.All())
	}
	Contains(t, r.All(), "did not follow redirect", "already received this request", "rally status")
}
