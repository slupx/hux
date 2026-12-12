# hux

<p>
  <img style="width: 400px; max-width: 100%; height: auto" src=".github/assets/banner.png" alt="hux banner" width="100%" />
</p>


Self-hosted webhook broker shipped as a single Go binary with an embedded React UI and PostgreSQL-backed reliable delivery. Ingest webhooks on unique pipe URLs, fan out to multiple targets, and inspect or replay deliveries without running Redis, RabbitMQ, or Kafka.

![hux Studio Dashboard](.github/assets/dashboard.png)

## Features

- **PostgreSQL-native queue**: Uses `FOR UPDATE SKIP LOCKED` with `LISTEN/NOTIFY` and a periodic fallback repoll — zero external broker dependencies, safe for horizontal scaling and graceful shutdowns.
- **Retries & Dead Letter Queue**: Exponential backoff on failed deliveries, automatic DLQ promotion after max attempts, and single or filtered bulk DLQ replay.
- **Byte-for-byte payload preservation**: Stores raw webhook bodies (`bytea`) and headers (`jsonb`) unmodified so downstream targets can verify HMAC signatures.
- **Embedded Studio UI**: Single-binary web dashboard (`//go:embed`) for managing Pipes, Targets, Connections, and inspecting delivery payloads and attempt history.
- **Observability**: Structured JSON logging via `log/slog` and a Prometheus `/metrics` endpoint (`hux_events_ingested_total`, `hux_deliveries_total`, `hux_delivery_duration_seconds`).

## Quick Start

### Docker Compose

Create a `docker-compose.yml`:

```yaml
services:
  db:
    image: postgres:18-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: admin
      POSTGRES_PASSWORD: password
      POSTGRES_DB: db
    volumes:
      - pgdata:/var/lib/postgresql
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U admin -d db"]
      interval: 5s
      timeout: 5s
      retries: 5

  hux:
    build: .
    restart: unless-stopped
    depends_on:
      db:
        condition: service_healthy
    ports:
      - "8080:8080"
    environment:
      PORT: "8080"
      DATABASE_URL: "postgresql://admin:password@db:5432/db?sslmode=disable"
      DELIVERY_WORKERS: "50"

volumes:
  pgdata:
```

Start the stack (database migrations run automatically on startup):

```bash
docker compose up --build
```

Open `http://localhost:8080` to access the Studio UI, create a pipe and target, and send test webhooks to `POST http://localhost:8080/in/<slug>`.

### Local Development

```bash
cp .env.example .env
make infra-up       # starts Postgres via docker-compose.local.yml
make build-web      # builds web/dist for go:embed
make server-run     # runs cmd/server/main.go
```

An optional mock webhook receiver is included for local testing (`50–200ms` latency, configurable failure rate):

```bash
go run ./cmd/mock-target -port 9000 -fail-rate 0.25
```

### Environment Variables

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `DATABASE_URL` | Yes | — | PostgreSQL connection URI |
| `PORT` | Yes | `8080` (Docker) | HTTP listen port |
| `DELIVERY_WORKERS` | No | `50` | Number of concurrent delivery worker goroutines |

## Tech Stack

- **Backend**: Go 1.26, `chi/v5`, `pgx/v5`, `goose/v3`, `log/slog`, Prometheus Go client
- **Database**: PostgreSQL 18 (`uuidv7()`, `FOR UPDATE SKIP LOCKED`, `LISTEN/NOTIFY`)
- **Frontend**: React 19, Vite 8, embedded into the Go binary via `//go:embed`

## Roadmap

- [ ] CLI tunnel (`cmd/cli`) to stream and replay production webhooks directly to `localhost`
- [ ] Webhook payload schema drift detection and alerts
- [ ] Inbound HMAC signature verification per pipe
- [ ] Authentication and per-slug rate limiting
- [ ] Outbound SSRF protection for target URL resolution
