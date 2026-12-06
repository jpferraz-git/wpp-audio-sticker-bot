# Socratic Learning Roadmap & Implementation Phases (Go)

> **INSTRUCTION FOR AGENT:** Before starting ANY milestone below, trigger the **Hard Stop Protocol** defined in `AGENT_RULES.md`. Present trade-offs, ask the Socratic questions, clarify doubts into Obsidian, and run the Quiz (`QUIZ_PROTOCOL.md`) before writing code.

---

## Phase 0: Architectural Alignment, Toolchain & Go Fundamentals
- **Concepts:** `go.mod`, `cmd/` vs `internal/` compiler enforcement, `error` as values, error wrapping (`%w`) & `errors.Is`, `log/slog`, public bot anti-spam architecture.
- **Status:** Socratic questions answered → Obsidian documented → **Quiz Phase 0 pending**.

---

## Phase 1: WhatsApp Connection (`whatsmeow`), SQLite Session & Graceful Shutdown
**Objective:** Connect a dedicated WhatsApp account (QR Code / Pairing Code), persist multi-device session in SQLite, parse DM commands (`!som 0:42-0:47`), and shut down cleanly on `SIGINT`/`SIGTERM`.

### Milestone 1.1: Multi-Device Auth, Pure-Go SQLite & Context Lifecycle
- **Go Concepts:** `context.Context`, `signal.NotifyContext`, `defer`, pointer vs value receivers, `database/sql` + `modernc.org/sqlite`.
- **Mandatory Socratic Questions:**
  1. *Why choose a pure-Go SQLite driver (`modernc.org/sqlite`) instead of `mattn/go-sqlite3` (CGo) in an open-source Go binary?*
  2. *What happens if a bot running in production receives `SIGTERM` (e.g., container restart) without handling `signal.NotifyContext`?*

---

## Phase 2: Media Pipeline (`ffmpeg`) & Real Go Concurrency
**Objective:** Convert videos (and trimmed ranges) into 512×512 animated `.webp` + 48kHz mono `.ogg` (Opus) in parallel, guarded by a bounded worker pool and per-sender rate limiter.

### Milestone 2.1: `ffmpeg` Wrapper, Safe Temp Files & `errgroup`
- **Go Concepts:** `os/exec.CommandContext`, `os.MkdirTemp` + `defer os.RemoveAll`, `errgroup.WithContext`, consumer-defined interfaces.
- **Mandatory Socratic Questions:**
  1. *What happens to the OS `ffmpeg` process if we use `exec.Command` (without context) and a corrupted video hangs for 10 minutes?*
  2. *Why define a small interface (e.g., `MediaProcessor`) in the consumer package rather than coupling directly to the concrete struct?*

### Milestone 2.2: Worker Pool, Backpressure & Rate Limit (`-race`)
- **Go Concepts:** Goroutines, buffered channels, fan-out workers, `select` with `default`, `sync.Mutex`, `sync.WaitGroup`, table-driven tests + `go test -race`.
- **Mandatory Socratic Questions:**
  1. *In a public bot, if 30 users send videos at once, why does spawning unbounded `go process(video)` goroutines crash the server — and how does a Worker Pool with a buffered channel fix it?*
  2. *Why does Go's built-in `map` panic with `concurrent map read and map write` if two workers update rate-limit entries for different phone numbers simultaneously?*

---

## Phase 3: Native Sound Sticker Protocol (Protobuf & Media Encryption)
**Objective:** Build and send native WhatsApp sound stickers (`Message[134] -> FutureProofMessage[1] -> StickerMessage[26] -> AudioMessage[26]`) with a valid `streamingSidecar`.

### Milestone 3.1: Protobuf Wire Format (`protowire`) & `streamingSidecar`
- **Go Concepts:** `protowire` (varints, wire type 2 length-delimited fields), byte slices, `crypto/hmac` + `crypto/sha256` chunked hashing (64 KB).
- **Mandatory Socratic Questions:**
  1. *Why does WhatsApp require a `streamingSidecar` in the sound sticker's `AudioMessage`?*
  2. *Why use `protowire` unknown fields in Go instead of forking and editing `whatsmeow`'s generated protobuf files?*

---

## Phase 4: Embedded Mini Web UI (`net/http` + `embed`) & Free Deployment
**Objective:** Serve a lightweight trim-and-send Web UI directly from the Go binary using short-lived `wa.me` tokens, plus multi-stage Docker & GitHub Actions CI.

### Milestone 4.1: `net/http`, `//go:embed`, Upload Guards & Zero-Cost Deploy
- **Go Concepts:** Go 1.22+ `net/http` routing, `//go:embed`, `http.MaxBytesReader`, `time.Ticker` cleanup loop, `CGO_ENABLED=0` multi-stage Docker, GitHub Actions CI.
- **Mandatory Socratic Questions:**
  1. *Why is the `wa.me/BOT?text=FIG-XXXX` token flow safer than a web form where anyone types a destination phone number?*
  2. *What does `http.MaxBytesReader` protect against on a public video upload endpoint?*
