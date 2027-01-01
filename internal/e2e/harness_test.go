package e2e

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var rallyBin string

const testKey = "test-key"

var testHome string

func rallyEnv(home string) []string { return append(os.Environ(), "HOME="+home) }

func serversFile(home string) string { return filepath.Join(home, ".config", "rally", "servers") }

func keysFile(home string) string { return filepath.Join(home, ".config", "rally", "keys") }

func WriteKeys(t *testing.T, home, content string) {
	t.Helper()
	f := keysFile(home)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func KeyHome(t *testing.T, server, key string) string {
	t.Helper()
	home := t.TempDir()
	WriteKeys(t, home, server+" "+key+"\n")
	return home
}

func WriteServers(t *testing.T, content string) string {
	t.Helper()
	home := t.TempDir()
	WriteServersIn(t, home, content)
	return home
}

func WriteServersIn(t *testing.T, home, content string) {
	t.Helper()
	f := serversFile(home)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rally-e2e-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rallyBin = filepath.Join(dir, "rally")
	testHome = filepath.Join(dir, "home")
	if err := os.Mkdir(testHome, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	build := exec.Command("go", "build", "-o", rallyBin, "github.com/DoNotBugPlz/rally/cmd/rally")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build rally: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type Result struct {
	Out  string
	Err  string
	Code int
	Took time.Duration
}

func (r Result) All() string { return r.Out + r.Err }

func (r Result) String() string {
	return fmt.Sprintf("exit %d\n--- stdout\n%s--- stderr\n%s", r.Code, r.Out, r.Err)
}

func Run(t *testing.T, args ...string) Result {
	t.Helper()
	return Start(t, args...).Wait(t)
}

func RunIn(t *testing.T, home string, args ...string) Result {
	t.Helper()
	return startIn(t, home, args...).Wait(t)
}

type Pending struct {
	cmd      *exec.Cmd
	out, err bytes.Buffer
	done     chan struct{}
	started  time.Time
	res      Result
}

func Start(t *testing.T, args ...string) *Pending {
	t.Helper()
	return startIn(t, testHome, args...)
}

func startIn(t *testing.T, home string, args ...string) *Pending {
	t.Helper()
	p := &Pending{cmd: exec.Command(rallyBin, args...), done: make(chan struct{})}
	p.cmd.Env = rallyEnv(home)
	p.cmd.Stdout = &p.out
	p.cmd.Stderr = &p.err
	p.started = time.Now()
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("failed to start rally %v: %v", args, err)
	}
	go func() {
		err := p.cmd.Wait()
		p.res = Result{Out: p.out.String(), Err: p.err.String(), Took: time.Since(p.started)}
		if ee, ok := err.(*exec.ExitError); ok {
			p.res.Code = ee.ExitCode()
		} else if err != nil {
			p.res.Code = -1
			p.res.Err += err.Error()
		}
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = p.cmd.Process.Kill()
		<-p.done
	})
	return p
}

func (p *Pending) Wait(t *testing.T) Result {
	t.Helper()
	select {
	case <-p.done:
		return p.res
	case <-time.After(30 * time.Second):
		t.Fatalf("command did not finish within 30s: %v", p.cmd.Args)
		return Result{}
	}
}

func (p *Pending) StillRunning(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-p.done:
		t.Fatalf("command exited early: %v\n%s", p.cmd.Args, p.res)
	case <-time.After(d):
	}
}

type Server struct {
	URL  string
	Key  string
	Home string
	Data string
	cmd  *exec.Cmd
	done chan struct{}
}

type ServerOption func(*serverConfig)

type serverConfig struct {
	waitLimit time.Duration
	key       string
	data      string
}

func WithDataFile(path string) ServerOption {
	return func(c *serverConfig) { c.data = path }
}

func WithKey(key string) ServerOption {
	return func(c *serverConfig) { c.key = key }
}

func WithWaitLimit(d time.Duration) ServerOption {
	return func(c *serverConfig) { c.waitLimit = d }
}

