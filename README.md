# Bingo Together

A shared bingo-card PWA built with Go, HTML, CSS, and vanilla JavaScript. It uses only the Go standard library: no Node.js, npm, frontend framework, or server-side JavaScript.

## Features

- Create 3×3, 4×4, and 5×5 cards with custom titles and square text.
- Automatic free center square on odd-sized grids.
- Share a link that opens the same card for everyone.
- Live square check-offs and resets over Server-Sent Events.
- Responsive, keyboard-accessible interface with installable PWA assets.
- Atomic JSON-file persistence with no external database.

## Run

Go 1.22 or newer is required.

```sh
go run ./cmd/bingo
```

Open `http://127.0.0.1:8080`, create a card, and copy its invite link. Other players using the same server can open that link and check squares together.

### Options

| Flag | Default | Purpose |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | HTTP listen address |
| `-web` | `web` | Directory containing the frontend assets |
| `-data` | `data/bingo.json` | JSON data file; set to an empty string for in-memory storage |

```sh
go run ./cmd/bingo -addr 127.0.0.1:3000 -data /tmp/bingo.json
```

The service worker is registered on HTTPS and loopback hosts. Shared cards still require a connection to the server; offline caching only provides the application shell.

## Verify

```sh
go test ./...
go test -race ./...
go vet ./...
go build -o /tmp/bingo ./cmd/bingo
```

## HTTP API

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/health` | Health check |
| `POST` | `/api/cards` | Create a card from `title`, `size`, and `items` |
| `GET` | `/api/cards/{id}` | Fetch a card |
| `GET` | `/api/cards/{id}/events` | Subscribe to card events over SSE |
| `PUT` | `/api/cards/{id}/squares/{index}` | Set a square's boolean `checked` value |
| `POST` | `/api/cards/{id}/reset` | Clear every non-free square |

Card responses include a monotonically increasing `version`. Browser clients use it to ignore stale or duplicate live events.

## Deployment note

Run a single server process. The JSON store provides durable single-process persistence, and the in-process event broker fans updates out to connected browsers. Multiple replicas would require shared storage and a shared pub/sub layer.

## Project layout

```text
cmd/bingo/          Server entry point
internal/bingo/     Card model, persistent store, and event broker
internal/server/    HTTP API, SSE handler, and static file routes
web/                HTML, PWA manifest, and service worker
web/static/         Vanilla JavaScript, CSS, and icons
```
