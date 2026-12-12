# Stage 1: Build embedded frontend assets
FROM node:22-alpine AS web-builder
WORKDIR /src/web

COPY web/package.json web/package-lock.json ./
RUN npm ci

COPY web/index.html web/vite.config.js ./
COPY web/public ./public
COPY web/src ./src
RUN npm run build

# Stage 2: Build static Go binary with embedded web/dist and SQL migrations
FROM golang:1.26-alpine AS go-builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/server ./cmd/server
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/hux ./cmd/server

# Stage 3: Minimal non-root runtime image (includes CA certs for HTTPS webhook delivery)
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=go-builder /out/hux /hux

ENV APP_ENV=prod
ENV PORT=8080
EXPOSE 8080

USER nonroot:nonroot
ENTRYPOINT ["/hux"]
