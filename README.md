<p>
  <img src=".github/assets/banner.png" alt="hux" width="320" />
</p>

# hux

Self-hosted webhook broker shipped as a single Go binary with an embedded React UI and PostgreSQL-backed reliable delivery. Ingest webhooks on unique pipe URLs, fan out to multiple targets, and inspect or replay deliveries without running Redis, RabbitMQ, or Kafka.

<table>
  <tr>
    <td align="center" width="50%">
      <img src=".github/assets/pipes_dashboard.png" alt="hux Pipes & Targets Editor" width="100%" />
      <br />
      <sub><b>Pipes &amp; Targets</b> — visual routing &amp; drag-and-drop fan-out</sub>
    </td>
    <td align="center" width="50%">
      <img src=".github/assets/deliveries_dashboard.png" alt="hux Deliveries Inspector" width="100%" />
      <br />
      <sub><b>Deliveries</b> — filtering, payload inspection &amp; DLQ replay</sub>
    </td>
  </tr>
</table>

## Features

- **PostgreSQL-native queue:** Uses `FOR UPDATE SKIP LOCKED` with `LISTEN/NOTIFY` and a periodic fallback repoll — zero external broker dependencies, with horizontal scaling and graceful shutdown out of the box.
- **Fan-out routing:** Ingest once into a Pipe and reliably fan out deliveries to multiple independent Targets.
- **Retries & Dead Letter Queue:** Exponential backoff on failed deliveries, automatic DLQ promotion after max attempts, and single or filtered bulk replay.
- **Time-partitioned attempt logs:** `delivery_attempts` uses daily PostgreSQL range partitions with a background retention manager that pre-creates upcoming partitions and drops expired days in O(1) (`ATTEMPTS_RETENTION_DAYS`, default `14`).
- **Byte-for-byte payload preservation & HMAC signing:** Stores raw webhook bodies (`bytea`) and headers (`jsonb`) unmodified, and optionally signs outbound deliveries with timestamped `HMAC-SHA256` (`X-Hux-Signature`, `X-Hux-Timestamp`) per target.
- **CLI live tunnel & replay (`hux`):** Stream live webhooks from any pipe over WebSocket (`hux listen`) or replay stored events (`hux replay`) directly to `localhost`.
- **Embedded UI & Admin Auth:** Single-binary React dashboard (`//go:embed`) protected by `HttpOnly` session cookies and CSRF tokens to manage routing and inspect delivery history.
- **Observability:** Structured `log/slog` logging (text in `dev`, JSON in `prod`), Prometheus `/metrics` endpoint, and an optional Prometheus + Grafana stack via Docker Compose profiles.

## Quick Start (Deploy on a VPS)

Prerequisite: Docker and the Docker Compose plugin installed on your server.

### 1. Download `docker-compose.yml` and `.env.example`

```bash
mkdir hux && cd hux
curl -fsSLO https://raw.githubusercontent.com/slupx/hux/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/slupx/hux/main/.env.example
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
ATTEMPTS_RETENTION_DAYS=14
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

Optional: if you also want Prometheus + Grafana (`monitoring` profile), download the `deploy/` configs and start with `--profile monitoring`:

```bash
mkdir -p deploy/prometheus deploy/grafana/provisioning/datasources deploy/grafana/provisioning/dashboards deploy/grafana/dashboards
curl -fsSL https://raw.githubusercontent.com/slupx/hux/main/deploy/prometheus/prometheus.yml -o deploy/prometheus/prometheus.yml
curl -fsSL https://raw.githubusercontent.com/slupx/hux/main/deploy/grafana/provisioning/datasources/prometheus.yml -o deploy/grafana/provisioning/datasources/prometheus.yml
curl -fsSL https://raw.githubusercontent.com/slupx/hux/main/deploy/grafana/provisioning/dashboards/dashboards.yml -o deploy/grafana/provisioning/dashboards/dashboards.yml
curl -fsSL https://raw.githubusercontent.com/slupx/hux/main/deploy/grafana/dashboards/hux.json -o deploy/grafana/dashboards/hux.json

