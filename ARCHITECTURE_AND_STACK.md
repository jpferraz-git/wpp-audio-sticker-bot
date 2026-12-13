# System Architecture & Code Structure: WhatsApp Audio Sticker Bot (Go)

## 1. Product Goal
Provide a **100% free, public, open-source** WhatsApp bot that lets non-technical users turn videos (or video links with custom timestamps like `0:42-0:47`) into **native animated WhatsApp stickers with audio**, without installing anything or touching a terminal.

## 2. High-Level Architecture (Decoupled Core)

```text
                    ┌──────────────────────────────────────────┐
                    │       Input Adapters (Transports)        │
                    ├────────────────────┬─────────────────────┤
                    │ WhatsApp DM (MVP)  │ Mini Web UI (Ph. 4) │
                    │ !som 0:42-0:47     │ net/http + go:embed │
                    │ (dedicated SIM)    │ -> wa.me?text=TOKEN │
                    └─────────┬──────────┴──────────┬──────────┘
                              │                     │
                              ▼                     ▼
                    ┌──────────────────────────────────────────┐
                    │     Worker Pool & Anti-Abuse Layer       │
                    │  - Buffered channel + fixed N workers    │
                    │  - Per-sender rate limit (sync.Mutex)    │
                    │  - Non-blocking backpressure (select)    │
                    └────────────────────┬─────────────────────┘
                                         │
                                         ▼
                    ┌──────────────────────────────────────────┐
                    │       Media Pipeline (internal/media)    │
                    │  - Temp dir per job (defer RemoveAll)    │
                    │  - errgroup parallel ffmpeg execution:   │
                    │    1) 512x512 animated WebP (<= 500 KB)  │
                    │    2) 48kHz mono Ogg/Opus + Sidecar      │
                    └────────────────────┬─────────────────────┘
                                         │
                                         ▼
                    ┌──────────────────────────────────────────┐
                    │   Native Sound Sticker Protobuf Sender   │
                    │  Message[134] -> FutureProofMessage[1]   │
                    │    -> StickerMessage[26]                 │
                    │      -> AudioMessage[26] (protowire)     │
                    └──────────────────────────────────────────┘
```

## 3. Key Architectural Decisions
- **Native Sound Sticker Envelope (2026 Protocol):** Uses WhatsApp's native Protobuf structure (`Message[134] -> FutureProofMessage[1] -> StickerMessage[26] -> AudioMessage[26]` with 64 KB chunk HMAC-SHA256 `streamingSidecar`), encoded cleanly via `google.golang.org/protobuf/encoding/protowire` without monkey-patching.
- **DM-First + Tokenized `wa.me` Web UI (Anti-Spam & Zero Moderation):**
  - Public open groups are avoided (high NSFW/ban risk).
  - Users either message the dedicated bot number directly in DM or trim a video on the embedded Web UI, which returns a short-lived token (`FIG-XXXX`) and a `https://wa.me/<BOT>?text=FIG-XXXX` button. Clicking Send proves phone ownership naturally with zero login/SMS and zero third-party spam risk.
- **Zero Permanent Media Storage:** Every uploaded/downloaded clip lives inside `os.MkdirTemp` and is deleted immediately via `defer os.RemoveAll`.
- **Zero-Cost Hosting & Single-Binary Portability:** Compiles with `CGO_ENABLED=0` (using pure-Go SQLite `modernc.org/sqlite`) into a single static binary; runs on Oracle Cloud Always Free (ARM) or any personal machine + free Cloudflare Tunnel.

## 4. Stack (Stdlib-First)
| Layer | Choice | Why |
| :--- | :--- | :--- |
| Language | Go (1.22+) | Low RAM (~15–30 MB), native concurrency, single static binary |
| WhatsApp Protocol | `go.mau.fi/whatsmeow` | Mature multi-device Go client, no headless Chrome |
| Protobuf Wire Encoding | `google.golang.org/protobuf/encoding/protowire` | Clean unknown-field encoding for field 134 / 26 |
| Session DB | `database/sql` + `modernc.org/sqlite` | Pure-Go SQLite, no CGo/GCC needed for cross-compile |
| Media Processing | External `ffmpeg` via `os/exec.CommandContext` | Battle-tested codecs, strict timeout cancellation |
| Concurrency | `chan`, `sync`, `golang.org/x/sync/errgroup` | Bounded worker pool + parallel WebP/Opus encoding |
| Web UI (Phase 4) | `net/http` + `//go:embed` | Zero frontend build pipeline or extra server |
| Logging | `log/slog` (stdlib) | Structured JSON/text logging out of the box |

## 5. Repository & Package Structure
```text
wpp-audio-sticker-bot/
├── AGENT_RULES.md             # Socratic mentor rules & Go standards
├── ARCHITECTURE_AND_STACK.md  # This document
├── LEARNING_ROADMAP.md        # Phased Socratic learning milestones
├── QUIZ_PROTOCOL.md           # Active recall quiz rules
├── README.md                  # Quickstart and project overview
├── go.mod / go.sum            # Go module definition (created in Phase 1)
├── cmd/
│   └── bot/
│       └── main.go            # Entrypoint: config wiring, OS signals, graceful shutdown
├── internal/                  # Compiler-enforced private packages
│   ├── domain/                # Shared models (models.go), interfaces (contracts.go), sentinel errors (errors.go)
│   ├── config/                # Env vars parsing, defaults, fail-fast validation
│   ├── whatsapp/              # whatsmeow client, parser, localized messages catalog, native sound envelope
│   ├── worker/                # Fixed worker pool, backpressure, per-sender rate limiter
│   ├── media/                 # ffmpeg runner (WebP + Ogg/Opus) and safe temp cleanup
│   └── web/                   # Embedded Web UI (net/http + go:embed) + single-use wa.me token store
├── Dockerfile                 # Multi-stage minimal image (Alpine + ffmpeg + non-root)
└── .github/workflows/ci.yml   # gofmt, go vet, go test -race, linux/arm64 cross-compile
```

### Dependency Flow (No Circular Imports)
- `internal/domain` has **zero external dependencies** and defines canonical models, sentinel errors, and service contracts (`MediaProcessor`, `Delivery`, `JobEnqueuer`, `TokenConsumer`).
- `cmd/bot` wires everything together (`config`, `media`, `worker`, `whatsapp`, `web`).
- `internal/worker` depends only on `internal/domain`, never on `whatsmeow` or `ffmpeg` directly — making concurrency and rate-limit tests fast and deterministic with `go test -race`.
- `internal/media` knows nothing about WhatsApp; it only converts input media + time range into `domain.MediaResult`.
