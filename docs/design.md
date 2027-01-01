# Rally Design

This document summarizes the key design choices behind Rally `v0.1.0`.

## 1. One ball per line, moved by message type

Multi-agent collaboration fails most often when turn ownership drifts—both sides wait, or both assume they should act. Each worker has one **line** with the **lead**, and each line holds exactly one **ball** (`lead` or `worker`) enforced by a SQLite `CHECK` constraint and `PRIMARY KEY (round_id, worker)`.

Every state-changing message moves the ball inside the same database transaction that stores the letter. Leaving returns the ball to the lead. Closing deletes all lines so no stale balls linger.

## 2. Sessions wait for mail themselves

AI coding sessions are turn-based and do not wake spontaneously when idle. Rather than running a per-harness external daemon to inject prompts, every participant blocks on `rally wait` when idle. While waiting, no model tokens are consumed; when unread mail arrives (or the session ends, or the timer expires), the command returns and the session resumes.

Because `rally wait` checks for any unread message (`id > read_upto`) rather than only messages arriving after the wait began, messages sent between waits are never lost. Reading is two-phase (`POST /v1/read`, print output, then `POST /v1/read/confirm`) so delivery is at-least-once.

## 3. Minimal server, prose rules, no Web UI

Rally intentionally implements only what breaks when done manually: storing messages, tracking read cursors, moving the ball atomically, and waking waiters. Higher-level team discipline—how to slice tasks, verify deliveries, when to mark `URGENT`, when to hold the ball—belongs in human/agent-readable prose (`skills/rally/SKILL.md` or your team's own conventions).

There is no Web UI and no human messaging identity: the human talks to the lead, and the lead summarizes `rally status`.

## 4. Trust boundaries and approved servers

Because Codex and Antigravity sandboxes block outbound network access, `rally` must be added to harness auto-approval lists to function. To prevent a prompt-injected agent from exfiltrating local files via a bare `rally send`, the CLI enforces an explicit allowlist at `~/.config/rally/servers`. There is no `rally` subcommand to edit the allowlist or `~/.config/rally/keys`.

Redirects are checked against the allowlist on every hop. Requests carrying the server opening key (`POST /v1/rounds`) refuse cross-origin redirects even between ports on the same host.

## 5. Single binary, pure-Go SQLite, plain HTTP

One Go binary serves both CLI and server roles. Using `modernc.org/sqlite` keeps builds `CGO_ENABLED=0` and cross-compilable with zero external services. Plain HTTP keeps deployment trivial behind private networks, VPNs (e.g., Tailscale/WireGuard), or TLS reverse proxies.

## 6. Release binaries and explicit upgrades

Prebuilt binaries are distributed via GitHub Releases with `checksums.txt`, never committed into git history.

In `v0.1.0`, **the CLI and plugin shim never download executables at runtime**. Installing or upgrading binaries is always an explicit human action via `scripts/setup-machine.sh` (which verifies SHA256 before atomic replacement) or manual download. Keeping execution and software updates under separate authorization boundaries avoids giving auto-approved commands a general-purpose executable downloader.
