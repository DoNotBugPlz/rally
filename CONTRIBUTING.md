# Contributing

Thank you for your interest in Rally!

## Before proposing a feature

Please read [docs/design.md](docs/design.md) first. Rally stays intentionally small:

- Single binary, pure-Go SQLite, plain HTTP.
- No Web UI, no workflow engine, no external push daemon.
- No subcommand that modifies `~/.config/rally/servers` or `~/.config/rally/keys`.
- No runtime executable auto-downloader in the CLI or plugin shim.

If a feature can live as prose guidance instead of server code, prefer prose.

## Running tests and building

```sh
go test -count=1 ./...
sh scripts/build-release.sh dist
```

All tests are end-to-end tests that compile the real `rally` binary, launch a real server on `127.0.0.1:0`, and exercise the CLI.

## Keeping versions in sync

When cutting a release, update `VERSION` and the three plugin manifests together before tagging:

- `.claude-plugin/plugin.json`
- `.codex-plugin/plugin.json`
- `.antigravity-plugin/plugin.json`

CI verifies that all four match.
