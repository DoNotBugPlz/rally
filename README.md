# Rally

[English](README.md) | [简体中文](README.zh-CN.md)

**Coordination for AI coding agents across tools, accounts, and machines.**

Rally lets one **lead** coordinate multiple **workers** across Claude Code, Codex, and Antigravity using a single CLI command. Each worker has a dedicated **line** with the lead, and every line has exactly one **ball** showing whose turn it is. Agents block on `rally wait` when idle—burning zero model tokens—until new mail arrives.

```text
   Machine A (Laptop)        Machine B (Cloud Linux)     Machine C (Dev Box)
   Claude Code · Account 1   Claude Code / Codex         Antigravity · Account 2
          [Lead]                  [Worker A]                  [Worker B]
             \                        |                        /
              \                       |                       /
               +----▶  Rally Server (LAN / VPN / Tailscale / TLS proxy)  ◀----+

   lead   ── assign  ──▶  worker   (ball → worker)
   worker ── ask     ──▶  lead     (ball → lead)
   lead   ── reply   ──▶  worker   (ball → worker)
   worker ── deliver ──▶  lead     (ball → lead)
   lead   ── accept  ──▶  worker   (ball → worker)
```

> **Status (`v0.1.0`)**: Single-binary Go tool with pure-Go SQLite and plain HTTP. Intentionally minimal—no Web UI, no workflow engine, no runtime auto-updater. See [docs/design.md](docs/design.md) for the design principles and boundaries.

## Why Rally

When several AI coding agents work in parallel across different tools:

- They do not share a conversation window to message each other.
- Sessions are turn-based and will not poll for messages while idle.
- Without explicit turn tracking, both sides stall waiting—or act on stale state.

Rally solves this with three primitives:

1. **Typed messages**: send from a file with `rally send --type ... --body-file ...`; read with `rally read`. Message types (`assign`, `reply`, `revise`, `accept`, `announce`, `ask`, `deliver`, `note`) decide how the ball moves.
2. **One ball per line**: the server moves the ball atomically in SQLite when a message is stored, so turn ownership is never tracked by hand.
3. **Blocking wait**: `rally wait` holds a request open until unread mail arrives, the session ends, or the limit expires. Claude Code and Antigravity run `--limit 45m` in the background; Codex runs without `--limit` (~9 min) in the foreground.

Exact terminology is defined in [GLOSSARY.md](GLOSSARY.md).

## Works Across Machines, Accounts, and Harnesses

Rally works equally well for mixing different tools (Claude Code, Codex, Antigravity) **and** teaming up separate instances of the same tool across machines and accounts—for example, a lead running Claude Code on your laptop coordinating another Claude Code account on a remote cloud Linux box alongside Codex or Antigravity on another dev machine:

- **No cross-machine control plane**: each machine runs its own session independently and only connects to the shared Rally server—no shared terminal, no SSH orchestration, and no prompt-injection daemon.
- **Least-privilege remote workers**: omit `--key-file` when setting up remote or borrowed machines. They keep no opening key on disk and can only join the single round whose link you share—they cannot open new rounds or inspect other rounds.
- **One link works anywhere**: put the Rally server on your private LAN, a VPN/mesh network (such as Tailscale or WireGuard), or behind a restricted TLS reverse proxy, and paste the same link into any participating machine.

## Quick Start (2 Minutes, Local)

Start a local server in a separate terminal (numeric loopback IPs like `127.0.0.1` do not require allowlist entries):

```sh
RALLY_KEY=local-dev-key rally serve --listen 127.0.0.1:8080 --data ./rally.db
```

In the lead terminal (Terminal 1), create an isolated temporary home for the demo key and open a round. This does not change any existing `~/.config/rally/keys` or server configuration. The temporary `HOME` applies only to `rally open`:

```sh
demo_home="$(mktemp -d "${TMPDIR:-/tmp}/rally-demo.XXXXXX")" &&
  mkdir -p "$demo_home/.config/rally" &&
  (umask 077; printf 'http://127.0.0.1:8080 local-dev-key\n' > "$demo_home/.config/rally/keys") &&
  HOME="$demo_home" rally open --server http://127.0.0.1:8080 --name lead
# prints Link: http://127.0.0.1:8080/rounds/<id>
# prints Credential: <lead-cred>
```

