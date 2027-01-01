package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func hostTarget(t *testing.T) string {
	t.Helper()
	switch runtime.GOOS + "-" + runtime.GOARCH {
	case "darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64":
		return runtime.GOOS + "-" + runtime.GOARCH
	default:
		t.Skip("unsupported platform for setup-machine.sh")
		return ""
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type fakeRelease struct {
	srv      *httptest.Server
	version  string
	target   string
	checksum string
	binData  []byte
}

func newFakeRelease(t *testing.T, version string, overrideSum string) *fakeRelease {
	t.Helper()
	target := hostTarget(t)
	binData, err := os.ReadFile(rallyBin)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256Hex(binData)
	if overrideSum != "" {
		sum = overrideSum
	}
	fr := &fakeRelease{version: version, target: target, checksum: sum, binData: binData}
	fr.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/v" + version + "/"
		switch r.URL.Path {
		case prefix + "checksums.txt":
			fmt.Fprintf(w, "%s  rally-%s\n", fr.checksum, target)
		case prefix + "rally-" + target:
			_, _ = w.Write(fr.binData)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fr.srv.Close)
	return fr
}

func runSetup(t *testing.T, home, shell string, env []string, args ...string) Result {
	t.Helper()
	if shell == "" {
		shell = "sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	script := filepath.Join(repoRoot(t), "scripts", "setup-machine.sh")
	cmd := exec.CommandContext(ctx, shell, append([]string{script}, args...)...)
	cmd.Dir = repoRoot(t)
	cmd.Env = append([]string{"HOME=" + home, "PATH=/usr/bin:/bin"}, env...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	r := Result{Out: out.String(), Err: errb.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.Code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("failed running setup-machine.sh: %v", err)
	}
	return r
}

func keyFile(t *testing.T, content string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "rally-key.txt")
	if err := os.WriteFile(f, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func installedKeys(t *testing.T, home string) (content string, exists bool) {
	t.Helper()
	info, err := os.Stat(keysFile(home))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("keys file must be mode 0600, got %o", perm)
	}
	b, err := os.ReadFile(keysFile(home))
	if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

func TestSetupMachineDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := runSetup(t, home, "", nil,
		"--dry-run", "--version", "0.1.0",
		"--server", "http://127.0.0.1:8080",
		"--key-file", keyFile(t, "SECRET-dry\n"))
	mustOK(t, r, "dry-run")
	Contains(t, r.Out, "checksums.txt", "SHA256", "http://127.0.0.1:8080", "save opening key")
	NotContains(t, r.All(), "SECRET-dry")
	if files := homeFiles(t, home); len(files) != 0 {
		t.Errorf("--dry-run must not modify home: %q", files)
	}
}

func TestSetupMachineDownloadsVerifiesAndChecksServer(t *testing.T) {
	t.Parallel()
	s := StartServer(t, WithKey("SECRET-server-key"))
	fr := newFakeRelease(t, "0.1.0", "")
	home := t.TempDir()

	r := runSetup(t, home, "", nil,
		"--version", "0.1.0",
		"--release-base", fr.srv.URL,
		"--server", s.URL,
		"--key-file", keyFile(t, "SECRET-server-key\r\n"))
	mustOK(t, r, "setup with release download")
	Contains(t, r.Out, "SHA256 verified", "reachable: "+s.URL)
	NotContains(t, r.All(), "SECRET-server-key")

	got, exists := installedKeys(t, home)
	if !exists || got != s.URL+" SECRET-server-key\n" {
		t.Fatalf("unexpected keys file: exists=%v content=%q", exists, got)
	}
	mustOK(t, RunIn(t, home, "open", "--server", s.URL, "--name", "lead"), "open after setup")
}

func TestSetupMachineRejectsChecksumMismatchAndKeepsOldBinary(t *testing.T) {
	t.Parallel()
	badSum := strings.Repeat("0", 64)
	fr := newFakeRelease(t, "0.1.0", badSum)
	home := t.TempDir()
	localBin := filepath.Join(home, ".local", "bin", "rally")
	if err := os.MkdirAll(filepath.Dir(localBin), 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := []byte("#!/bin/sh\necho old-binary\n")
	if err := os.WriteFile(localBin, sentinel, 0o755); err != nil {
		t.Fatal(err)
	}

	r := runSetup(t, home, "", nil, "--version", "0.1.0", "--release-base", fr.srv.URL)
	Fails(t, r, "SHA256 mismatch", "existing binary untouched")

	after, err := os.ReadFile(localBin)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(sentinel) {
		t.Fatalf("existing binary was modified on checksum mismatch: %q", string(after))
	}
}

func TestSetupMachineOfflineBinFileAndNoAutoUpdate(t *testing.T) {
	t.Parallel()
	s := StartServer(t)
	home := t.TempDir()

	// Stub claude binary that writes settings.json with extraKnownMarketplaces.
	claude := filepath.Join(t.TempDir(), "claude")
	stub := `#!/bin/sh
case "$1 $2" in
  "plugin install")
    mkdir -p "${HOME}/.claude"
    [ -f "${HOME}/.claude/settings.json" ] || printf '%s\n' '{"extraKnownMarketplaces":{"rally":{"source":{"source":"git","url":"https://github.com/DoNotBugPlz/rally.git","ref":"main"}}}}' > "${HOME}/.claude/settings.json"
    ;;
esac
exit 0
`
	if err := os.WriteFile(claude, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	r := runSetup(t, home, "", []string{"RALLY_CLAUDE=" + claude},
		"--bin-file", rallyBin,
		"--server", s.URL)
	mustOK(t, r, "offline setup")
	Contains(t, r.Out, "installed from", "reachable: "+s.URL)

	settings, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	Contains(t, string(settings), "Bash(rally *)")
	NotContains(t, string(settings), `"autoUpdate": true`)
}

func TestSetupMachineKeyValidationAndPrintableASCII(t *testing.T) {
	t.Parallel()
	const server = "http://127.0.0.1:8080"
	good := keyFile(t, "SECRET-good\n")
	for name, c := range map[string]struct {
		args []string
		why  string
	}{
		"key before server":  {[]string{"--key-file", good, "--server", server}, "immediately follow"},
		"key separated":      {[]string{"--server", server, "--ref", "main", "--key-file", good}, "immediately follow"},
		"missing key file":   {[]string{"--server", server, "--key-file", filepath.Join(t.TempDir(), "missing")}, "unreadable"},
		"empty key file":     {[]string{"--server", server, "--key-file", keyFile(t, "\n")}, "empty"},
		"space in key":       {[]string{"--server", server, "--key-file", keyFile(t, "SECRET one\n")}, "printable ASCII"},
		"cjk in key":         {[]string{"--server", server, "--key-file", keyFile(t, "SECRET\u5bc6\n")}, "printable ASCII"},
		"fullwidth space":    {[]string{"--server", server, "--key-file", keyFile(t, "SECRET\u3000one\n")}, "printable ASCII"},
		"nul byte":           {[]string{"--server", server, "--key-file", keyFile(t, "SECRET\x00one\n")}, "printable ASCII"},
		"del byte":           {[]string{"--server", server, "--key-file", keyFile(t, "SECRET\x7fone\n")}, "printable ASCII"},
		"newline in keyfile": {[]string{"--server", server, "--key-file", keyFile(t, "SECRET-1\nSECRET-2\n")}, "printable ASCII"},
	} {
		home := t.TempDir()
		r := runSetup(t, home, "", nil, c.args...)
		if r.Code != 2 {
			t.Errorf("%s should exit 2:\n%s", name, r)
		}
		Contains(t, r.Err, "--key-file", c.why)
		NotContains(t, r.All(), "SECRET")
		if files := homeFiles(t, home); len(files) != 0 {
			t.Errorf("%s must not modify home: %q", name, files)
		}
	}

	// Verify every printable ASCII character works and replaces equivalent addresses.
	var allKey strings.Builder
	for c := '!'; c <= '~'; c++ {
		allKey.WriteRune(c)
	}
	s := StartServer(t, WithKey(allKey.String()))
	shells := []string{"sh"}
	if _, err := os.Stat("/bin/dash"); err == nil {
		shells = append(shells, "/bin/dash")
	}
	for _, sh := range shells {
		home := t.TempDir()
		upper := strings.Replace(byName(s.URL), "localhost", "LocalHost", 1)
		WriteKeys(t, home, "# comment\n"+upper+"/ OLD\n")
		r := runSetup(t, home, sh, nil, "--bin-file", rallyBin, "--server", byName(s.URL), "--key-file", keyFile(t, allKey.String()+"\n"))
		mustOK(t, r, "setup with printable ASCII under "+sh)
		got, _ := installedKeys(t, home)
		want := "# comment\n" + byName(s.URL) + " " + allKey.String() + "\n"
		if got != want {
			t.Errorf("%s: got %q, want %q", sh, got, want)
		}
	}
}
