<p align="center">
  <img src=".github/assets/banner.png" alt="hux banner" width="100%" />
</p>

# hux

Self-hosted webhook broker shipped as a single Go binary with an embedded React UI and PostgreSQL-backed reliable delivery. Ingest webhooks on unique pipe URLs, fan out to multiple targets, and inspect or replay deliveries without running Redis, RabbitMQ, or Kafka.

![hux Studio Dashboard](.github/assets/dashboard.png)

## Features

- **PostgreSQL-native queue**: Uses `FOR UPDATE SKIP LOCKED` with `LISTEN/NOTIFY` and a periodic fallback repoll — zero external broker dependencies, safe for horizontal scaling and graceful shutdowns.
- **Retries & Dead Letter Queue**: Exponential backoff on failed deliveries, automatic DLQ promotion after max attempts, and single or filtered bulk DLQ replay.
- **Byte-for-byte payload preservation**: Stores raw webhook bodies (`bytea`) and headers (`jsonb`) unmodified so downstream targets can verify HMAC signatures.
- **Embedded UI & Admin Auth**: Single-binary React dashboard (`//go:embed`) protected by `HttpOnly` session cookies and CSRF tokens for managing Pipes, Targets, Connections, and inspecting delivery payloads and attempt history.
- **Observability**: Environment-aware `log/slog` logging (text in `dev`, JSON in `prod`), Prometheus `/metrics` endpoint (`hux_events_ingested_total`, `hux_deliveries_total`, `hux_delivery_duration_seconds`), and an optional Prometheus + Grafana monitoring stack.

## Quick Start (Deploy on a VPS)

Prerequisite: Docker and the Docker Compose plugin installed on your server.

### 1. Clone the repository

```bash
git clone https://github.com/slupx/hux.git
cd hux
```

### 2. Create your `.env` file

Copy the template and replace the placeholder passwords:

```bash
cp .env.example .env
```

Minimal `.env` for running `docker-compose.yml` on a VPS:

```env
PORT=8080
DELIVERY_WORKERS=50
GOMEMLIMIT=256MiB

HUX_ADMIN_USER=admin
HUX_ADMIN_PASSWORD=your-strong-admin-password

POSTGRES_USER=hux
POSTGRES_PASSWORD=your-strong-db-password
POSTGRES_DB=hux

# Only needed if you enable the monitoring profile
GRAFANA_ADMIN_USER=admin
GRAFANA_ADMIN_PASSWORD=your-strong-grafana-password
```

### 3. Start the stack

Default (`db` + `hux` pulled from `ghcr.io/slupx/hux:latest`):

```bash
docker compose up -d
```

With Prometheus + Grafana (`monitoring` profile):

```bash
docker compose --profile monitoring up -d
```

Check that containers are running and migrations succeeded:

```bash
docker compose ps
docker compose logs -f hux
```

### 4. Open the UI & send a test webhook

1. Visit `http://<your-server-ip>:8080` (for production, put a reverse proxy like Caddy or Nginx with HTTPS in front of port `8080` so `Secure` session cookies work over TLS).
2. Sign in with `HUX_ADMIN_USER` and `HUX_ADMIN_PASSWORD`.
3. Create a **Target** (your destination URL), create a **Pipe**, and drag the target onto the pipe.
4. Send a test webhook to the pipe's URL:

```bash
curl -X POST http://<your-server-ip>:8080/in/<pipe-slug> \
  -H "Content-Type: application/json" \
  -d '{"event":"ping"}'
```

If you enabled `--profile monitoring`, Prometheus (`127.0.0.1:9090`) and Grafana (`127.0.0.1:3000`, pre-loaded with the `hux — Webhook Broker` dashboard) are bound to localhost — access them via SSH port forwarding (`ssh -L 3000:127.0.0.1:3000 user@your-vps`).

### Updating to the latest release

```bash
docker compose pull hux
docker compose up -d
```

## Local Development

```bash
cp .env.example .env
make infra-up       # starts Postgres via docker-compose.local.yml
make build-web      # builds web/dist for go:embed
make server-run     # runs cmd/server/main.go
```

Optional mock target for testing deliveries, latency (`50–200ms`), retries, and DLQ:

```bash
go run ./cmd/mock-target -port 9000 -fail-rate 0.25
```

## Environment Variables

All variables from [.env.example](.env.example):

### Core Application

| Variable | Default | Description |
| --- | --- | --- |
| `APP_ENV` | `dev` | `dev` uses human-readable text logs and non-secure cookies for `http://localhost`; `prod` / `production` switches to JSON logs and `Secure` cookies (hardcoded to `prod` in `docker-compose.yml` and `Dockerfile`). |
| `PORT` | `8080` | Port `hux` listens on (and host port mapped in `docker-compose.yml`). |
| `DELIVERY_WORKERS` | `50` | Number of concurrent outbound webhook delivery worker goroutines. |
| `GOMEMLIMIT` | `256MiB` | Soft memory limit for the Go garbage collector. |
| `HUX_ADMIN_USER` | `admin` | Admin username for the web UI and `/api/v1/*` API. |
| `HUX_ADMIN_PASSWORD` | — *(required)* | Admin password. Server refuses to start if unset. |

### Local Development (`docker-compose.local.yml`)

| Variable | Default | Description |
| --- | --- | --- |
| `DATABASE_URL` | — *(required locally)* | PostgreSQL connection string used when running `cmd/server` directly outside Docker (constructed automatically from `POSTGRES_*` inside `docker-compose.yml`). |
| `GOOSE_MIGRATION_DIR` | `internal/storage/migrations` | Directory read by the `goose` CLI when running `make migrate-up` / `make migrate-down` manually. |

### Production Stack (`docker-compose.yml`)

| Variable | Default | Description |
| --- | --- | --- |
| `POSTGRES_USER` | `hux` | PostgreSQL role created by the `db` container and used in `hux`'s `DATABASE_URL`. |
| `POSTGRES_PASSWORD` | — *(required)* | PostgreSQL password for the `db` container. |
| `POSTGRES_DB` | `hux` | PostgreSQL database name created on first boot. |
| `GRAFANA_ADMIN_USER` | `admin` | Grafana admin username (used when `--profile monitoring` is enabled). |
| `GRAFANA_ADMIN_PASSWORD` | — | Grafana admin password (set when using `--profile monitoring`). |

## Tech Stack

- **Backend**: Go 1.26, `chi/v5`, `pgx/v5`, `goose/v3`, `log/slog`, Prometheus Go client
- **Database**: PostgreSQL 18 (`uuidv7()`, `FOR UPDATE SKIP LOCKED`, `LISTEN/NOTIFY`)
- **Frontend**: React 19, Vite 8, embedded into the Go binary via `//go:embed`

## Roadmap

- [x] Admin authentication for management UI and API
- [ ] CLI tunnel (`cmd/cli`) to stream and replay production webhooks directly to `localhost`
- [ ] Webhook payload schema drift detection and alerts
- [ ] Inbound HMAC signature verification per pipe
- [ ] Per-slug and management API rate limiting
- [ ] Outbound SSRF protection for target URL resolution
