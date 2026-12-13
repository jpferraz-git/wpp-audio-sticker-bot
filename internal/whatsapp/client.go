package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/media"
	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/web"
	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/worker"
	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite" // Pure-Go SQLite driver (CGO_ENABLED=0 compatible)
)

const (
	// maxMessageAge drops stale backlog messages received after reconnect to avoid flood bans.
	maxMessageAge = 5 * time.Minute
)

// JobEnqueuer is a minimal interface decoupling WhatsApp ingestion from the concrete worker pool.
type JobEnqueuer interface {
	Enqueue(job worker.Job) error
}

// TokenConsumer claims single-use video clips uploaded via the Web UI.
type TokenConsumer interface {
	Consume(code string) (web.PendingClip, bool)
}

// Bot wraps a whatsmeow client, its SQLite session container, and the bounded media queue.
type Bot struct {
	client         *whatsmeow.Client
	container      *sqlstore.Container
	logger         *slog.Logger
	maxDurationSec int
	maxVideoBytes  uint64
	queue          JobEnqueuer
	tokens         TokenConsumer
}

// NewBot opens the pure-Go SQLite session store (with WAL + busy_timeout) and prepares the WhatsApp client.
func NewBot(ctx context.Context, dbPath string, maxVideoMB, maxDurationSec int, logger *slog.Logger) (*Bot, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create session db dir: %w", err)
	}

	// WAL allows concurrent reads alongside writes; busy_timeout prevents immediate SQLITE_BUSY errors.
	dsn := fmt.Sprintf(
		"file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)",
		dbPath,
	)

	container, err := sqlstore.New(ctx, "sqlite", dsn, nil)
	if err != nil {
		return nil, fmt.Errorf("open sqlite session store: %w", err)
	}

	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return nil, fmt.Errorf("load whatsapp device: %w", err)
	}

	client := whatsmeow.NewClient(device, nil)
	bot := &Bot{
		client:         client,
		container:      container,
		logger:         logger,
		maxDurationSec: maxDurationSec,
		maxVideoBytes:  uint64(maxVideoMB) * 1024 * 1024,
	}

	client.AddEventHandler(bot.handleEvent)
	return bot, nil
}

// SetQueue attaches the worker pool used to process incoming media jobs asynchronously.
func (b *Bot) SetQueue(q JobEnqueuer) {
	b.queue = q
}

// SetTokenStore attaches the single-use Web UI token store for wa.me claim codes.
func (b *Bot) SetTokenStore(ts TokenConsumer) {
	b.tokens = ts
}

// Connect authenticates via terminal QR code on first run, or reconnects using the stored session.
func (b *Bot) Connect(ctx context.Context) error {
	if b.client.Store.ID == nil {
		qrChan, err := b.client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("request qr channel: %w", err)
		}
		if err := b.client.Connect(); err != nil {
			return fmt.Errorf("connect whatsapp for qr login: %w", err)
		}

		for evt := range qrChan {
			switch evt.Event {
			case "code":
				b.logger.Info("scan the QR code in WhatsApp > Linked Devices")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
			default:
				b.logger.Info("qr login event", "event", evt.Event)
			}
		}
		return nil
	}

	if err := b.client.Connect(); err != nil {
		return fmt.Errorf("connect whatsapp with existing session: %w", err)
	}
	b.logger.Info("connected to whatsapp using persisted session", "jid", b.client.Store.ID.String())
	return nil
}

// Close disconnects the WhatsApp websocket and flushes/closes the SQLite session store.
func (b *Bot) Close() error {
	b.client.Disconnect()
	if err := b.container.Close(); err != nil {
		return fmt.Errorf("close sqlite session store: %w", err)
	}
	return nil
}

