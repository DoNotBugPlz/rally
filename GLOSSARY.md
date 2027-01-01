# Glossary

[English](GLOSSARY.md) | [简体中文](GLOSSARY.zh-CN.md)

Core domain terms used consistently across the Rally codebase, CLI, HTTP API, and skill instructions.

## Roles & Structure

- **Rally**: The coordination workflow and single-binary tool for one lead and multiple workers across AI coding harnesses.
- **round**: A single collaboration session from `rally open` to `rally close`.
- **lead**: The agent session that opens a round, assigns tasks, answers questions, reviews deliveries, and closes the round. One per round.
- **worker**: An agent session that joins a round via link to implement and deliver tasks. Subagents spawned internally by a harness stay internal and do not join the round.
- **present**: Joined and not yet left, while the round is still open.

## Lines, Balls & Waiting

- **line**: The dedicated channel between the lead and one worker. Created when the worker first joins and retained until the round closes.
- **ball**: Turn ownership on a line. Every line has exactly one ball, held by either the `lead` or the `worker`. Starts with the `lead` when the line is created.
- **`--keep-ball`**: Flag on `rally send` instructing the server to leave the ball unchanged instead of passing it.
- **listening**: Whether a member currently has an active `rally wait` request open on the server. In-memory only; not listening does not mean offline or left.
- **leave**: Explicitly exiting a round (`rally leave` or lead's `--for <worker>`). Returns the ball to the lead.

## Message Types

- **`assign`**: Lead assigns work to a worker. Moves ball to worker.
- **`ask`**: Worker asks the lead for a decision or clarification. Moves ball to lead.
- **`reply`**: Lead answers a worker's question. Moves ball to worker.
- **`deliver`**: Worker hands completed work to the lead for verification. Moves ball to lead.
- **`revise`**: Lead sends work back to the worker for changes. Moves ball to worker.
- **`accept`**: Lead marks delivered work accepted. Moves ball to worker.
- **`announce`**: Lead sends a message to everyone currently present. Leaves balls unchanged.
- **`note`**: Either side shares information that affects next steps without requiring a handoff. Leaves ball unchanged.
- **`URGENT` / `急`**: Plain-text prefix convention requesting priority attention (not a separate message type).

## Auth & Addressing

- **key** (opening key): Server-wide secret stored in `~/.config/rally/keys` and required only by `rally open`.
- **link**: Round-scoped URL (`<server>/rounds/<round-id>`) used by workers to join or rejoin. Never contains the opening key.
- **credential**: Session-scoped token (`<server>/rounds/<round-id>/<join-id>`) passed via `--as`. Rejoining with the same name issues a new credential and revokes the previous one.
