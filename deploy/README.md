# Deploying the Rally Server

[English](README.md) | [简体中文](README.zh-CN.md)

> **Security Warning**: `rally serve` speaks **plain HTTP only**. **Do not expose it directly to the public internet.** Run it on localhost, inside a private network/VPN (such as Tailscale or WireGuard), or behind a reverse proxy that terminates HTTPS and restricts access.

## Single binary

Rally uses a single SQLite file and runs as a **single instance** (do not run multiple replicas against the same database).

```sh
openssl rand -hex 24 | tr -d '\n' > ~/rally-key.txt
chmod 600 ~/rally-key.txt
RALLY_KEY="$(cat ~/rally-key.txt)" rally serve \
  --listen 127.0.0.1:8080 \
  --data ./rally.db
```

Always pass the opening key via `RALLY_KEY` rather than `--key` on shared hosts so it does not appear in process listings.

## Docker

Build the minimal non-root (`65532:65532`) scratch image from the repository root:

```sh
VERSION=$(tr -d ' \n' < VERSION)
docker build -f deploy/Dockerfile --build-arg VERSION="${VERSION}" -t rally:"${VERSION}" .
```

Run it with a persistent volume for `/data`:

```sh
docker run -d --name rally \
  --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -e RALLY_KEY="$(cat ~/rally-key.txt)" \
  -v rally-data:/data \
  rally:"${VERSION}" \
  serve --listen 0.0.0.0:8080 --data /data/rally.db --wait-limit 9m
```

## Reverse proxy & long-polling (`rally wait`)

Each `/v1/wait` HTTP request stays open for up to `--wait-limit` (default `9m`). While idle, the server writes a single keepalive space every `--keepalive` (default `1m`) so intermediaries do not drop the connection as idle.

- The server sends `X-Accel-Buffering: no`, which disables response buffering in nginx.
- For other reverse proxies, disable response buffering and set read/request timeouts above `--wait-limit + 30s` (e.g. `10m`–`15m`).

## Backup & migration

Stop the server cleanly, copy `rally.db`, and start the new instance pointing `--data` at the copied file. Update the server origin in `~/.config/rally/servers` (and round links/credentials if the address changed).