docker compose --profile monitoring up -d
```

Check that containers are running and migrations succeeded:

```bash
docker compose ps
docker compose logs -f hux
```

### Updating to the latest release

```bash
docker compose pull hux
docker compose up -d
```

## hux CLI

Stream live webhooks from a production or local pipe to `localhost`, or replay any stored event by ID.

### Install

Download a prebuilt archive for Linux, macOS, or Windows from [GitHub Releases](https://github.com/slupx/hux/releases), or install with Go:

```bash
go install github.com/slupx/hux/cmd/hux@latest
```

### Usage

```bash
# Stream live webhooks from a pipe to localhost over WebSocket
hux listen --pipe <pipe_id> --to http://localhost:3000/webhook

# Replay a single stored event to localhost
hux replay --event <event_id> --to http://localhost:3000/webhook
```

Both commands authenticate via HTTP Basic Auth and accept `--server` (`HUX_SERVER_URL`, default `http://localhost:8080`), `--user` (`HUX_ADMIN_USER`, default `admin`), and `--password` (`HUX_ADMIN_PASSWORD`).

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

| Variable             | Default        | Description                                                                                                                                                                                                         |
| -------------------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `APP_ENV`            | `dev`          | `dev` uses human-readable text logs and non-secure cookies for `http://localhost`; `prod` / `production` switches to JSON logs and `Secure` cookies (hardcoded to `prod` in `docker-compose.yml` and `Dockerfile`). |
| `PORT`               | `8080`         | Port `hux` listens on (and host port mapped in `docker-compose.yml`).                                                                                                                                               |
| `DELIVERY_WORKERS`        | `50`           | Number of concurrent outbound webhook delivery worker goroutines.                                                                                                                                                   |
| `ATTEMPTS_RETENTION_DAYS` | `14`           | Number of days to retain daily `delivery_attempts` partitions before automatic cleanup.                                                                                                                             |
| `GOMEMLIMIT`              | `256MiB`       | Soft memory limit for the Go garbage collector.                                                                                                                                                                     |
| `HUX_ADMIN_USER`     | `admin`        | Admin username for the web UI and `/api/v1/*` API.                                                                                                                                                                  |
| `HUX_ADMIN_PASSWORD` | — _(required)_ | Admin password. Server refuses to start if unset.                                                                                                                                                                   |

### Local Development (`docker-compose.local.yml`)

| Variable              | Default                       | Description                                                                                                                                                    |
| --------------------- | ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`        | — _(required locally)_        | PostgreSQL connection string used when running `cmd/server` directly outside Docker (constructed automatically from `POSTGRES_*` inside `docker-compose.yml`). |
| `GOOSE_MIGRATION_DIR` | `internal/storage/migrations` | Directory read by the `goose` CLI when running `make migrate-up` / `make migrate-down` manually.                                                               |

### Production Stack (`docker-compose.yml`)

| Variable                 | Default        | Description                                                                       |
| ------------------------ | -------------- | --------------------------------------------------------------------------------- |
| `POSTGRES_USER`          | `hux`          | PostgreSQL role created by the `db` container and used in `hux`'s `DATABASE_URL`. |
| `POSTGRES_PASSWORD`      | — _(required)_ | PostgreSQL password for the `db` container.                                       |
| `POSTGRES_DB`            | `hux`          | PostgreSQL database name created on first boot.                                   |
| `GRAFANA_ADMIN_USER`     | `admin`        | Grafana admin username (used when `--profile monitoring` is enabled).             |
| `GRAFANA_ADMIN_PASSWORD` | —              | Grafana admin password (set when using `--profile monitoring`).                   |

## Tech Stack

- **Backend**: Go 1.26, `chi/v5`, `pgx/v5`, `goose/v3`, `log/slog`, Prometheus Go client
- **Database**: PostgreSQL 18 (`uuidv7()`, `FOR UPDATE SKIP LOCKED`, `LISTEN/NOTIFY`)
- **Frontend**: React 19, Vite 8, embedded into the Go binary via `//go:embed`

## Roadmap

- [x] Admin authentication for management UI and API
- [x] Optional outbound HMAC-SHA256 webhook signing with timestamp replay protection
- [x] CLI tunnel (`cmd/hux`) to stream and replay production webhooks directly to `localhost`
- [ ] Webhook payload schema drift detection and alerts
- [ ] Inbound HMAC signature verification per pipe
- [ ] Per-slug and management API rate limiting
- [ ] Outbound SSRF protection for target URL resolution
