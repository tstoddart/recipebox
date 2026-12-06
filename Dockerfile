# Stage 1: Build static Go binary
FROM golang:1.27-alpine AS builder

WORKDIR /src
RUN apk add --no-cache ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-s -w -extldflags '-static'" \
    -trimpath \
    -o /bin/recipebox ./cmd/server

# Stage 2: Ultra-lightweight secure Alpine runtime
FROM alpine:3.21

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 1000 appgroup && \
    adduser -u 1000 -G appgroup -s /sbin/nologin -D appuser && \
    mkdir -p /data/images /data/backups && \
    chown -R appuser:appgroup /data /app

COPY --from=builder /bin/recipebox /app/recipebox
COPY --from=builder /src/app/static /app/static

ENV DATA_DIR=/data
ENV STATIC_DIR=/app/static
EXPOSE 8000
USER appuser:appgroup

ENTRYPOINT ["/app/recipebox"]