// SendResult uploads WebP + Ogg/Opus in parallel and delivers a native WhatsApp sound sticker.
func (b *Bot) SendResult(ctx context.Context, job worker.Job, res media.Result) error {
	chat, err := types.ParseJID(job.ChatID)
	if err != nil {
		return fmt.Errorf("parse chat jid %q: %w", job.ChatID, err)
	}

	uploadCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var (
		webpUpload whatsmeow.UploadResponse
		opusUpload whatsmeow.UploadResponse
	)

	g, gctx := errgroup.WithContext(uploadCtx)
	g.Go(func() error {
		up, err := b.client.Upload(gctx, res.WebP, whatsmeow.MediaImage)
		if err != nil {
			return fmt.Errorf("upload webp sticker: %w", err)
		}
		webpUpload = up
		return nil
	})
	g.Go(func() error {
		up, err := b.client.Upload(gctx, res.Opus, whatsmeow.MediaAudio)
		if err != nil {
			return fmt.Errorf("upload opus audio: %w", err)
		}
		opusUpload = up
		return nil
	})
	if err := g.Wait(); err != nil {
		return err
	}

	sidecar := opusUpload.StreamingSidecar
	if len(sidecar) == 0 {
		sidecar, err = ComputeStreamingSidecar(res.Opus, opusUpload.MediaKey, opusUpload.FileEncSHA256)
		if err != nil {
			return fmt.Errorf("compute audio streaming sidecar: %w", err)
		}
	}

	msg := BuildSoundStickerMessage(webpUpload, opusUpload, res.DurationSec, sidecar)
	if _, err := b.client.SendMessage(uploadCtx, chat, msg); err != nil {
		return fmt.Errorf("send native sound sticker: %w", err)
	}

	b.logger.Info("native sound sticker delivered",
		"sender", job.Sender,
		"webp_bytes", len(res.WebP),
		"opus_bytes", len(res.Opus),
		"sidecar_bytes", len(sidecar),
		"duration_sec", res.DurationSec,
	)
	return nil
}

// SendError translates internal conversion errors into user-friendly localized replies.
func (b *Bot) SendError(ctx context.Context, job worker.Job, err error) {
	chat, parseErr := types.ParseJID(job.ChatID)
	if parseErr != nil {
		b.logger.Error("invalid chat jid on SendError", "chat", job.ChatID, "error", parseErr)
		return
	}
	b.replyText(chat, formatMediaError(err, Lang(job.Lang)))
}

func (b *Bot) handleEvent(evt any) {
	msg, ok := evt.(*events.Message)
	if !ok {
		return
	}
	b.handleMessage(msg)
}

func (b *Bot) handleMessage(msg *events.Message) {
	// Fail-fast guards: prevent self-reply loops, group/status noise, and stale reconnect floods.
	if msg.Info.IsFromMe {
		return
	}
	if msg.Info.IsGroup || msg.Info.Chat.Server == types.BroadcastServer {
		return
	}
	if time.Since(msg.Info.Timestamp) > maxMessageAge {
		b.logger.Debug("ignoring stale message", "age", time.Since(msg.Info.Timestamp).Round(time.Second))
		return
	}

	text := extractText(msg.Message)
	cmd, err := ParseCommand(text, b.maxDurationSec)
	if err != nil {
		b.replyText(msg.Info.Chat, formatCommandError(err, cmd.Lang, b.maxDurationSec))
		return
	}

	switch cmd.Action {
	case ActionNone:
		return
	case ActionHelp:
		b.replyText(msg.Info.Chat, formatHelpMessage(cmd.Lang, b.maxDurationSec))
	case ActionSoundSticker:
		b.handleSoundSticker(msg, cmd)
	case ActionClaimToken:
		b.handleClaimToken(msg, cmd.Token)
	}
}

