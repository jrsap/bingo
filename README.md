# Bingo Together

A shared bingo-card PWA built with Go, HTML, CSS, and vanilla JavaScript. It uses only the Go standard library: no Node.js, npm, frontend framework, or server-side JavaScript.

## Features

- Create 3×3, 4×4, and 5×5 cards with custom titles and square text.
- Automatic free center square on odd-sized grids.
- Share a link that opens the same card for everyone.
- Live square check-offs and resets over Server-Sent Events.
- Responsive, keyboard-accessible interface with installable PWA assets.
- Local JSON-file persistence or remote persistence with Upstash Redis.

## Run locally

Go 1.22 or newer is required.

```sh
go run ./cmd/bingo
```

Open `http://127.0.0.1:8080`, create a card, and copy its invite link. Other players using the same server can open that link and check squares together.

### Options

| Flag | Default | Purpose |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | HTTP listen address; `PORT` overrides this when set |
| `-web` | `web` | Directory containing the frontend assets |
| `-data` | `data/bingo.json` | Local JSON file when Upstash is not configured; empty means in-memory |

```sh
go run ./cmd/bingo -addr 127.0.0.1:3000 -data /tmp/bingo.json
```

The service worker is registered on HTTPS and loopback hosts. Shared cards still require a connection to the server; offline caching only provides the application shell.

## Persistence

By default, cards are saved atomically to the local JSON file. To use Upstash instead, set both environment variables:

```sh
export UPSTASH_REDIS_REST_URL='https://your-database.upstash.io'
export UPSTASH_REDIS_REST_TOKEN='your-token'
go run ./cmd/bingo
```

The server loads the snapshot at startup and synchronously saves the complete snapshot after each create, check, or reset. A failed remote save rolls back the mutation and returns an error. Upstash commands use its REST API with the token sent only in the Authorization header.

## Free Render + Upstash deployment

This setup keeps the application at $0 within the providers' free limits:

- Render runs one Docker web service on its free plan. It sleeps after 15 minutes without traffic and takes about a minute to wake.
- Upstash stores the card snapshot outside Render, so cards survive Render sleeps, restarts, and redeploys. Its free tier currently includes 250MB storage, 500K commands/month, and 10GB monthly bandwidth.
- GitHub Actions runs tests and builds before calling Render's deploy hook.

**Billing caution:** adding a payment method to an Upstash account moves its free databases to pay-as-you-go. Keep the database on the free plan and monitor its usage. Render's free outbound bandwidth and instance-hour limits also apply.

### 1. Create Upstash storage

1. Create a free Upstash Redis database in a region close to Render Oregon.
2. Disable eviction so bingo data is not removed as a cache.
3. Copy the database's HTTPS REST endpoint and standard REST token. Keep the token private.

### 2. Create the Render service

1. In Render, create a Blueprint from this repository and select `render.yaml`.
2. Review the single `bingo-together` web service. It uses the free plan, one instance, the root Dockerfile, and `/api/health` as its health check.
3. When prompted, set `UPSTASH_REDIS_REST_URL` and `UPSTASH_REDIS_REST_TOKEN`. You can also set them later under the service's Environment settings.
4. Deploy once manually from Render and verify that the service becomes healthy.

`autoDeployTrigger` is `off` in `render.yaml`, so Render does not independently deploy every push. GitHub Actions controls deployment after CI passes.

### 3. Connect GitHub Actions

1. In Render, open the service's **Settings → Deploy Hook** and copy the secret deploy hook URL.
2. In GitHub, open **Settings → Secrets and variables → Actions**.
3. Create a repository secret named `RENDER_DEPLOY_HOOK_URL` containing that URL.
4. Leave the Actions variable `ENABLE_RENDER_DEPLOY` unset while testing manually. After the manual Render deployment works, create the variable with value `true` to enable automatic deployment after successful CI on `main`.

The workflow also supports manual `workflow_dispatch` runs. Its deploy job is skipped for pull requests and whenever `ENABLE_RENDER_DEPLOY` is not exactly `true`.

### Required account configuration

| Location | Name | Value |
| --- | --- | --- |
| Render environment | `UPSTASH_REDIS_REST_URL` | Upstash HTTPS REST endpoint |
| Render environment | `UPSTASH_REDIS_REST_TOKEN` | Upstash standard REST token |
| GitHub Actions secret | `RENDER_DEPLOY_HOOK_URL` | Render's secret deploy hook URL |
| GitHub Actions variable | `ENABLE_RENDER_DEPLOY` | Initially unset; set to `true` only after manual verification |

Never commit these values or paste them into chat.

### Deployment limitations

Run one server instance. Live updates use an in-process broker, and each mutation writes a complete JSON snapshot to Upstash. Multiple replicas would require shared live coordination and concurrency control. Render's free instance can sleep and drop SSE connections; browsers automatically reconnect when it wakes. This free setup is intended for hobby and low-traffic use, not production availability.

## Docker

```sh
docker build --tag bingo-together .
docker run --rm -p 127.0.0.1:8080:8080 \
  -e UPSTASH_REDIS_REST_URL \
  -e UPSTASH_REDIS_REST_TOKEN \
  bingo-together
```

The container reads Render's `PORT` variable when present. Without Upstash, its local filesystem is ephemeral.

## Verify

```sh
go test ./...
go test -race ./...
go vet ./...
go build -o /tmp/bingo ./cmd/bingo
docker build --tag bingo-together .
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

## Project layout

```text
cmd/bingo/              Server entry point and storage selection
internal/bingo/         Card model, local/Upstash stores, and event broker
internal/server/        HTTP API, SSE handler, and static file routes
web/                    HTML, PWA manifest, and service worker
web/static/             Vanilla JavaScript, CSS, and icons
.github/workflows/      Test, build, and secret-gated Render deployment
Dockerfile              Multi-stage non-root container build
render.yaml             Free single-instance Render Blueprint
```
