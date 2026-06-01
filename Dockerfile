# ─── Base builder ────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder
RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# ─── API binary ──────────────────────────────────────────────────────────────
FROM builder AS api-builder
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /bin/api ./cmd/server

# ─── Worker binary ───────────────────────────────────────────────────────────
FROM builder AS worker-builder
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /bin/worker ./cmd/worker

# ─── API runtime image ───────────────────────────────────────────────────────
FROM alpine:3.19 AS api
RUN apk add --no-cache ca-certificates tzdata
COPY --from=api-builder /bin/api /usr/local/bin/api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]

# ─── Worker runtime image ────────────────────────────────────────────────────
FROM alpine:3.19 AS worker
RUN apk add --no-cache ca-certificates tzdata
COPY --from=worker-builder /bin/worker /usr/local/bin/worker
ENTRYPOINT ["/usr/local/bin/worker"]