func (b *Bot) handleClaimToken(msg *events.Message, token string) {
	if b.tokens == nil || b.queue == nil {
		return
	}
	clip, ok := b.tokens.Consume(token)
	if !ok {
		b.replyText(msg.Info.Chat, "Código inválido ou expirado. Gere um novo código no site e envie novamente.")
		return
	}

	job := worker.Job{
		ChatID:     msg.Info.Chat.String(),
		Sender:     msg.Info.Sender.User,
		Lang:       clip.Lang,
		VideoBytes: clip.VideoBytes,
		Start:      clip.Start,
		Duration:   clip.Duration,
	}
	if err := b.queue.Enqueue(job); err != nil {
		b.replyText(msg.Info.Chat, formatQueueError(err, Lang(clip.Lang)))
		return
	}
	b.logger.Info("web ui token claimed and enqueued", "sender", job.Sender, "token", token)
}

func (b *Bot) handleSoundSticker(msg *events.Message, cmd Command) {
	videoMsg := msg.Message.GetVideoMessage()
	if videoMsg == nil {
		b.replyText(msg.Info.Chat, formatMissingVideoMessage(cmd.Lang))
		return
	}

	// Enforce size cap BEFORE downloading to avoid OOM from huge files.
	if videoMsg.GetFileLength() > b.maxVideoBytes {
		b.replyText(msg.Info.Chat, formatVideoTooLargeMessage(cmd.Lang, int(b.maxVideoBytes/(1024*1024))))
		return
	}

	if b.queue == nil {
		b.logger.Error("worker queue is not attached")
		return
	}

	dlCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	videoBytes, err := b.client.Download(dlCtx, videoMsg)
	if err != nil {
		b.logger.Error("failed to download whatsapp video", "sender", msg.Info.Sender.User, "error", err)
		b.replyText(msg.Info.Chat, formatMediaError(err, cmd.Lang))
		return
	}

	job := worker.Job{
		ChatID:     msg.Info.Chat.String(),
		Sender:     msg.Info.Sender.User,
		Lang:       string(cmd.Lang),
		VideoBytes: videoBytes,
		Start:      cmd.Start,
		Duration:   cmd.Duration,
	}

	if err := b.queue.Enqueue(job); err != nil {
		b.replyText(msg.Info.Chat, formatQueueError(err, cmd.Lang))
		return
	}

	b.logger.Info("sound sticker job enqueued",
		"sender", job.Sender,
		"lang", cmd.Lang,
		"start", cmd.Start.String(),
		"duration", cmd.Duration.String(),
		"video_bytes", len(videoBytes),
	)
}

func (b *Bot) replyText(chat types.JID, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := b.client.SendMessage(ctx, chat, &waE2E.Message{
		Conversation: proto.String(text),
	})
	if err != nil {
		b.logger.Error("failed to send whatsapp reply", "chat", chat.String(), "error", err)
	}
}

func extractText(m *waE2E.Message) string {
	if m == nil {
		return ""
	}
	if conv := m.GetConversation(); conv != "" {
		return conv
	}
	if ext := m.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	if vid := m.GetVideoMessage(); vid != nil {
		return vid.GetCaption()
	}
	return ""
}

func formatHelpMessage(lang Lang, maxDurationSec int) string {
	switch lang {
	case LangEN:
		return fmt.Sprintf("Send a video with caption *!sound* or *!sound 0:05-0:10* (max %ds).", maxDurationSec)
	case LangES:
		return fmt.Sprintf("Envía un video con el texto *!sonido* o *!sonido 0:05-0:10* (máx. %ds).", maxDurationSec)
	default:
		return fmt.Sprintf("Envie um vídeo com a legenda *!som* ou *!som 0:05-0:10* (máx. %ds).", maxDurationSec)
	}
}

func formatMissingVideoMessage(lang Lang) string {
	switch lang {
	case LangEN:
		return "Attach a video with the caption *!sound* (or *!sound 0:05-0:10*)."
	case LangES:
		return "Adjunta un video con el texto *!sonido* (o *!sonido 0:05-0:10*)."
	default:
		return "Anexe um vídeo com a legenda *!som* (ou *!som 0:05-0:10*)."
	}
}

