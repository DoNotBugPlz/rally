package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Server opening keys live in ~/.config/rally/keys as "<server> <key>" per line.
// Only `rally open` reads this file, and rally has no subcommand to write it.
// Keys must use printable ASCII characters ('!' through '~') only.
// Any malformed non-comment line invalidates the entire file; error messages never print key values.

func keysPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate home directory (%v); cannot read server keys, round not opened", err)
	}
	return filepath.Join(home, ".config", "rally", "keys"), nil
}

func openKey(server string) (string, error) {
	if err := checkServer(server); err != nil {
		return "", err
	}
	addr, _, _ := serverAddr(server)
	file, err := keysPath()
	if err != nil {
		return "", err
	}
	keys, err := readKeys(file)
	if errors.Is(err, fs.ErrPermission) {
		return "", fmt.Errorf("%v; round not opened. Sandboxed commands often cannot read this file; run outside the sandbox, or ask the user to check file permissions", err)
	}
	if err != nil {
		return "", fmt.Errorf("%v; ignoring entire key file, round not opened. Ask the user to fix or remove the invalid line in %s (do not delete the whole file if it holds keys for other servers)", err, file)
	}
	key, ok := keys[addr]
	if !ok {
		return "", fmt.Errorf("no opening key configured for server %s; round not opened. Stop and report this error to the user. To enable opening rounds on this machine, the user should run: scripts/setup-machine.sh --server %s --key-file <path-to-key-file> (machines without a key can only join via link)", addr, addr)
	}
	return key, nil
}

func readKeys(file string) (map[string]string, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read key file %s (%w)", file, err)
	}
	keys := map[string]string{}
	for i, line := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		// Split only on ASCII space, tab, and CR so non-ASCII whitespace is rejected below.
		f := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' })
		if len(f) != 2 {
			return nil, fmt.Errorf("key file %s line %d is not \"<server> <key>\"", file, i+1)
		}
		addr, _, ok := serverAddr(f[0])
		if !ok {
			return nil, fmt.Errorf("key file %s line %d is not \"<server> <key>\"", file, i+1)
		}
		if strings.ContainsFunc(f[1], func(r rune) bool { return r < '!' || r > '~' }) {
			return nil, fmt.Errorf("key file %s line %d contains non-printable ASCII characters (allowed: '!' through '~')", file, i+1)
		}
		keys[addr] = f[1]
	}
	return keys, nil
}

func onlyApprovedServer() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate home directory (%v); cannot read approved server list, round not opened", err)
	}
	file := filepath.Join(home, ".config", "rally", "servers")
	approved, err := readServers(file)
	if errors.Is(err, fs.ErrPermission) {
		return "", fmt.Errorf("%v; round not opened. Sandboxed commands often cannot read this file; run outside the sandbox, or ask the user to check file permissions", err)
	}
	if err != nil {
		return "", fmt.Errorf("%v; ignoring entire allowlist, round not opened. Ask the user to fix %s", err, file)
	}
	list := slices.Sorted(maps.Keys(approved))
	switch len(list) {
	case 0:
		return "", usageError{"missing --server: approved server list is empty, pass --server <url>"}
	case 1:
		return list[0], nil
	}
	return "", usageError{fmt.Sprintf("approved server list has %d servers; choose one with --server:\n  %s", len(list), strings.Join(list, "\n  "))}
}
