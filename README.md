# WhatsApp Audio Sticker Bot (Go)

Free, public, open-source WhatsApp bot written in **Go** that converts videos (and custom time ranges) into **native WhatsApp animated stickers with audio**.

## Features
- **Native Sound Stickers (2026 Protocol):** Embeds Ogg/Opus audio + 64 KiB chunked `streamingSidecar` inside WhatsApp's native `AudioStickerMessage` Protobuf envelope (`134 -> 1 -> 26 -> 26`).
- **Multilingual Commands (PT / EN / ES):**
  - `!som` / `!fs` / `!audio` / `!ajuda` (Portuguese)
  - `!sound` / `!snd` / `!help` (English)
  - `!sonido` / `!son` / `!ayuda` (Spanish)
  - Supports custom trim ranges like `!som 0:05-0:10`.
- **Embedded Mini Web UI (`net/http` + `//go:embed`):** Non-technical users upload a video, pick start/end seconds visually, and get a single-use `FIG-XXXXXX` code with a `wa.me` button — zero login, zero SMS, zero third-party spam.
- **Built for Public Load:** Fixed Worker Pool + non-blocking backpressure (`select/default`), per-sender sliding-window rate limit (`sync.Mutex`), `exec.CommandContext` timeouts, and zero permanent video storage (`os.MkdirTemp` + `defer os.RemoveAll`).
- **Single Static Binary:** Pure-Go SQLite (`modernc.org/sqlite` with `WAL` + `busy_timeout`), `CGO_ENABLED=0` cross-compile ready (x86_64 & ARM64).

## Quickstart (Local)
Requirements: **Go 1.26+** and **`ffmpeg`** in `PATH`.

```bash
go run ./cmd/bot
```
1. Scan the terminal QR code in **WhatsApp > Linked Devices** (use a dedicated SIM for public bots).
2. Send a video in DM with caption `!som` or `!som 0:02-0:08` (or open `http://localhost:8080`).

## Quickstart (Docker)
```bash
docker build -t wpp-audio-sticker-bot .
docker run --rm -it -p 8080:8080 -v "$(pwd)/data:/data" \
  -e BOT_PHONE_NUMBER=5511999999999 \
  wpp-audio-sticker-bot
```

## Environment Variables
| Variable | Default | Description |
| :--- | :--- | :--- |
| `BOT_MAX_VIDEO_MB` | `16` | Maximum upload/video size in MB (1–100) |
| `BOT_MAX_DURATION_SEC` | `10` | Maximum sticker duration in seconds (1–30) |
| `BOT_WORKERS` | `4` | Fixed concurrent `ffmpeg` workers (1–64) |
| `BOT_RATE_LIMIT_PER_MIN` | `5` | Max requests per sender per minute |
| `BOT_DB_PATH` | `data/session.db` | SQLite session database path |
| `BOT_HTTP_ADDR` | `:8080` | Embedded Web UI address (set empty `""` to disable) |
| `BOT_PHONE_NUMBER` | `""` | Bot phone digits (e.g. `5511999999999`) for `wa.me` links |
| `BOT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

## Development & Verification
```bash
gofmt -w .
go vet ./...
go test -race -v ./...
```

## Architecture & Learning Docs
- [ARCHITECTURE_AND_STACK.md](./ARCHITECTURE_AND_STACK.md)
- [LEARNING_ROADMAP.md](./LEARNING_ROADMAP.md)
- [AGENT_RULES.md](./AGENT_RULES.md)
- [QUIZ_PROTOCOL.md](./QUIZ_PROTOCOL.md)
