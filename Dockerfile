# Stage 1: build static pure-Go binary (zero CGo / zero GCC required)
FROM golang:1.26-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/wpp-audio-sticker-bot ./cmd/bot

# Stage 2: minimal runtime with ffmpeg and non-root user
FROM alpine:3.21
RUN apk add --no-cache ffmpeg ca-certificates tzdata \
    && adduser -D -H -u 10001 botuser \
    && mkdir -p /data \
    && chown -R botuser:botuser /data

USER botuser
WORKDIR /home/botuser
COPY --from=builder /out/wpp-audio-sticker-bot /usr/local/bin/wpp-audio-sticker-bot

ENV BOT_DB_PATH=/data/session.db \
    BOT_HTTP_ADDR=:8080

EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/wpp-audio-sticker-bot"]
