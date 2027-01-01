package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// The CLI only talks to servers explicitly approved by the user in ~/.config/rally/servers.
// There is intentionally no rally subcommand that modifies this file, so an auto-approved
// agent invocation cannot add arbitrary outbound destinations.
//
// Numeric loopback IPs (127.0.0.1, [::1]) are exempt for direct local requests,
// though redirect targets must always be explicitly listed.

// serverAddr validates and normalizes a server origin of the form http(s)://host[:port].
// Userinfo, paths, queries, fragments, IPv6 zone IDs, and non-ASCII hosts are rejected.
func serverAddr(s string) (key string, loopback bool, ok bool) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" ||
		u.User != nil || u.Hostname() == "" || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") ||
		strings.Contains(u.Host, "%") || strings.ContainsFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII }) {
		return "", false, false
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", false, false
		}
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme + "://" + strings.ToLower(u.Host), ip != nil && ip.IsLoopback(), true
}

func checkServer(server string) error {
	key, loopback, ok := serverAddr(server)
	if !ok {
		return fmt.Errorf("invalid server address %s; not connecting (expected http(s)://host[:port])", server)
	}
	if loopback {
		return nil
	}
	return checkListed(key, false)
}

// checkRedirect enforces the allowlist on every redirect target, including loopback addresses.
func checkRedirect(target string) error {
	if key, _, ok := serverAddr(target); ok {
		return checkListed(key, true)
	}
	return checkServer(target)
}

func checkListed(key string, hop bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("cannot locate home directory (%v); cannot read approved server list, not connecting to %s", err, key)
	}
	file := filepath.Join(home, ".config", "rally", "servers")
	approved, err := readServers(file)
	if errors.Is(err, fs.ErrPermission) {
		sandbox := "sandboxed commands often cannot read this file; run outside the sandbox, or ask the user to check file permissions"
		if hop {
			return fmt.Errorf("%v; did not follow redirect to %s. The previous server already received this request; check rally status before retrying. %s", err, key, sandbox)
		}
		return fmt.Errorf("%v; request to %s was not sent. %s", err, key, sandbox)
	}
	if err != nil {
		return fmt.Errorf("%v; ignoring entire allowlist, not connecting to %s. Ask the user to fix %s", err, key, file)
	}
	if !approved[key] {
		return fmt.Errorf("server %s is not in the approved server list (%s); not connecting. Ask the user to add %s to %s (rally has no command to modify the allowlist)", key, file, key, file)
	}
	return nil
}

// readServers reads ~/.config/rally/servers. A missing file means an empty allowlist.
// Any invalid non-comment line invalidates the entire file so stray files cannot act as allowlists.
func readServers(file string) (map[string]bool, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read allowlist %s (%w)", file, err)
	}
	approved := map[string]bool{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := serverAddr(line)
		if !ok {
			return nil, fmt.Errorf("allowlist %s line %d is not a valid server address", file, i+1)
		}
		approved[key] = true
	}
	return approved, nil
}
