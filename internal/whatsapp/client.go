package whatsapp

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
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

// Bot wraps a whatsmeow client, its SQLite session container, and the bounded media queue.
type Bot struct {
	client         *whatsmeow.Client
	container      *sqlstore.Container
	logger         *slog.Logger
	maxDurationSec int
	maxVideoBytes  uint64
	queue          domain.JobEnqueuer
	tokens         domain.TokenConsumer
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
func (b *Bot) SetQueue(q domain.JobEnqueuer) {
	b.queue = q
}

// SetTokenStore attaches the single-use Web UI token store for wa.me claim codes.
func (b *Bot) SetTokenStore(ts domain.TokenConsumer) {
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
func (b *Bot) SendResult(ctx context.Context, job domain.Job, res domain.MediaResult) error {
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
func (b *Bot) SendError(ctx context.Context, job domain.Job, err error) {
	chat, parseErr := types.ParseJID(job.ChatID)
	if parseErr != nil {
		b.logger.Error("invalid chat jid on SendError", "chat", job.ChatID, "error", parseErr)
		return
	}
	b.replyText(chat, formatMediaError(err, job.Lang))
}

func (b *Bot) handleEvent(evt any) {
	msg, ok := evt.(*events.Message)
	if !ok {
		return
	}
	b.handleMessage(msg)
}

func (b *Bot) handleMessage(msg *events.Message) {
	// Fail-fast guards: ignore group/status noise, outgoing messages to others, and stale reconnect floods.
	// Allow Note-to-Self (IsFromMe in own chat) so single-number local testing works without reply loops.
	if msg.Info.IsGroup || msg.Info.Chat.Server == types.BroadcastServer {
		return
	}
	if msg.Info.IsFromMe && !b.isSelfChat(msg.Info.Chat) {
		return
	}
	if time.Since(msg.Info.Timestamp) > maxMessageAge {
		b.logger.Debug("ignoring stale message", "age", time.Since(msg.Info.Timestamp).Round(time.Second))
		return
	}

	unwrapped := unwrapMessage(msg.Message)
	cmd, err := ParseCommand(extractText(unwrapped), b.maxDurationSec)
	if err != nil {
		b.replyText(msg.Info.Chat, formatCommandError(err, cmd.Lang, b.maxDurationSec))
		return
	}

	switch cmd.Action {
	case domain.ActionHelp:
		b.replyText(msg.Info.Chat, renderMsg(msgHelp, cmd.Lang, b.maxDurationSec))
	case domain.ActionSoundSticker:
		b.handleSoundSticker(msg, unwrapped, cmd)
	case domain.ActionClaimToken:
		b.handleClaimToken(msg, cmd.Token)
	}
}

func (b *Bot) isSelfChat(chat types.JID) bool {
	if b.client == nil || b.client.Store == nil {
		return false
	}
	target := chat.ToNonAD()
	if b.client.Store.ID != nil && target == b.client.Store.ID.ToNonAD() {
		return true
	}
	if !b.client.Store.LID.IsEmpty() && target == b.client.Store.LID.ToNonAD() {
		return true
	}
	return false
}

func (b *Bot) handleSoundSticker(msg *events.Message, unwrapped *waE2E.Message, cmd domain.Command) {
	videoMsg := unwrapped.GetVideoMessage()
	if videoMsg == nil {
		b.replyText(msg.Info.Chat, renderMsg(msgMissingVideo, cmd.Lang))
		return
	}
	if videoMsg.GetFileLength() > b.maxVideoBytes {
		b.replyText(msg.Info.Chat, renderMsg(msgVideoTooLarge, cmd.Lang, int(b.maxVideoBytes/(1024*1024))))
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

	job := domain.Job{
		ChatID:     msg.Info.Chat.String(),
		Sender:     msg.Info.Sender.User,
		Lang:       cmd.Lang,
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

func (b *Bot) handleClaimToken(msg *events.Message, token string) {
	if b.tokens == nil || b.queue == nil {
		return
	}
	clip, ok := b.tokens.Consume(token)
	if !ok {
		b.replyText(msg.Info.Chat, renderMsg(msgInvalidToken, domain.LangPT))
		return
	}

	job := domain.Job{
		ChatID:     msg.Info.Chat.String(),
		Sender:     msg.Info.Sender.User,
		Lang:       clip.Lang,
		VideoBytes: clip.VideoBytes,
		Start:      clip.Start,
		Duration:   clip.Duration,
	}
	if err := b.queue.Enqueue(job); err != nil {
		b.replyText(msg.Info.Chat, formatQueueError(err, clip.Lang))
		return
	}
	b.logger.Info("web ui token claimed and enqueued", "sender", job.Sender, "token", token)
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

func unwrapMessage(m *waE2E.Message) *waE2E.Message {
	for m != nil {
		switch {
		case m.GetEphemeralMessage() != nil:
			m = m.GetEphemeralMessage().GetMessage()
		case m.GetViewOnceMessage() != nil:
			m = m.GetViewOnceMessage().GetMessage()
		case m.GetViewOnceMessageV2() != nil:
			m = m.GetViewOnceMessageV2().GetMessage()
		case m.GetDeviceSentMessage() != nil:
			m = m.GetDeviceSentMessage().GetMessage()
		default:
			return m
		}
	}
	return nil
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
