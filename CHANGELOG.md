# Changelog

## v0.1.0

Initial public open-source release (MIT License).

- Cross-harness coordination for Claude Code, Codex, and Antigravity (`lead` and `worker` roles, one `ball` per `line`, blocking `rally wait`).
- Structured `/v1/wait` response `kind` (`mail`, `timeout`, `done`) and `Rally-Server: 1` response header.
- SQLite `PRAGMA user_version = 1` schema check at startup.
- GitHub Releases distribution for `darwin-arm64`, `darwin-amd64`, `linux-amd64`, and `linux-arm64` with SHA256 verification in `scripts/setup-machine.sh` (no binaries committed to git, no runtime auto-downloads).
- Bilingual core documentation (`README`, `GLOSSARY`, `deploy/README`).
