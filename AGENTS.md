# AGENTS.md

Guidelines for coding agents working in this repository.

## Layout

- `cmd/rally`: single binary entrypoint.
- `internal/server`: HTTP server, SQLite schema (`PRAGMA user_version = 1`), ball rules, long-poll hub.
- `internal/cli`: CLI subcommands, allowlist/key checks, HTTP/1.1 client with watchdog.
- `internal/e2e`: end-to-end tests that build the real binary and run a real server.
- `skills/rally/SKILL.md`: thin skill instructions shipped with harness plugins.
- `scripts/build-release.sh`: builds the four Unix release binaries and `checksums.txt`.
- `scripts/setup-machine.sh`: human-run installer/upgrader (never auto-run by agents).

## Rules

- Read `GLOSSARY.md` and `docs/design.md` before changing domain terms or protocol behavior.
- Never add a `rally` subcommand that modifies `~/.config/rally/servers` or `~/.config/rally/keys`.
- Never commit prebuilt binaries into git.
- Never add runtime auto-downloading to the CLI or `bin/rally` shim.
- Keep `VERSION`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and `.antigravity-plugin/plugin.json` in sync.

## Verification

```sh
go test -count=1 ./...
sh scripts/build-release.sh dist
```