func formatVideoTooLargeMessage(lang Lang, maxMB int) string {
	switch lang {
	case LangEN:
		return fmt.Sprintf("Video is too large! Maximum size is %d MB.", maxMB)
	case LangES:
		return fmt.Sprintf("¡El video es demasiado grande! El límite máximo es de %d MB.", maxMB)
	default:
		return fmt.Sprintf("Vídeo muito grande! O limite máximo é de %d MB.", maxMB)
	}
}

func formatQueueError(err error, lang Lang) string {
	switch {
	case errors.Is(err, worker.ErrRateLimited):
		switch lang {
		case LangEN:
			return "Too many requests! Please wait a minute before trying again."
		case LangES:
			return "¡Demasiadas solicitudes! Espera un minuto antes de intentar de nuevo."
		default:
			return "Muitos pedidos seguidos! Aguarde um minuto antes de tentar novamente."
		}
	case errors.Is(err, worker.ErrQueueFull):
		switch lang {
		case LangEN:
			return "The queue is busy right now. Try again in a few seconds!"
		case LangES:
			return "La cola está llena ahora. ¡Intenta de nuevo en unos segundos!"
		default:
			return "A fila está cheia agora. Tente novamente em alguns segundos!"
		}
	default:
		return formatMediaError(err, lang)
	}
}

func formatMediaError(err error, lang Lang) string {
	switch {
	case errors.Is(err, media.ErrNoAudioTrack):
		switch lang {
		case LangEN:
			return "This video has no audio track to turn into a sound sticker."
		case LangES:
			return "Este video no tiene pista de audio para crear una figurita con sonido."
		default:
			return "Esse vídeo não tem áudio para virar figurinha com som."
		}
	case errors.Is(err, context.DeadlineExceeded):
		switch lang {
		case LangEN:
			return "Processing took too long. Try a shorter video or clip range."
		case LangES:
			return "El procesamiento tardó demasiado. Intenta con un video o tramo más corto."
		default:
			return "O vídeo demorou demais para processar. Tente um trecho menor."
		}
	default:
		switch lang {
		case LangEN:
			return "Could not process this video. Please try another clip."
		case LangES:
			return "No se pudo procesar este video. Intenta con otro clip."
		default:
			return "Não foi possível processar esse vídeo. Tente outro clipe."
		}
	}
}

func formatCommandError(err error, lang Lang, maxDurationSec int) string {
	switch {
	case errors.Is(err, ErrDurationExceeded):
		switch lang {
		case LangEN:
			return fmt.Sprintf("Clip is too long! Maximum duration is %d seconds.", maxDurationSec)
		case LangES:
			return fmt.Sprintf("¡El tramo es demasiado largo! El límite máximo es de %d segundos.", maxDurationSec)
		default:
			return fmt.Sprintf("Trecho muito longo! O limite máximo é de %d segundos.", maxDurationSec)
		}
	case errors.Is(err, ErrInvalidRange):
		switch lang {
		case LangEN:
			return "Invalid range. Use start-end format, e.g. *!sound 0:10-0:15*."
		case LangES:
			return "Rango inválido. Usa el formato inicio-fin, ej.: *!sonido 0:10-0:15*."
		default:
			return "Intervalo inválido. Use o formato início-fim, ex.: *!som 0:10-0:15*."
		}
	case errors.Is(err, ErrInvalidTimestamp):
		switch lang {
		case LangEN:
			return "Invalid timestamp. Use seconds or mm:ss, e.g. *!sound 0:42* or *!sound 0:42-0:47*."
		case LangES:
			return "Tiempo inválido. Usa segundos o mm:ss, ej.: *!sonido 0:42* o *!sonido 0:42-0:47*."
		default:
			return "Tempo inválido. Use segundos ou mm:ss, ex.: *!som 0:42* ou *!som 0:42-0:47*."
		}
	default:
		switch lang {
		case LangEN:
			return "Invalid command. Send *!help* for examples."
		case LangES:
			return "Comando inválido. Envía *!ayuda* para ver ejemplos."
		default:
			return "Comando inválido. Envie *!ajuda* para ver exemplos."
		}
	}
}