func StartServer(t *testing.T, opts ...ServerOption) *Server {
	t.Helper()
	cfg := serverConfig{waitLimit: 2 * time.Second, key: testKey}
	for _, o := range opts {
		o(&cfg)
	}
	data := cfg.data
	if data == "" {
		data = filepath.Join(t.TempDir(), "rally.db")
	}
	cmd := exec.Command(rallyBin, "serve",
		"--listen", "127.0.0.1:0",
		"--data", data,
		"--key", cfg.key,
		"--wait-limit", cfg.waitLimit.String())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Env = rallyEnv(testHome)
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start server: %v", err)
	}
	s := &Server{Key: cfg.key, Data: data, cmd: cmd, done: make(chan struct{})}
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			if m := readyLine.FindStringSubmatch(sc.Text()); m != nil {
				ready <- m[1]
			}
		}
	}()
	go func() { _ = cmd.Wait(); close(s.done) }()
	t.Cleanup(s.Stop)
	select {
	case s.URL = <-ready:
		s.Home = KeyHome(t, s.URL, s.Key)
	case <-s.done:
		t.Fatalf("server exited early:\n%s", stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatalf("server did not report ready within 10s:\n%s", stderr.String())
	}
	return s
}

var readyLine = regexp.MustCompile(`(http://127\.0\.0\.1:\d+)`)

func (s *Server) Stop() {
	_ = s.cmd.Process.Kill()
	<-s.done
}

type Member struct {
	Name string
	Link string
	Cred string
}

var (
	linkLine = regexp.MustCompile(`Link: (\S+)`)
	credLine = regexp.MustCompile(`Credential: (\S+)`)
)

func OpenRound(t *testing.T, s *Server, name string) *Member {
	t.Helper()
	r := RunIn(t, s.Home, "open", "--server", s.URL, "--name", name)
	if r.Code != 0 {
		t.Fatalf("open round failed:\n%s", r)
	}
	return &Member{Name: name, Link: mustFind(t, linkLine, r.Out), Cred: mustFind(t, credLine, r.Out)}
}

func Join(t *testing.T, link, name string) *Member {
	t.Helper()
	r := Run(t, "join", "--link", link, "--name", name)
	if r.Code != 0 {
		t.Fatalf("join failed for %s:\n%s", name, r)
	}
	return &Member{Name: name, Link: link, Cred: mustFind(t, credLine, r.Out)}
}

func (m *Member) Run(t *testing.T, cmd string, args ...string) Result {
	t.Helper()
	return Run(t, m.args(cmd, args)...)
}

func (m *Member) Start(t *testing.T, cmd string, args ...string) *Pending {
	t.Helper()
	return Start(t, m.args(cmd, args)...)
}

func (m *Member) OK(t *testing.T, cmd string, args ...string) string {
	t.Helper()
	r := m.Run(t, cmd, args...)
	if r.Code != 0 {
		t.Fatalf("%s ran %s and failed:\n%s", m.Name, cmd, r)
	}
	return r.Out
}

func (m *Member) Send(t *testing.T, typ, to, body string, extra ...string) Result {
	t.Helper()
	f := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--type", typ, "--body-file", f}
	if to != "" {
		args = append(args, "--to", to)
	}
	return m.Run(t, "send", append(args, extra...)...)
}

func (m *Member) args(cmd string, args []string) []string {
	return append([]string{cmd, "--as", m.Cred}, args...)
}

func mustFind(t *testing.T, re *regexp.Regexp, out string) string {
	t.Helper()
	m := re.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("pattern %s not found in output:\n%s", re, out)
	}
	return m[1]
}

func Contains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("expected output to contain %q:\n%s", w, out)
		}
	}
}

func NotContains(t *testing.T, out string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(out, b) {
			t.Errorf("expected output NOT to contain %q:\n%s", b, out)
		}
	}
}

func Fails(t *testing.T, r Result, why ...string) {
	t.Helper()
	if r.Code == 0 {
		t.Errorf("expected command to fail:\n%s", r)
	}
	Contains(t, r.All(), why...)
}
