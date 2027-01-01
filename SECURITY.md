# Security Policy

## Reporting a vulnerability

Please report security issues privately using **GitHub Private Vulnerability Reporting** in this repository's Security tab rather than opening a public issue.

## Security model summary

- `rally` is often auto-approved outside harness sandboxes; therefore it only connects to servers listed in `~/.config/rally/servers` (except direct numeric loopback IPs `127.0.0.1` and `[::1]`).
- Opening keys (`~/.config/rally/keys`) are only used by `rally open` and never appear in round links or credentials.
- `rally serve` speaks plain HTTP only and must not be exposed directly to the public internet.
- Release binaries are never downloaded at runtime; upgrades require explicit human invocation of `scripts/setup-machine.sh` (with SHA256 verification) or manual download.

See [README.md](README.md#security--trust-boundaries) and [docs/design.md](docs/design.md) for known limitations.