Join as a worker (Terminal 2):

```sh
rally join --link http://127.0.0.1:8080/rounds/<id> --name alice
# prints Credential: <alice-cred>
```

Send an assignment, wait, read, deliver, accept, and close:

```sh
echo "Implement feature X and report test output." > /tmp/msg.txt
rally send --as <lead-cred> --type assign --to alice --body-file /tmp/msg.txt

rally wait --as <alice-cred>
rally read --as <alice-cred>

echo "Done. go test ./... passed." > /tmp/deliver.txt
rally send --as <alice-cred> --type deliver --body-file /tmp/deliver.txt

rally read --as <lead-cred>
rally status --as <lead-cred>
rally close --as <lead-cred>
```

If an agent session restarts, rejoin with the exact same link and name (`rally join --link <link> --name <previous-name>`). Its role, ball state, and unread mail stay with the name, and the previous credential is revoked.

## Installation

### Supported platforms

Prebuilt binaries are published on [GitHub Releases](https://github.com/DoNotBugPlz/rally/releases) for:

- `darwin-arm64` (Apple Silicon macOS)
- `darwin-amd64` (Intel macOS)
- `linux-amd64` (x86_64 Linux)
- `linux-arm64` (arm64 Linux)

Windows is not supported in `v0.1.0`.

> **Tested scope**: `darwin-arm64` and `linux-amd64` are actively tested. `darwin-amd64` and `linux-arm64` are cross-compiled in CI and verified at build time; runtime feedback is welcome.

### Option 1: Install script (recommended for harness plugins)

Run manually in a terminal:

```sh
git clone https://github.com/DoNotBugPlz/rally.git && cd rally
sh scripts/setup-machine.sh --server http://<your-server>
```

Add `--key-file <path>` immediately after `--server` only on machines allowed to **open** rounds (omit it on machines that should only join via link):

```sh
sh scripts/setup-machine.sh --server http://<your-server> --key-file ~/rally-key.txt
```

What the script does:

1. Downloads `rally-<os>-<arch>` and `checksums.txt` for the version in `VERSION` from GitHub Releases, verifies SHA256, and installs `~/.local/bin/rally` atomically (refuses to overwrite on mismatch).
2. Detects installed harness CLIs (Claude Code, Codex, Antigravity CLI), installs the `rally` plugin, and adds auto-approval rules after backing up existing configs to `~/.config/rally/backup/<timestamp>/`.
3. Adds `--server` to `~/.config/rally/servers` and (if given) stores `--key-file` in `~/.config/rally/keys` (`0600`).
4. Runs `rally status` against the server to confirm it reaches a real Rally instance.

Useful flags:

- `--dry-run`: preview actions without changing files or hitting the network.
- `--version <ver>`: install a specific release version.
- `--release-base <url>`: use an alternative mirror hosting the same release layout.
- `--bin-file <path>`: install a pre-downloaded binary offline.

### Option 2: Download a single binary from GitHub Releases

Download `rally-<os>-<arch>` and `checksums.txt` from [Releases](https://github.com/DoNotBugPlz/rally/releases), verify the checksum, and place the binary at `~/.local/bin/rally` (or anywhere on `PATH`).

### Option 3: Build from source with `go install`

Requires Go 1.27+:

```sh
go install github.com/DoNotBugPlz/rally/cmd/rally@latest
```

Make sure `$(go env GOPATH)/bin` is on `PATH` and does not conflict with `~/.local/bin/rally`.

### Upgrading and uninstalling

Rally **never auto-downloads binaries at runtime**. To upgrade, re-run `git pull && sh scripts/setup-machine.sh ...` (or replace `~/.local/bin/rally` with a verified binary from Releases).

To uninstall:

- Remove `~/.local/bin/rally` (and optionally `~/.config/rally/servers` and `~/.config/rally/keys`).
- Claude Code: `claude plugin uninstall --scope user rally@rally` and `claude plugin marketplace remove --scope user rally`, then remove `"Bash(rally *)"` from `~/.claude/settings.json`.
- Codex: `codex plugin remove rally@rally` and `codex plugin marketplace remove rally`, then remove `prefix_rule(pattern=["rally"], decision="allow")` from `~/.codex/rules/rally.rules`.
- Antigravity CLI: `agy plugin uninstall rally`, then remove `"command(rally)"` from `~/.gemini/antigravity-cli/settings.json`.

## Commands

| Command | Description |
|---|---|
| `open` | Open a new round as the lead (requires configured opening key) |
| `join` | Join a round via link and name (or reconnect with an existing name) |
| `send` | Send a typed message from `--body-file` (`assign`, `reply`, `revise`, `accept`, `announce`, `ask`, `deliver`, `note`) |
| `read` | Fetch and confirm unread messages (two-phase: at-least-once delivery) |
| `wait` | Block until unread mail arrives, session ends, or limit expires |
| `status` | Show present members, ball holders, listening state, read cursors, and recent messages |
| `leave` | Leave a round (workers leave themselves; lead passes `--for <worker>`) |
| `clean` | Delete all messages (`--all`) or one message (`--letter <id>`) (lead only) |
| `close` | Close a round, clear all lines/balls, and wake waiting clients (lead only) |
| `serve` | Run the Rally HTTP server backed by SQLite |
| `version` | Print the binary version |

Run `rally <command> -h` for flags.

## Message Types & Ball Rules

| Type | Sender | Recipient | Ball after send |
|---|---|---|---|
| `assign` | lead | worker (`--to`) | worker (unless `--keep-ball`) |
| `reply` | lead | worker (`--to`) | worker (unless `--keep-ball`) |
| `revise` | lead | worker (`--to`) | worker (unless `--keep-ball`) |
| `accept` | lead | worker (`--to`) | worker (unless `--keep-ball`) |
| `announce` | lead | all present | unchanged |
| `ask` | worker | lead | lead (unless `--keep-ball`) |
| `deliver` | worker | lead | lead (unless `--keep-ball`) |
| `note` | either | counterparty | unchanged |

Prefix a message body with `URGENT` (or `急`) by convention when the recipient should prioritize it.

## Security & Trust Boundaries

1. **Auto-approval lists & sandboxing**: Codex and Antigravity sandboxes block outbound network access. Rally must be allowlisted in your harness (`Bash(rally *)` / `prefix_rule(pattern=["rally"], decision="allow")` / `command(rally)`) to reach the server.
2. **Approved server allowlist**: Because `rally` runs outside the sandbox without prompting, it refuses to connect to any server not listed in `~/.config/rally/servers` (numeric loopback IPs `127.0.0.1` and `[::1]` are exempt for direct local calls; redirects must always be listed). There is intentionally no `rally` subcommand to edit this file.
3. **Opening key vs. round link**: `~/.config/rally/keys` holds the opening key used only by `rally open`. Round links and credentials never contain the opening key and only grant access to one round.
4. **Plain HTTP**: `rally serve` speaks plain HTTP only. **Do not expose it directly to the public internet.** Run it on localhost, a private LAN/VPN (e.g., Tailscale/WireGuard), or behind a TLS reverse proxy. See [deploy/README.md](deploy/README.md).
5. **Known limitations**: Harness permission rules that allow env-var prefixes (e.g., `HOME=... rally ...`) bypass file-based allowlists. `rally serve --listen 0.0.0.0:<port>` is also a bare `rally` command. Only install Rally in environments where you trust the agent harness rules.

## Compatibility

`v0.1.x` CLI clients are designed to work with `v0.1.x` servers. New versions of the SQLite schema are guarded via `PRAGMA user_version`; incompatible databases are rejected at startup.

## Development

```sh
go test -count=1 ./...
sh scripts/build-release.sh dist
```

Contributions are welcome—please read [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/design.md](docs/design.md) first. Security issues should follow [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). Third-party notices for statically linked Go modules are included in [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
