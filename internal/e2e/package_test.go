package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func runCmdIn(t *testing.T, cmdPath, home string, args ...string) Result {
	t.Helper()
	cmd := exec.Command(cmdPath, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	r := Result{Out: out.String(), Err: errb.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.Code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("failed running %s: %v", cmdPath, err)
	}
	return r
}

func TestShimDelegatesToInstalledBinaryAndNeverDownloads(t *testing.T) {
	repo := repoRoot(t)
	shimPath := filepath.Join(repo, "bin", "rally")

	// Missing ~/.local/bin/rally: prints install instructions and exits 1.
	emptyHome := t.TempDir()
	r := runCmdIn(t, shimPath, emptyHome, "version")
	if r.Code != 1 {
		t.Fatalf("expected exit 1 when local binary is missing, got %d:\n%s", r.Code, r)
	}
	Contains(t, r.Err, "local binary not found", "never downloads", "setup-machine.sh")

	// Present ~/.local/bin/rally: forwards arguments verbatim.
	home := t.TempDir()
	localBin := filepath.Join(home, ".local", "bin", "rally")
	if err := os.MkdirAll(filepath.Dir(localBin), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\necho \"delegated:$*\"\n"
	if err := os.WriteFile(localBin, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	r = runCmdIn(t, shimPath, home, "status", "--as", "abc")
	if r.Code != 0 || strings.TrimSpace(r.Out) != "delegated:status --as abc" {
		t.Fatalf("unexpected shim output:\n%s", r)
	}
}

func TestManifestsMatchVersionAndBuildReleaseScript(t *testing.T) {
	repo := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(repo, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(raw))
	if version == "" {
		t.Fatal("VERSION is empty")
	}
	for _, m := range []string{
		".claude-plugin/plugin.json",
		".codex-plugin/plugin.json",
		".antigravity-plugin/plugin.json",
	} {
		var manifest struct{ Version string }
		b, err := os.ReadFile(filepath.Join(repo, m))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &manifest); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
		if manifest.Version != version {
			t.Errorf("%s has version %q, VERSION is %q", m, manifest.Version, version)
		}
	}

	dist := t.TempDir()
	build := exec.Command("sh", filepath.Join(repo, "scripts", "build-release.sh"), dist)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build-release.sh failed: %v\n%s", err, out)
	}
	for _, f := range []string{
		"rally-darwin-arm64",
		"rally-darwin-amd64",
		"rally-linux-amd64",
		"rally-linux-arm64",
		"checksums.txt",
		"LICENSE",
		"THIRD_PARTY_LICENSES.txt",
	} {
		if _, err := os.Stat(filepath.Join(dist, f)); err != nil {
			t.Errorf("missing release artifact %s: %v", f, err)
		}
	}
	chk := exec.Command("sh", "-c", "cd \"$1\" && (sha256sum -c checksums.txt 2>/dev/null || shasum -a 256 -c checksums.txt)", "sh", dist)
	if out, err := chk.CombinedOutput(); err != nil {
		t.Fatalf("checksum verification failed: %v\n%s", err, out)
	}
	r := runCmdIn(t, filepath.Join(dist, "rally-"+hostTarget(t)), t.TempDir(), "version")
	if r.Code != 0 || strings.TrimSpace(r.Out) != "rally "+version {
		t.Fatalf("expected rally %s, got:\n%s", version, r)
	}
}
