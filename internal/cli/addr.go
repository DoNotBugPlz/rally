package cli

import (
	"flag"
	"fmt"
	"strings"
)

// Link format:       <server>/rounds/<round-id>
// Credential format: <server>/rounds/<round-id>/<join-id>
//
// Neither contains query strings, fragments, spaces, or the server opening key,
// so they can be passed unquoted as single CLI arguments.

type link struct {
	Server string // e.g. http://127.0.0.1:8080
	Round  string
}

func (l link) String() string { return fmt.Sprintf("%s/rounds/%s", l.Server, l.Round) }

type credential struct {
	link
	Join string
}

func (c credential) String() string { return c.link.String() + "/" + c.Join }

func splitRallyURL(s string) (server string, parts []string, err error) {
	i := strings.LastIndex(s, "/rounds/")
	if i < 0 || !(strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")) {
		return "", nil, fmt.Errorf("unrecognized format: %s", s)
	}
	return s[:i], strings.Split(s[i+len("/rounds/"):], "/"), nil
}

func parseLink(s string) (link, error) {
	server, parts, err := splitRallyURL(s)
	if err == nil && len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		// Avoid echoing the extra segment back in case the caller passed a credential by mistake.
		return link{}, usageError{"--link has an extra path segment; pass the round link (http://<server>/rounds/<id>), not a credential"}
	}
	if err != nil || len(parts) != 1 || parts[0] == "" {
		return link{}, usageError{"--link must be a round link (http://<server>/rounds/<id>): " + s}
	}
	return link{Server: server, Round: parts[0]}, nil
}

func asFlag(fs *flag.FlagSet) func() (credential, error) {
	as := fs.String("as", "", "credential returned by open or join (required)")
	return func() (credential, error) {
		if *as == "" {
			return credential{}, usageError{"missing --as: pass the credential returned by open or join"}
		}
		return parseCredential(*as)
	}
}

func parseCredential(s string) (credential, error) {
	server, parts, err := splitRallyURL(s)
	if err != nil || len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return credential{}, usageError{"--as must be a credential returned by open or join (http://<server>/rounds/<id>/<join>), not a link: " + s}
	}
	return credential{link: link{Server: server, Round: parts[0]}, Join: parts[1]}, nil
}
